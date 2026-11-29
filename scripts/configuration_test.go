package main

import (
	"slices"
	"testing"
)

func TestSortedKeys(t *testing.T) {
	for _, testCase := range []struct {
		record   map[string]string
		expected []string
	}{
		{map[string]string{"2.100": "", "2.15": "", "2.14": ""}, []string{"2.14", "2.15", "2.100"}},
		{map[string]string{"scratch": "", "alpine": ""}, []string{"alpine", "scratch"}},
		{map[string]string{"golang": "", "alpine": "", "busybox": ""}, []string{"alpine", "busybox", "golang"}},
	} {
		if actual := sortedKeys(testCase.record); !slices.Equal(actual, testCase.expected) {
			t.Errorf("sortedKeys(%v) = %q, expected %q", testCase.record, actual, testCase.expected)
		}
	}
}
