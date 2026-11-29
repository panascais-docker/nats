package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const smokeTimeout = 2 * time.Minute

type check func(ctx context.Context, servers map[string]string) error

type smoke struct {
	arguments []string
	check     check
}

var smokes = map[string][]smoke{
	"standalone": {{nil, roundtrip("4222", "4222")}, {[]string{"-js"}, keyValue}},
	"cluster":    {{nil, roundtrip("4222", "4224")}, {[]string{"-js"}, replicated("nats")}},
	"gateway":    {{nil, roundtrip("4222", "4223")}, {[]string{"-js"}, replicated("c3")}},
}

func verifyImage(build build, platform string) error {
	for _, smoke := range smokes[build.flavor] {
		if err := verifyContainer(build.tags[0], platform, smoke); err != nil {
			return fmt.Errorf("%s %q: %w", build.tags[0], smoke.arguments, err)
		}
	}

	return nil
}

func verifyContainer(image, platform string, smoke smoke) error {
	container, err := output("docker", slices.Concat([]string{"run", "-d", "-P", "--platform", platform, image}, smoke.arguments)...)
	if err != nil {
		return err
	}
	defer func() { _ = exec.Command("docker", "rm", "-f", container).Run() }()

	if err := verifySmoke(container, smoke); err != nil {
		logs := exec.Command("docker", "logs", "--tail", "50", container)
		logs.Stdout, logs.Stderr = os.Stderr, os.Stderr
		_ = logs.Run()

		return err
	}

	return nil
}

func verifySmoke(container string, smoke smoke) error {
	if err := waitHealthy(container); err != nil {
		return err
	}

	servers, err := publishedServers(container)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), smokeTimeout)
	defer cancel()

	return smoke.check(ctx, servers)
}

func publishedServers(container string) (map[string]string, error) {
	mappings, err := output("docker", "port", container)
	if err != nil {
		return nil, err
	}

	servers := map[string]string{}
	for mapping := range strings.Lines(mappings) {
		exposed, published, found := strings.Cut(strings.TrimSpace(mapping), " -> ")
		port, protocol, _ := strings.Cut(exposed, "/")
		host, hostPort, err := net.SplitHostPort(published)
		if !found || protocol != "tcp" || err != nil || strings.Contains(host, ":") {
			continue
		}

		servers[port] = "nats://" + net.JoinHostPort("127.0.0.1", hostPort)
	}

	return servers, nil
}

func roundtrip(publisher, subscriber string) check {
	return func(ctx context.Context, servers map[string]string) error {
		publishing, err := connect(servers, publisher)
		if err != nil {
			return err
		}
		defer publishing.Close()

		subscribing, err := connect(servers, subscriber)
		if err != nil {
			return err
		}
		defer subscribing.Close()

		subscription, err := subscribing.SubscribeSync("smoke")
		if err != nil {
			return err
		}

		if err := subscribing.Flush(); err != nil {
			return err
		}

		return eventually(ctx, func() error {
			if err := publishing.Publish("smoke", []byte("smoke")); err != nil {
				return err
			}

			_, err := subscription.NextMsg(time.Second)

			return err
		})
	}
}

func keyValue(ctx context.Context, servers map[string]string) error {
	connection, err := connect(servers, "4222")
	if err != nil {
		return err
	}
	defer connection.Close()

	stream, err := jetstream.New(connection)
	if err != nil {
		return err
	}

	return eventually(ctx, func() error {
		bucket, err := stream.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "smoke"})
		if err != nil {
			return err
		}

		if _, err := bucket.Put(ctx, "key", []byte("value")); err != nil {
			return err
		}

		entry, err := bucket.Get(ctx, "key")
		if err != nil {
			return err
		}

		if string(entry.Value()) != "value" {
			return fmt.Errorf("read %q, expected value", entry.Value())
		}

		return nil
	})
}

func replicated(cluster string) check {
	return func(ctx context.Context, servers map[string]string) error {
		var streams []jetstream.JetStream
		for _, port := range []string{"4222", "4223", "4224"} {
			connection, err := connect(servers, port)
			if err != nil {
				return err
			}
			defer connection.Close()

			stream, err := jetstream.New(connection)
			if err != nil {
				return err
			}

			streams = append(streams, stream)
		}

		return eventually(ctx, func() error {
			created, err := streams[0].CreateOrUpdateStream(ctx, jetstream.StreamConfig{Name: "smoke", Subjects: []string{"smoke.>"}, Replicas: 3})
			if err != nil {
				return err
			}

			if placement := created.CachedInfo().Cluster; placement == nil || placement.Name != cluster || len(placement.Replicas) != 2 {
				return fmt.Errorf("stream placed as %+v, expected 3 replicas in %s", placement, cluster)
			}

			if _, err := streams[1].Publish(ctx, "smoke.message", []byte("smoke")); err != nil {
				return err
			}

			found, err := streams[2].Stream(ctx, "smoke")
			if err != nil {
				return err
			}

			info, err := found.Info(ctx)
			if err != nil {
				return err
			}

			if info.State.Msgs == 0 {
				return errors.New("the published message is missing")
			}

			return nil
		})
	}
}

func connect(servers map[string]string, port string) (*nats.Conn, error) {
	server, found := servers[port]
	if !found {
		return nil, fmt.Errorf("port %s is not published", port)
	}

	connection, err := nats.Connect(server, nats.Timeout(5*time.Second), nats.MaxReconnects(0))
	if err != nil {
		return nil, err
	}

	if discovered := connection.DiscoveredServers(); len(discovered) > 0 {
		connection.Close()

		return nil, fmt.Errorf("port %s advertised %v", port, discovered)
	}

	return connection, nil
}

func eventually(ctx context.Context, attempt func() error) error {
	for {
		err := attempt()
		if err == nil {
			return nil
		}

		select {
		case <-ctx.Done():
			return err
		case <-time.After(500 * time.Millisecond):
		}
	}
}
