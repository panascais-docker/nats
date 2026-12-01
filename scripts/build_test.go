package main

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestResolveNames(t *testing.T) {
	tags := configuration{
		"2.14": {"alpine": "2.14.10-alpine", "scratch": "2.14.10-scratch"},
		"2.15": {"alpine": "2.15.3-alpine"},
		"2.16": {"scratch": "2.16.0-scratch"},
	}

	for _, testCase := range []struct {
		line, variant, version string
		expected               []string
	}{
		{"2.14", "scratch", "2.14.10", []string{"2.14-scratch", "2.14.10-scratch", "2.14-linux", "2.14.10-linux", "2.14", "2.14.10"}},
		{"2.14", "alpine", "2.14.10", []string{"2.14-alpine", "2.14.10-alpine"}},
		{"2.15", "alpine", "2.15.3", []string{"2.15-alpine", "2.15.3-alpine", "2-alpine", "latest-alpine", "2.15", "2.15.3"}},
		{"2.16", "scratch", "2.16.0", []string{"2.16-scratch", "2.16.0-scratch", "2-scratch", "latest-scratch", "2.16-linux", "2.16.0-linux", "2-linux", "latest-linux", "2.16", "2.16.0", "2", "latest"}},
	} {
		if actual := resolveNames(tags, testCase.line, testCase.variant, testCase.version); !slices.Equal(actual, testCase.expected) {
			t.Errorf("resolveNames(%s, %s) = %q, expected %q", testCase.line, testCase.variant, actual, testCase.expected)
		}
	}
}

func TestBuilderImages(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)

	for _, testCase := range []struct {
		builders configuration
		expected map[string]string
	}{
		{configuration{"golang": {"alpine": digest}}, map[string]string{"GOLANG_IMAGE": "docker.io/library/golang:alpine@" + digest}},
		{configuration{"golang": {"alpine": ""}}, nil},
		{configuration{"golang": {"alpine": digest, "trixie": digest}}, nil},
	} {
		if actual, err := builderImages(testCase.builders); !maps.Equal(actual, testCase.expected) || (err == nil) != (testCase.expected != nil) {
			t.Errorf("builderImages(%v) = %v, %v, expected %v", testCase.builders, actual, err, testCase.expected)
		}
	}
}

func TestPlanManifests(t *testing.T) {
	digest := func(character string) string { return "sha256:" + strings.Repeat(character, 64) }
	tags := configuration{"2.15": {"scratch": "2.15.3-scratch"}}
	digests := configuration{"2.15": {"scratch": digest("a")}}
	builders := configuration{"golang": {"alpine": digest("a")}}
	pushed := func(architectures ...string) map[string]configuration {
		value := map[string]configuration{}
		for index, architecture := range architectures {
			value[architecture] = configuration{}
			for _, flavor := range flavors {
				value[architecture].set("2.15", "scratch-"+flavor.name, digest(string(rune('b'+index))))
			}
		}

		return value
	}

	creations, err := planManifests(pushed("amd64", "arm64"), tags, digests, builders, digest("e"))
	if err != nil {
		t.Fatal(err)
	}

	if len(creations) != len(flavors)*len(registries) {
		t.Fatalf("planManifests() = %d creations, expected %d", len(creations), len(flavors)*len(registries))
	}

	builds, err := planBuilds("2.15", tags, digests, builders)
	if err != nil {
		t.Fatal(err)
	}

	expected := []string{
		"buildx", "imagetools", "create",
		"--annotation", "index:net.panascais.docker.nats.fingerprint=" + builds[1].fingerprintWith(digest("e")),
	}
	for _, name := range []string{"2.15-scratch", "2.15.3-scratch", "2-scratch", "latest-scratch", "2.15-linux", "2.15.3-linux", "2-linux", "latest-linux", "2.15", "2.15.3", "2", "latest"} {
		expected = append(expected, "--tag", "panascais/nats:"+name+"-cluster")
	}
	expected = append(expected, "ghcr.io/panascais-docker/nats/nats@"+digest("b"), "ghcr.io/panascais-docker/nats/nats@"+digest("c"))

	if !slices.Equal(creations[len(registries)+1].arguments, expected) {
		t.Errorf("planManifests() = %q, expected %q", creations[len(registries)+1].arguments, expected)
	}

	for _, testCase := range []map[string]configuration{pushed("amd64"), {}} {
		if _, err := planManifests(testCase, tags, digests, builders, digest("e")); err == nil {
			t.Errorf("planManifests(%v) succeeded, expected an error", testCase)
		}
	}
}
