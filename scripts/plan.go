package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/panascais-docker/toolkit"
	"github.com/spf13/cobra"
)

func planCommand() *cobra.Command {
	var force bool

	command := &cobra.Command{
		Use:   "plan",
		Short: "Print the lines whose published images are stale as a JSON array in GitHub Actions output format",
		Args:  cobra.NoArgs,
		RunE:  func(command *cobra.Command, _ []string) error { return plan(command.Context(), force) },
	}
	command.Flags().BoolVar(&force, "force", false, "treat every line as stale without reading the registry")

	return command
}

func plan(ctx context.Context, force bool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	expected, err := expectedFingerprints()
	if err != nil {
		return err
	}

	published := configuration{}
	if !force {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			if err := registries[0].Login(); err != nil {
				return err
			}
		}

		for _, line := range toolkit.SortedKeys(expected) {
			for _, image := range toolkit.SortedKeys(expected[line]) {
				fingerprint, err := toolkit.PublishedFingerprint(ctx, image, fingerprintAnnotation)
				if toolkit.Missing(err) {
					_, _ = fmt.Fprintf(os.Stderr, "%s is missing\n", image)

					continue
				}

				if err != nil {
					return err
				}

				published.set(line, image, fingerprint)
			}
		}
	}

	lines, err := json.Marshal(staleLines(expected, published, force))
	if err != nil {
		return err
	}

	fmt.Println("lines=" + string(lines))

	return nil
}

func expectedFingerprints() (configuration, error) {
	tags, digests, builders, err := readPins()
	if err != nil {
		return nil, err
	}

	expected := configuration{}
	for _, line := range toolkit.SortedKeys(tags) {
		builds, err := planBuilds(line, tags, digests, builders)
		if err != nil {
			return nil, err
		}

		fingerprinted, err := withFingerprints(builds)
		if err != nil {
			return nil, err
		}

		for _, build := range fingerprinted {
			expected.set(line, registries[0].Image+":"+build.names[0], build.fingerprint)
		}
	}

	return expected, nil
}

func staleLines(expected, published configuration, force bool) []string {
	lines := []string{}
	for _, line := range slices.Backward(toolkit.SortedKeys(expected)) {
		if force || expected.changed(published, line) {
			lines = append(lines, line)
		}
	}

	return lines
}
