package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupCmd validation/early-error paths (no installs run).
func TestSetupCmdValidation(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"unknown flag", []string{"--nope"}, "usage"},
		{"cwd missing value", []string{"--cwd"}, "--cwd requires a value"},
		{"cwd empty value", []string{"--cwd="}, "--cwd requires a value"},
		{"json with run", []string{"--json", "--run"}, "--json cannot be combined with --run"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := setupCmd(tc.args)
			if err == nil {
				t.Fatalf("setupCmd(%v) = nil, want error containing %q", tc.args, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("setupCmd(%v) error = %q, want substring %q", tc.args, err.Error(), tc.want)
			}
		})
	}
}

// The --yes gate only applies once a setup step is detected.
func TestSetupCmdRunNeedsYes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	err := setupCmd([]string{"--cwd", dir, "--run"})
	if err == nil || !strings.Contains(err.Error(), "--yes to confirm") {
		t.Fatalf("setupCmd --run without --yes = %v, want a --yes confirmation error", err)
	}
}
