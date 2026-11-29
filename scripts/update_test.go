package main

import (
	"maps"
	"slices"
	"testing"
)

func TestChangedLines(t *testing.T) {
	buildersBefore := configuration{"golang": {"alpine": "sha256:f"}}
	digestsBefore := configuration{"2.14": {"scratch": "sha256:a"}, "2.15": {"scratch": "sha256:b"}, "2.13": {"scratch": "sha256:c"}}
	tagsBefore := configuration{"2.14": {"scratch": "2.14.1-scratch"}, "2.15": {"scratch": "2.15.1-scratch"}, "2.13": {"scratch": "2.13.1-scratch"}}

	builders := configuration{"golang": {"alpine": "sha256:g"}}
	digests := configuration{"2.14": {"scratch": "sha256:a"}, "2.15": {"scratch": "sha256:d"}, "2.16": {"scratch": "sha256:e"}}
	tags := configuration{"2.14": {"scratch": "2.14.1-scratch"}, "2.15": {"scratch": "2.15.1-scratch"}, "2.16": {"scratch": "2.16.0-scratch"}}

	if lines := changedLines(buildersBefore, digests, tags, buildersBefore, digestsBefore, tagsBefore); !slices.Equal(lines, []string{"2.16", "2.15"}) {
		t.Errorf("changedLines() = %v, expected [2.16 2.15]", lines)
	}

	if lines := changedLines(builders, digests, tags, buildersBefore, digests, tags); !slices.Equal(lines, []string{"2.16", "2.15", "2.14"}) {
		t.Errorf("changedLines() = %v, expected [2.16 2.15 2.14]", lines)
	}

	if lines := changedLines(builders, digests, tags, builders, digests, tags); lines == nil || len(lines) != 0 {
		t.Errorf("changedLines() = %#v, expected an empty non-nil slice", lines)
	}
}

func TestResolveReleases(t *testing.T) {
	releases := resolveReleases([]string{
		"2.9.25-scratch",
		"2.14.9-scratch",
		"2.14.10-scratch",
		"2.14.10-alpine",
		"2.14.10-alpine3.22",
		"2.14.10-linux",
		"2.15.0-RC.1-scratch",
		"2.15.3-alpine",
		"2.15-scratch",
		"latest",
	})

	expected := map[string]map[string]release{
		"2.14": {"scratch": {patch: 10, tag: "2.14.10-scratch"}, "alpine": {patch: 10, tag: "2.14.10-alpine"}},
		"2.15": {"alpine": {patch: 3, tag: "2.15.3-alpine"}},
	}

	if !maps.EqualFunc(releases, expected, maps.Equal) {
		t.Errorf("resolveReleases() = %v, expected %v", releases, expected)
	}
}
