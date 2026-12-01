package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/panascais-docker/toolkit"
)

const smokeTimeout = 2 * time.Minute

type check func(ctx context.Context, container string, servers map[string]string) error

type gatewayConnection struct {
	CID  uint64 `json:"cid"`
	Name string `json:"name"`
}

type smoke struct {
	arguments []string
	check     check
}

var smokes = map[string][]smoke{
	"standalone": {{nil, roundtrip("4222", "4222")}, {[]string{"-js"}, keyValue}},
	"cluster":    {{nil, roundtrip("4222", "4224")}, {[]string{"-js"}, replicated("nats")}, {[]string{"-js"}, faults("n1", "n2", "n3")}},
	"gateway":    {{nil, roundtrip("4222", "4223")}, {[]string{"-js"}, replicated("c3")}, {[]string{"-js"}, faults("c1n1", "c2n1", "c3n1")}, {nil, gatewayFailover}},
}

func verifyImage(build build, platform string) error {
	image := registries[0].Image + ":" + build.names[0]
	for _, smoke := range smokes[build.flavor] {
		if err := verifyContainer(image, platform, smoke); err != nil {
			return fmt.Errorf("%s %q: %w", image, smoke.arguments, err)
		}
	}

	return nil
}

func verifyContainer(image, platform string, smoke smoke) error {
	container, err := toolkit.Output("docker", slices.Concat([]string{"run", "-d", "-P", "--platform", platform, image}, smoke.arguments)...)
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

	return smoke.check(ctx, container, servers)
}

