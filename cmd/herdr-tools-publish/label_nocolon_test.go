package main

import (
	"slices"
	"testing"
)

func TestSnapLabelMissingColonNoPanic(t *testing.T) {
	s := &snap{
		bdir:      "/tmp/s/b",
		namesFile: "/tmp/s/names",
		bpaths:    map[string][]string{"abc": {"pkg/a.go"}},
		names:     []string{"pkg/a.go"},
	}
	got := s.label([]string{
		"/tmp/s/b/nocolon",
		"/tmp/s/names:nocolon",
		"/tmp/s/b/abc:12: hit",
	}, false)
	want := []string{
		"/tmp/s/b/nocolon",
		"/tmp/s/names:nocolon",
		"pkg/a.go:12: hit",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("label = %v, want %v", got, want)
	}
}
