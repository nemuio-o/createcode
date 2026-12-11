package setup

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectNodeManager(t *testing.T) {
	cases := []struct{ lock, want string }{
		{"", "npm install"},
		{"pnpm-lock.yaml", "pnpm install"},
		{"yarn.lock", "yarn install"},
		{"bun.lock", "bun install"},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		write(t, dir, "package.json")
		if tc.lock != "" {
			write(t, dir, tc.lock)
		}
		steps := Detect(dir)
		if len(steps) != 1 || steps[0].Command != tc.want {
			t.Fatalf("lock=%q steps = %+v", tc.lock, steps)
		}
	}
}

func TestDetectMultipleAndOrder(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json")
	write(t, dir, "go.mod")
	write(t, dir, "requirements.txt")
	write(t, dir, "Cargo.toml")
	steps := Detect(dir)
	if len(steps) != 4 {
		t.Fatalf("expected 4 steps, got %+v", steps)
	}
	want := []string{"npm install", "go mod download", "pip install -r requirements.txt", "cargo fetch"}
	for i, s := range steps {
		if s.Command != want[i] {
			t.Fatalf("step %d = %q, want %q", i, s.Command, want[i])
		}
		if s.Name == "" {
			t.Fatalf("step %d has no name", i)
		}
	}
}

func TestDetectNothing(t *testing.T) {
	if steps := Detect(t.TempDir()); len(steps) != 0 {
		t.Fatalf("expected no steps, got %+v", steps)
	}
}
