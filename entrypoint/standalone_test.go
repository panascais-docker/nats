package main

import (
	"slices"
	"strings"
	"testing"
)

func TestStandaloneArguments(t *testing.T) {
	for arguments, expected := range map[string]string{
		"":                            "nats-server --config nats-server.conf",
		"-js":                         "nats-server -js",
		"--config /etc/nats.conf -DV": "nats-server --config /etc/nats.conf -DV",
		"nats-server -p 4223":         "nats-server -p 4223",
		"sh -c true":                  "sh -c true",
	} {
		if actual := standaloneArguments(strings.Fields(arguments), scratchConfig); !slices.Equal(actual, strings.Fields(expected)) {
			t.Errorf("standaloneArguments(%q) = %q, expected %q", arguments, actual, expected)
		}
	}
}

func TestJetStreamArgument(t *testing.T) {
	for arguments, expected := range map[string]bool{"": false, "-js": true, "--jetstream -DV": true, "-DV": false} {
		jetstream, remaining := jetStreamArgument(strings.Fields(arguments))
		if jetstream != expected || slices.ContainsFunc(remaining, func(argument string) bool { return slices.Contains(jetStreamFlags, argument) }) {
			t.Errorf("jetStreamArgument(%q) = %v %q, expected %v", arguments, jetstream, remaining, expected)
		}
	}
}

func TestClientPortArgument(t *testing.T) {
	for arguments, expected := range map[string]int{
		"nats-server --config nats-server.conf": 4222,
		"nats-server -p 4300":                   4300,
		"/nats-server -js --port=4301":          4301,
		"nats-server -pid /tmp/pid":             4222,
	} {
		if actual := clientPortArgument(strings.Fields(arguments)); actual != expected {
			t.Errorf("clientPortArgument(%q) = %d, expected %d", arguments, actual, expected)
		}
	}
}
