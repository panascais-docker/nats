package main

import (
	"slices"
	"testing"
)

func TestStaleLines(t *testing.T) {
	expected := configuration{
		"2.14": {"ghcr.io/x:2.14-scratch": "sha256:a", "ghcr.io/x:2.14-scratch-cluster": "sha256:b"},
		"2.15": {"ghcr.io/x:2.15-scratch": "sha256:c", "ghcr.io/x:2.15-scratch-cluster": "sha256:d"},
	}

	for _, testCase := range []struct {
		name      string
		published configuration
		force     bool
		lines     []string
	}{
		{"current", expected, false, []string{}},
		{"force", expected, true, []string{"2.15", "2.14"}},
		{"missing images", configuration{}, false, []string{"2.15", "2.14"}},
		{
			"missing flavor",
			configuration{"2.14": expected["2.14"], "2.15": {"ghcr.io/x:2.15-scratch": "sha256:c"}},
			false,
			[]string{"2.15"},
		},
		{
			"stale flavor",
			configuration{"2.14": {"ghcr.io/x:2.14-scratch": "sha256:a", "ghcr.io/x:2.14-scratch-cluster": "sha256:x"}, "2.15": expected["2.15"]},
			false,
			[]string{"2.14"},
		},
	} {
		if lines := staleLines(expected, testCase.published, testCase.force); lines == nil || !slices.Equal(lines, testCase.lines) {
			t.Errorf("staleLines(%s) = %v, expected %v", testCase.name, lines, testCase.lines)
		}
	}
}

func TestFingerprintWith(t *testing.T) {
	original := build{
		flavor:   "cluster",
		image:    "docker.io/library/nats:2.15.3-scratch@sha256:a",
		builders: map[string]string{"GOLANG_IMAGE": "docker.io/library/golang:alpine@sha256:b"},
		tags:     []string{"ghcr.io/x:2.15-scratch-cluster", "ghcr.io/x:latest-cluster"},
	}
	expected := original.fingerprintWith("sha256:sources")

	for name, changed := range map[string]build{
		"image":    {flavor: original.flavor, image: "docker.io/library/nats:2.15.4-scratch@sha256:c", builders: original.builders, tags: original.tags},
		"builders": {flavor: original.flavor, image: original.image, builders: map[string]string{"GOLANG_IMAGE": "docker.io/library/golang:alpine@sha256:d"}, tags: original.tags},
		"tags":     {flavor: original.flavor, image: original.image, builders: original.builders, tags: original.tags[:1]},
	} {
		if changed.fingerprintWith("sha256:sources") == expected {
			t.Errorf("changing the %s kept the fingerprint", name)
		}
	}

	if original.fingerprintWith("sha256:other") == expected {
		t.Error("changing the sources kept the fingerprint")
	}

	if original.fingerprintWith("sha256:sources") != expected {
		t.Error("the fingerprint is not deterministic")
	}
}
