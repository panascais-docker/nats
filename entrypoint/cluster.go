package main

import (
	"errors"
	"log"
	"os"
	"slices"

	"github.com/spf13/cobra"
)

const (
	readyFile     = "/tmp/nats-ready"
	controlSocket = "/tmp/nats-control"
)

var jetStreamFlags = []string{"-js", "--js", "-jetstream", "--jetstream"}

func clusterCommand() *cobra.Command {
	return &cobra.Command{
		Use:                "cluster [nats-server arguments...]",
		Short:              "Start a three node cluster, for tests only",
		Hidden:             true,
		Args:               cobra.ArbitraryArgs,
		DisableFlagParsing: true,
		Run: func(_ *cobra.Command, arguments []string) {
			jetstream, arguments := jetStreamArgument(arguments)
			launch(layout([]string{"nats"}, func(string) bool { return jetstream }), arguments)
		},
	}
}

func gatewayCommand() *cobra.Command {
	return &cobra.Command{
		Use:                "gateway [nats-server arguments...]",
		Short:              "Start three gateway connected three node clusters with JetStream in c3 only, for tests only",
		Hidden:             true,
		Args:               cobra.ArbitraryArgs,
		DisableFlagParsing: true,
		Run: func(_ *cobra.Command, arguments []string) {
			jetstream, arguments := jetStreamArgument(arguments)
			launch(layout([]string{"c1", "c2", "c3"}, func(cluster string) bool { return jetstream && cluster == "c3" }), arguments)
		},
	}
}

func jetStreamArgument(arguments []string) (bool, []string) {
	remaining := slices.DeleteFunc(slices.Clone(arguments), func(argument string) bool { return slices.Contains(jetStreamFlags, argument) })

	return len(remaining) != len(arguments), remaining
}

func launch(nodes []node, arguments []string) {
	for _, path := range []string{readyFile, controlSocket} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Fatal(err)
		}
	}

	if err := os.MkdirAll(directory, 0o755); err != nil {
		log.Fatal(err)
	}

	processes := make([]process, len(nodes))
	for index, node := range nodes {
		config := node.config(nodes)
		path, err := config.write()
		if err != nil {
			log.Fatal(err)
		}

		processes[index] = process{
			name:      node.name,
			arguments: slices.Concat([]string{server, "--config", path}, arguments),
			listeners: config.listeners(),
			ready:     func() error { return awaitGreeting(local(node.client)) },
		}
	}

	serve(processes, waitReady(nodes), markReady(nodes))
}
