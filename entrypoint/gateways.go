package main

import (
	"context"
	"encoding/json"

	"github.com/spf13/cobra"
)

func gatewaysCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "gateways",
		Short: "Print the server each outbound gateway of every running server is connected to",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			targets, err := gatewayTargets(context.Background())
			if err != nil {
				return err
			}

			return json.NewEncoder(command.OutOrStdout()).Encode(targets)
		},
	}
}

func gatewayTargets(ctx context.Context) (map[string]map[string]string, error) {
	nodes, err := readyNodes()
	if err != nil {
		return nil, err
	}

	names := map[string]string{}
	for name, node := range nodes {
		names[node.Gateway] = name
	}

	targets := map[string]map[string]string{}
	for name, node := range nodes {
		if !node.running {
			continue
		}

		var gateways gatewayz
		if err := get(ctx, node.Monitor+"/gatewayz", &gateways); err != nil {
			return nil, err
		}

		targets[name] = map[string]string{}
		for cluster, gateway := range gateways.OutboundGateways {
			if gateway.Connection != nil {
				targets[name][cluster] = names[hostPort(gateway.Connection.IP, gateway.Connection.Port)]
			}
		}
	}

	return targets, nil
}
