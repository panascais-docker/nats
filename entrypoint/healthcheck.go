package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func healthcheckCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "healthcheck",
		Short: "Ping nats-server, or every server of a cluster once setup has finished",
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return healthcheck() },
	}
}

func healthcheck() error {
	commandLine, _ := os.ReadFile("/proc/1/cmdline")
	arguments := strings.Split(strings.TrimSuffix(string(commandLine), "\x00"), "\x00")

	if len(arguments) < 2 || !slices.Contains([]string{"cluster", "gateway"}, arguments[1]) {
		return ping(clientPortArgument(arguments))
	}

	content, err := os.ReadFile(readyFile)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("setup has not finished")
	}

	if err != nil {
		return err
	}

	var urls map[string]string
	if err := json.Unmarshal(content, &urls); err != nil {
		return err
	}

	var states map[string]string
	if err := fetch(context.Background(), &controlClient, "http://nats-entrypoint/nodes", &states); err != nil {
		return err
	}

	var errs []error
	for name, url := range urls {
		if state, found := states[name]; found && state != running {
			continue
		}

		errs = append(errs, get(context.Background(), url, nil))
	}

	return errors.Join(errs...)
}

func clientPortArgument(arguments []string) int {
	port := clientPort
	for index, argument := range arguments {
		name, value, inline := strings.Cut(strings.TrimLeft(argument, "-"), "=")
		if !strings.HasPrefix(argument, "-") || (name != "p" && name != "port") {
			continue
		}

		if !inline && index+1 < len(arguments) {
			value = arguments[index+1]
		}

		if number, err := strconv.Atoi(value); err == nil {
			port = number
		}
	}

	return port
}

func ping(port int) error {
	connection, err := net.DialTimeout("tcp", hostPort(loopback, port), 5*time.Second)
	if err != nil {
		return err
	}
	defer func() { _ = connection.Close() }()

	if err := connection.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}

	if _, err := connection.Write([]byte("CONNECT {\"verbose\":false,\"pedantic\":false}\r\nPING\r\n")); err != nil {
		return err
	}

	reader := bufio.NewReader(connection)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}

		switch line = strings.TrimSpace(line); {
		case line == "PONG":
			return nil
		case strings.HasPrefix(line, "-ERR"):
			return fmt.Errorf("nats-server answered %s", line)
		}
	}
}
