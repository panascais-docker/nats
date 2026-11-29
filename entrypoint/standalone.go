package main

import (
	"errors"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

const (
	server        = "nats-server"
	alpineConfig  = "/etc/nats/nats-server.conf"
	scratchConfig = "nats-server.conf"
)

func standaloneCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "nats-entrypoint [command] [arguments...]",
		Short: "Start nats-server like the official image",
		Long: `Start nats-server like the official image.

Without arguments nats-server starts with the image's default configuration.
Arguments that start with "-" are passed to nats-server, other commands run
as given.`,
		Args:               cobra.ArbitraryArgs,
		DisableFlagParsing: true,
		Run:                func(_ *cobra.Command, arguments []string) { execute(standaloneArguments(arguments, defaultConfig())) },
	}
}

func standaloneArguments(arguments []string, config string) []string {
	if len(arguments) == 0 {
		arguments = []string{"--config", config}
	}

	if strings.HasPrefix(arguments[0], "-") {
		arguments = append([]string{server}, arguments...)
	}

	return arguments
}

func defaultConfig() string {
	if _, err := os.Stat(alpineConfig); errors.Is(err, os.ErrNotExist) {
		return scratchConfig
	}

	return alpineConfig
}
