package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolateUserConfig keeps devserverCmd tests independent of the developer's
// real ~/.createcode/config and unrelated env.
func isolateUserConfig(t *testing.T) {
	t.Helper()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_DEV_COMMAND", "")
	t.Setenv("CREATECODE_DEV_PORT", "")
}

// devserverCmd validation/early-error paths (no process starts, no waits).
func TestDevserverCmdValidation(t *testing.T) {
	isolateUserConfig(t)
	empty := t.TempDir()
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"unknown flag", []string{"--nope"}, "usage"},
		{"port missing value", []string{"--port"}, "--port requires a value"},
		{"port zero", []string{"--port", "0"}, "invalid --port"},
		{"port too large", []string{"--port", "70000"}, "invalid --port"},
		{"timeout zero", []string{"--timeout", "0"}, "invalid --timeout"},
		{"timeout too large", []string{"--timeout", "99999"}, "invalid --timeout"},
		{"json with serve", []string{"--json", "--serve"}, "--json cannot be combined"},
		{"json with preview", []string{"--json", "--preview"}, "--json cannot be combined"},
		{"serve without detection", []string{"--cwd", empty, "--serve"}, "no dev server detected to --serve"},
		{"preview without port", []string{"--cwd", empty, "--preview"}, "no port known"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := devserverCmd(tc.args)
			if err == nil {
				t.Fatalf("devserverCmd(%v) = nil, want error containing %q", tc.args, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("devserverCmd(%v) error = %q, want substring %q", tc.args, err.Error(), tc.want)
			}
		})
	}
}

// A project config dev.command/dev.port overrides detection (ID51).
func TestDevserverCmdUsesConfigOverride(t *testing.T) {
	isolateUserConfig(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "dev.command = pnpm dev --host\ndev.port = 4321\n"
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := devserverCmd([]string{"--cwd", dir}); err != nil {
			t.Fatalf("devserverCmd: %v", err)
		}
	})
	for _, want := range []string{"command: pnpm dev --host", "port: 4321", "source: config:dev.command"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output = %q, want substring %q", out, want)
		}
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	func() {
		defer func() {
			os.Stdout = old
			_ = w.Close()
		}()
		fn()
	}()
	return <-done
}

// dev.port overrides a port found by detection (e.g. Django's default 8000).
func TestDevserverCmdConfigPortOverridesDetected(t *testing.T) {
	isolateUserConfig(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manage.py"), []byte("# django\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("dev.port = 4321\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := devserverCmd([]string{"--cwd", dir}); err != nil {
			t.Fatalf("devserverCmd: %v", err)
		}
	})
	if !strings.Contains(out, "port: 4321") {
		t.Fatalf("output = %q, want port 4321", out)
	}
	// CLI --port still wins over config dev.port.
	out = captureStdout(t, func() {
		if err := devserverCmd([]string{"--cwd", dir, "--port", "5000"}); err != nil {
			t.Fatalf("devserverCmd: %v", err)
		}
	})
	if !strings.Contains(out, "port: 5000") || strings.Contains(out, "port: 4321") {
		t.Fatalf("output = %q, want --port 5000 to beat config 4321", out)
	}
}
