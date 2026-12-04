package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunMainRejectsUnsupportedOperatingSystem(t *testing.T) {
	var output bytes.Buffer
	if got := runMain(nil, nil, "darwin", &output); got != 1 {
		t.Fatalf("runMain() = %d, want 1", got)
	}
	if !strings.Contains(output.String(), "this relay requires Linux") {
		t.Errorf("output = %q, want unsupported-platform message", output.String())
	}
}

func TestRunMainRejectsInvalidEnvironment(t *testing.T) {
	var output bytes.Buffer
	if got := runMain(nil, []string{"RELAY_ID=not-an-integer"}, "linux", &output); got != 2 {
		t.Fatalf("runMain() = %d, want 2", got)
	}
	if !strings.Contains(output.String(), "configuration error") {
		t.Errorf("output = %q, want configuration error", output.String())
	}
}
