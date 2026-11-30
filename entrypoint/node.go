package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
)

var (
	controlClient = http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", controlSocket)
		},
	}}
	errTransition = errors.New("invalid transition")
	nodeActions   = []struct{ name, short string }{
		{"pause", "Freeze a node with SIGSTOP"},
		{"resume", "Continue a paused node with SIGCONT and wait until it serves clients"},
		{"stop", "Stop a node and wait until it has exited, keeping the other nodes running"},
		{"start", "Start a stopped node with its configuration and JetStream store and wait until it serves clients"},
	}
)

func nodeCommand(commands ...*cobra.Command) *cobra.Command {
	command := &cobra.Command{
		Use:    "node",
		Short:  "Pause, resume, stop or start a single node of a cluster, for tests only",
		Hidden: true,
	}

	for _, action := range nodeActions {
		command.AddCommand(&cobra.Command{
			Use:   action.name + " <name>",
			Short: action.short,
			Args:  cobra.ExactArgs(1),
			RunE:  func(_ *cobra.Command, arguments []string) error { return controlNode(action.name, arguments[0]) },
		})
	}
	command.AddCommand(commands...)

	return command
}

func controlNode(action, name string) error {
	response, err := controlClient.Post("http://nats-entrypoint/nodes/"+url.PathEscape(name)+"/"+action, "", nil)
	if err != nil {
		return fmt.Errorf("unable to reach the supervisor: %w", err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode == http.StatusOK {
		return nil
	}

	message, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}

	code := 1
	switch response.StatusCode {
	case http.StatusNotFound:
		code = 2
	case http.StatusConflict:
		code = 3
	}

	return exitError{code: code, message: strings.TrimSpace(string(message))}
}

func controlHandler(children map[string]*child) http.Handler {
	handler := http.NewServeMux()
	handler.HandleFunc("GET /nodes", func(writer http.ResponseWriter, _ *http.Request) {
		states := map[string]string{}
		for name, child := range children {
			child.mutex.Lock()
			states[name] = child.state
			child.mutex.Unlock()
		}

		_ = json.NewEncoder(writer).Encode(states)
	})
	handler.HandleFunc("POST /nodes/{name}/{action}", func(writer http.ResponseWriter, request *http.Request) {
		name, action := request.PathValue("name"), request.PathValue("action")
		child, found := children[name]
		if !found {
			http.Error(writer, fmt.Sprintf("unknown node %s, expected one of %s", name, strings.Join(slices.Sorted(maps.Keys(children)), ", ")), http.StatusNotFound)

			return
		}

		switch err := child.control(request.Context(), action); {
		case errors.Is(err, errTransition):
			http.Error(writer, err.Error(), http.StatusConflict)
		case err != nil:
			http.Error(writer, err.Error(), http.StatusInternalServerError)
		default:
			log.Printf("%s %s", action, name)
		}
	})

	return handler
}

func (child *child) control(ctx context.Context, action string) error {
	child.mutex.Lock()
	state, exited := child.state, child.exited

	var err error
	switch {
	case action == "pause" && state == running:
		err = child.signal(paused, syscall.SIGSTOP)
	case action == "resume" && state == paused:
		err = child.signal(running, syscall.SIGCONT)
	case action == "stop" && (state == running || state == paused):
		err = child.signal(stopping, syscall.SIGTERM, syscall.SIGCONT)
	case action == "start" && state == stopped:
		child.state = starting
	default:
		err = fmt.Errorf("%w: unable to %s %s while it is %s", errTransition, action, child.name, state)
	}
	child.mutex.Unlock()

	if err != nil {
		return err
	}

	switch action {
	case "resume":
		return child.ready()
	case "stop":
		select {
		case <-exited:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	case "start":
		reply := make(chan error, 1)
		child.restarts <- reply
		select {
		case err := <-reply:
			if err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}

		return child.ready()
	}

	return nil
}

func (child *child) signal(state string, signals ...syscall.Signal) error {
	for _, signal := range signals {
		if err := child.command.Process.Signal(signal); err != nil {
			return err
		}
	}

	child.state = state

	return nil
}
