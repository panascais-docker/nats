package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/oklog/run"
)

const listenTimeout = 10 * time.Second

const (
	running  = "running"
	paused   = "paused"
	stopping = "stopping"
	stopped  = "stopped"
	starting = "starting"
)

type step func(context.Context) error

type process struct {
	name      string
	arguments []string
	listeners []string
	ready     func() error
}

type child struct {
	process
	mutex    sync.Mutex
	command  *exec.Cmd
	state    string
	exited   chan struct{}
	restarts chan chan error
}

func serve(processes []process, steps ...step) {
	var group run.Group
	group.Add(run.SignalHandler(context.Background(), syscall.SIGINT, syscall.SIGTERM))

	ctx, cancel := context.WithCancel(context.Background())
	children := map[string]*child{}
	for _, managed := range processes {
		child := newChild(managed)
		if err := child.spawn(ctx); err != nil {
			log.Fatal(err)
		}

		children[managed.name] = child
		group.Add(func() error { return child.supervise(ctx) }, func(error) { cancel() })
	}

	listener, err := net.Listen("unix", controlSocket)
	if err != nil {
		log.Fatal(err)
	}

	server := &http.Server{Handler: controlHandler(children)}
	group.Add(func() error { return server.Serve(listener) }, func(error) { _ = server.Close() })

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

func newChild(managed process) *child {
	return &child{process: managed, restarts: make(chan chan error, 1)}
}

func (child *child) spawn(ctx context.Context) error {
	command := exec.CommandContext(ctx, child.arguments[0], child.arguments[1:]...)
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	command.Cancel = func() error {
		return errors.Join(command.Process.Signal(syscall.SIGTERM), command.Process.Signal(syscall.SIGCONT))
	}
	if err := command.Start(); err != nil {
		return err
	}

	child.mutex.Lock()
	child.command, child.state, child.exited = command, running, make(chan struct{})
	child.mutex.Unlock()

	for _, address := range child.listeners {
		if err := awaitListening(address); err != nil {
			return err
		}
	}

	return nil
}

func (child *child) supervise(ctx context.Context) error {
	for {
		child.mutex.Lock()
		command, exited := child.command, child.exited
		child.mutex.Unlock()

		err := command.Wait()

		child.mutex.Lock()
		deliberate := child.state == stopping
		if deliberate {
			child.state = stopped
		}
		child.mutex.Unlock()
		close(exited)

		if !deliberate {
			return err
		}

		select {
		case reply := <-child.restarts:
			err := child.spawn(ctx)
			reply <- err
			if err != nil {
				return err
			}
		case <-ctx.Done():
			return nil
		}
	}
}

func awaitListening(address string) error {
	return await(address, func(net.Conn) error { return nil })
}

func awaitGreeting(address string) error {
	return await(address, func(connection net.Conn) error {
		if err := connection.SetDeadline(time.Now().Add(time.Second)); err != nil {
			return err
		}

		line, err := bufio.NewReader(connection).ReadString('\n')
		if err != nil {
			return err
		}

		if !strings.HasPrefix(line, "INFO ") {
			return fmt.Errorf("%s greeted with %q", address, line)
		}

		return nil
	})
}

func await(address string, probe func(net.Conn) error) error {
	deadline := time.Now().Add(listenTimeout)
	for {
		connection, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err == nil {
			err = errors.Join(probe(connection), connection.Close())
			if err == nil {
				return nil
			}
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
