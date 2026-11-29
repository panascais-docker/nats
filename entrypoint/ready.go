package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

type routez struct {
	Routes []struct {
		RemoteName string `json:"remote_name"`
	} `json:"routes"`
}

type gatewayz struct {
	OutboundGateways map[string]json.RawMessage `json:"outbound_gateways"`
}

func waitReady(nodes []node) step {
	return func(ctx context.Context) error {
		clusters := map[string]bool{}
		for _, node := range nodes {
			clusters[node.cluster] = true
		}

		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()

		for {
			err := errors.Join(nodesReady(ctx, nodes, len(clusters))...)
			if err == nil {
				return nil
			}

			select {
			case <-ctx.Done():
				return fmt.Errorf("%w: %w", ctx.Err(), err)
			case <-ticker.C:
			}
		}
	}
}

func nodesReady(ctx context.Context, nodes []node, clusters int) []error {
	var errs []error
	for _, node := range nodes {
		if err := get(ctx, node.monitorURL("/healthz"), nil); err != nil {
			errs = append(errs, err)

			continue
		}

		var routes routez
		if err := get(ctx, node.monitorURL("/routez"), &routes); err != nil {
			errs = append(errs, err)

			continue
		}

		peers := map[string]bool{}
		for _, route := range routes.Routes {
			peers[route.RemoteName] = true
		}

		if len(peers) < clusterSize-1 {
			errs = append(errs, fmt.Errorf("%s has %d of %d routes", node.name, len(peers), clusterSize-1))

			continue
		}

		if clusters == 1 {
			continue
		}

		var gateways gatewayz
		if err := get(ctx, node.monitorURL("/gatewayz"), &gateways); err != nil {
			errs = append(errs, err)

			continue
		}

		if len(gateways.OutboundGateways) < clusters-1 {
			errs = append(errs, fmt.Errorf("%s has %d of %d gateways", node.name, len(gateways.OutboundGateways), clusters-1))
		}
	}

	return errs
}

func markReady(nodes []node) step {
	return func(context.Context) error {
		urls := map[string]string{}
		for _, node := range nodes {
			urls[node.name] = node.monitorURL("/healthz")
		}

		content, err := json.Marshal(urls)
		if err != nil {
			return err
		}

		if err := os.WriteFile(readyFile, content, 0o644); err != nil {
			return err
		}

		log.Print("ready")

		return nil
	}
}

func get(ctx context.Context, url string, value any) error {
	return fetch(ctx, http.DefaultClient, url, value)
}

func fetch(ctx context.Context, client *http.Client, url string, value any) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}

	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned %s", url, response.Status)
	}

	if value == nil {
		return nil
	}

	return json.NewDecoder(response.Body).Decode(value)
}
