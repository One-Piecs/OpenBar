package main

import (
	"slices"
	"testing"
)

func TestFilterValidEnviron(t *testing.T) {
	valid, dropped := filterValidEnviron([]string{"A=1", "BAD", "EMPTY=", "=x", "B=2=3"})
	if dropped != 2 {
		t.Fatalf("dropped = %d, want 2", dropped)
	}
	want := []string{"A=1", "EMPTY=", "B=2=3"}
	if !slices.Equal(valid, want) {
		t.Fatalf("valid = %q, want %q", valid, want)
	}
}
