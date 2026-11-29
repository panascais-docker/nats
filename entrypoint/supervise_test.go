package main

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"time"
)

func TestSupervise(t *testing.T) {
	child := newChild(process{name: "n1", arguments: []string{"sleep", "60"}, ready: func() error { return nil }})
	if err := child.spawn(t.Context()); err != nil {
		t.Fatal(err)
	}

	supervised := make(chan error, 1)
	go func() { supervised <- child.supervise(t.Context()) }()

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	for _, testCase := range []struct {
		action string
		valid  bool
	}{
		{"resume", false}, {"start", false}, {"pause", true}, {"pause", false}, {"stop", true},
		{"stop", false}, {"pause", false}, {"resume", false}, {"start", true}, {"pause", true}, {"resume", true},
	} {
		if err := child.control(ctx, testCase.action); (err == nil) != testCase.valid || (err != nil && !errors.Is(err, errTransition)) {
			t.Fatalf("%s while %s returned %v, expected valid %v", testCase.action, child.state, err, testCase.valid)
		}
	}

	if err := child.command.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-supervised:
		if err == nil {
			t.Error("supervise returned nil after the node was killed, expected its exit error")
		}
	case <-time.After(5 * time.Second):
		t.Error("supervise kept running after the node was killed")
	}
}
