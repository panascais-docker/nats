package main

import (
	"maps"

	"github.com/panascais-docker/toolkit"
)

const (
	buildersFile = "configuration/builders.json"
	digestsFile  = "configuration/digests.json"
	tagsFile     = "configuration/tags.json"
	library      = "docker.io/library/"
	repository   = library + "nats"
)

type configuration map[string]toolkit.Configuration

func (value configuration) set(line, variant, entry string) {
	if value[line] == nil {
		value[line] = toolkit.Configuration{}
	}

	value[line][variant] = entry
}

func (value configuration) equal(other configuration) bool {
	return maps.EqualFunc(value, other, maps.Equal)
}

func (value configuration) changed(before configuration, line string) bool {
	return !maps.Equal(value[line], before[line])
}