func publishedServers(container string) (map[string]string, error) {
	mappings, err := toolkit.Output("docker", "port", container)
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
	return func(ctx context.Context, _ string, servers map[string]string) error {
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

func keyValue(ctx context.Context, _ string, servers map[string]string) error {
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
	return func(ctx context.Context, _ string, servers map[string]string) error {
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

func faults(names ...string) check {
	return func(ctx context.Context, container string, servers map[string]string) error {
		var connections []*nats.Conn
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

			connections, streams = append(connections, connection), append(streams, stream)
		}

		if err := controlNode(container, "pause", names[2]); err != nil {
			return err
		}

		if err := connections[2].FlushTimeout(time.Second); err == nil {
			return fmt.Errorf("%s answered while paused", names[2])
		}

		if _, err := toolkit.Output("docker", "exec", container, "nats-entrypoint", "healthcheck"); err != nil {
			return fmt.Errorf("the healthcheck failed with %s paused: %w", names[2], err)
		}

		if code := controlExitCode(container, "pause", names[2]); code != 3 {
			return fmt.Errorf("pausing the paused %s exited with %d, expected 3", names[2], code)
		}

		if code := controlExitCode(container, "pause", "n9"); code != 2 {
			return fmt.Errorf("pausing the unknown n9 exited with %d, expected 2", code)
		}

		if err := controlNode(container, "resume", names[2]); err != nil {
			return err
		}

		if err := connections[2].FlushTimeout(time.Second); err != nil {
			return fmt.Errorf("%s does not answer after resuming: %w", names[2], err)
		}

		var leader string
		if err := eventually(ctx, func() error {
			created, err := streams[0].CreateOrUpdateStream(ctx, jetstream.StreamConfig{Name: "faults", Subjects: []string{"faults.>"}, Replicas: 3})
			if err != nil {
				return err
			}

			if _, err := streams[0].Publish(ctx, "faults.before", nil); err != nil {
				return err
			}

			if leader = created.CachedInfo().Cluster.Leader; leader == "" {
				return errors.New("the stream has no leader")
			}

			return nil
		}); err != nil {
			return err
		}

		if err := controlNode(container, "stop", leader); err != nil {
			return err
		}

		if running, err := toolkit.Output("docker", "inspect", "-f", "{{.State.Running}}", container); err != nil || running != "true" {
			return fmt.Errorf("the container is not running after stopping %s: %w", leader, err)
		}

		if _, err := toolkit.Output("docker", "exec", container, "nats-entrypoint", "healthcheck"); err != nil {
			return fmt.Errorf("the healthcheck failed with %s stopped: %w", leader, err)
		}

		stream := streams[slices.IndexFunc(names, func(name string) bool { return name != leader })]
		if err := eventually(ctx, func() error {
			if _, err := stream.Publish(ctx, "faults.during", nil); err != nil {
				return err
			}

			info, err := stream.Stream(ctx, "faults")
			if err != nil {
				return err
			}

			if current := info.CachedInfo().Cluster.Leader; current == "" || current == leader {
				return fmt.Errorf("the stream is led by %q after stopping %s", current, leader)
			}

			return nil
		}); err != nil {
			return err
		}

		if err := controlNode(container, "start", leader); err != nil {
			return err
		}

		return eventually(ctx, func() error {
			found, err := stream.Stream(ctx, "faults")
			if err != nil {
				return err
			}

			info, err := found.Info(ctx)
			if err != nil {
				return err
			}

			caughtUp := info.Cluster.Leader == leader || slices.ContainsFunc(info.Cluster.Replicas, func(replica *jetstream.PeerInfo) bool {
				return replica.Name == leader && replica.Current && !replica.Offline && replica.Lag == 0
			})
			if caughtUp && info.State.Msgs >= 2 {
				return nil
			}

			return fmt.Errorf("%s has not caught up after starting: %+v", leader, info.Cluster)
		})
	}
}

func gatewayFailover(ctx context.Context, container string, servers map[string]string) error {
	requester, err := connect(servers, "4222")
	if err != nil {
		return err
	}
	defer requester.Close()

	responder, err := connect(servers, "4224")
	if err != nil {
		return err
	}
	defer responder.Close()

	if _, err := responder.Subscribe("failover", func(message *nats.Msg) { _ = message.Respond(nil) }); err != nil {
		return err
	}

	if err := responder.Flush(); err != nil {
		return err
	}

	request := func() error {
		_, err := requester.Request("failover", nil, time.Second)

		return err
	}
	if err := eventually(ctx, request); err != nil {
		return err
	}

	target, err := gatewayTarget(container)
	if err != nil {
		return err
	}

	connection, err := outboundGateway(ctx, servers)
	if err != nil {
		return err
	}

	if (connection.Name == responder.ConnectedServerId()) != (target == "c3n1") {
		return fmt.Errorf("c1n1 reports its c3 gateway on %s, but /gatewayz connects to %s", target, connection.Name)
	}

	bystander := "c3n2"
	if target == bystander {
		bystander = "c3n3"
	}

	if err := controlNode(container, "pause", bystander); err != nil {
		return err
	}

	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if err := request(); err != nil {
			return fmt.Errorf("c1n1 lost c3 with %s paused: %w", bystander, err)
		}
	}

	if err := controlNode(container, "resume", bystander); err != nil {
		return err
	}

	if err := controlNode(container, "pause", target); err != nil {
		return err
	}

	if request() == nil {
		return fmt.Errorf("c1n1 reached c3 with its gateway target %s paused", target)
	}

	stale, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if err := eventually(stale, func() error {
		current, err := outboundGateway(stale, servers)
		if err != nil {
			return err
		}

		if current.CID == connection.CID {
			return fmt.Errorf("c1n1 still holds its gateway to the paused %s", target)
		}

		return nil
	}); err != nil {
		return err
	}

	if err := controlNode(container, "resume", target); err != nil {
		return err
	}

	recovered, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	return eventually(recovered, request)
}

func gatewayTarget(container string) (string, error) {
	content, err := toolkit.Output("docker", "exec", container, "nats-entrypoint", "node", "gateways")
	if err != nil {
		return "", err
	}

	var targets map[string]map[string]string
	if err := json.Unmarshal([]byte(content), &targets); err != nil {
		return "", err
	}

	return targets["c1n1"]["c3"], nil
}

func outboundGateway(ctx context.Context, servers map[string]string) (gatewayConnection, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.Replace(servers["8222"], "nats://", "http://", 1)+"/gatewayz", nil)
	if err != nil {
		return gatewayConnection{}, err
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return gatewayConnection{}, err
	}
	defer func() { _ = response.Body.Close() }()

	var gateways struct {
		OutboundGateways map[string]struct {
			Connection gatewayConnection `json:"connection"`
		} `json:"outbound_gateways"`
	}
	if err := json.NewDecoder(response.Body).Decode(&gateways); err != nil {
		return gatewayConnection{}, err
	}

	return gateways.OutboundGateways["c3"].Connection, nil
}

func controlNode(container, action, name string) error {
	_, err := toolkit.Output("docker", "exec", container, "nats-entrypoint", "node", action, name)

	return err
}

func controlExitCode(container, action, name string) int {
	err := exec.Command("docker", "exec", container, "nats-entrypoint", "node", action, name).Run()
	if exitError, exited := errors.AsType[*exec.ExitError](err); exited {
		return exitError.ExitCode()
	}

	return 0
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
