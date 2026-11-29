package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/oklog/run"
)

const listenTimeout = 10 * time.Second

type step func(context.Context) error

type process struct {
	arguments []string
	listeners []string
}

// Each process starts once the previous one listens, so no server dials a peer that is not up yet.
func serve(processes []process, steps ...step) {
	var group run.Group
	group.Add(run.SignalHandler(context.Background(), syscall.SIGINT, syscall.SIGTERM))

	for _, managed := range processes {
		command := exec.Command(managed.arguments[0], managed.arguments[1:]...)
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		if err := command.Start(); err != nil {
			log.Fatal(err)
		}

		group.Add(command.Wait, func(error) { _ = command.Process.Signal(syscall.SIGTERM) })

		for _, address := range managed.listeners {
			if err := awaitListening(address); err != nil {
				log.Fatal(err)
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	group.Add(func() error {
		for _, step := range steps {
			if err := step(ctx); err != nil {
				return fmt.Errorf("setting up: %w", err)
			}
		}

		<-ctx.Done()

		return nil
	}, func(error) { cancel() })

	os.Exit(exitCode(group.Run()))
}

func awaitListening(address string) error {
	deadline := time.Now().Add(listenTimeout)
	for {
		connection, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err == nil {
			return connection.Close()
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("%s is not listening after %s: %w", address, listenTimeout, err)
		}

		time.Sleep(2 * time.Millisecond)
	}
}

func exitCode(err error) int {
	if err == nil || errors.Is(err, run.ErrSignal) {
		return 0
	}

	exitError, exited := errors.AsType[*exec.ExitError](err)
	if !exited {
		log.Print(err)

		return 1
	}

	if status, known := exitError.Sys().(syscall.WaitStatus); known && status.Signaled() {
		return 128 + int(status.Signal())
	}

	return exitError.ExitCode()
}
