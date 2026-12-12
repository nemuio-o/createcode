package server

import (
	"bytes"
	"strings"
	"testing"
)

// Help and unknown flags must return before Serve opens the database, so these
// cases never touch a store.
func TestServeHelpPrintsUsageWithoutStarting(t *testing.T) {
	for _, flag := range []string{"-h", "-help", "--help"} {
		var out bytes.Buffer
		previous := serveUsageOutput
		serveUsageOutput = &out
		err := Serve([]string{flag})
		serveUsageOutput = previous
		if err != nil {
			t.Fatalf("Serve(%q) error = %v", flag, err)
		}
		if !strings.Contains(out.String(), "Usage: createcode serve") {
			t.Fatalf("Serve(%q) printed %q, want usage", flag, out.String())
		}
	}
}

func TestServeRejectsUnknownFlags(t *testing.T) {
	for _, args := range [][]string{{"--bogus"}, {"--addr", "127.0.0.1:0", "-x"}} {
		err := Serve(args)
		if err == nil || !strings.Contains(err.Error(), "unknown serve flag") {
			t.Fatalf("Serve(%q) error = %v, want unknown flag error", args, err)
		}
	}
}
