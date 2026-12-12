package trigger

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"triggers":[{"name":"on-go","glob":"**/*.go","prompt":"review the change"}]}`
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "triggers.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load(dir)
	if len(cfg.Triggers) != 1 || cfg.Triggers[0].Name != "on-go" || cfg.Triggers[0].Glob != "**/*.go" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if got := Load(t.TempDir()); len(got.Triggers) != 0 {
		t.Fatalf("missing config = %+v, want empty", got)
	}
}

func TestSnapshotAndChanges(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := before[".git/x"]; ok {
		t.Fatalf(".git must be excluded: %+v", before)
	}

	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
	after, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	changed := Changes(before, after)
	want := []string{"a.txt", "b.txt"}
	if len(changed) != 2 || changed[0] != want[0] || changed[1] != want[1] {
		t.Fatalf("changes = %v, want %v", changed, want)
	}
	if _, err := Snapshot(filepath.Join(dir, "missing")); err == nil {
		t.Fatalf("missing root: err = nil, want error")
	}
}

func TestMatch(t *testing.T) {
	cfg := Config{Triggers: []Trigger{
		{Name: "go", Glob: "**/*.go", Prompt: "go change"},
		{Name: "docs", Glob: "docs/**", Prompt: "doc change"},
	}}
	evs := Match(cfg, []string{"internal/a.go", "docs/x.md", "README.md"})
	if len(evs) != 2 {
		t.Fatalf("events = %+v, want 2", evs)
	}
	if evs[0].Trigger.Name != "go" || len(evs[0].Changed) != 1 || evs[0].Changed[0] != "internal/a.go" {
		t.Fatalf("event0 = %+v", evs[0])
	}
	if evs[1].Trigger.Name != "docs" || evs[1].Changed[0] != "docs/x.md" {
		t.Fatalf("event1 = %+v", evs[1])
	}
	if got := Match(cfg, []string{"README.md"}); len(got) != 0 {
		t.Fatalf("no match = %+v, want none", got)
	}
}

func TestRecursiveGlobAndValidation(t *testing.T) {
	cfg := Config{Triggers: []Trigger{{Name: "typescript", Glob: "src/**/*.ts", Prompt: "review"}}}
	got := Match(cfg, []string{"src/a.ts", "src/nested/a.ts", "src/a/b/c.ts", "src/nested/a.js", "other/a.ts"})
	if len(got) != 1 {
		t.Fatalf("events = %+v, want one recursive match", got)
	}
	want := []string{"src/a.ts", "src/nested/a.ts", "src/a/b/c.ts"}
	if len(got[0].Changed) != len(want) {
		t.Fatalf("changed = %v, want %v", got[0].Changed, want)
	}
	for i := range want {
		if got[0].Changed[i] != want[i] {
			t.Fatalf("changed = %v, want %v", got[0].Changed, want)
		}
	}
	if got := Match(Config{Triggers: []Trigger{{Name: "direct", Glob: "src/*.ts", Prompt: "p"}}}, []string{"src/deep/a.ts"}); len(got) != 0 {
		t.Fatalf("single-star pattern matched nested path: %+v", got)
	}
	for _, pattern := range []string{"", "../outside/*.ts", `C:\outside\*.ts`, "src/[.ts"} {
		if err := ValidateGlob(pattern); err == nil {
			t.Errorf("ValidateGlob(%q) = nil, want error", pattern)
		}
	}
	for _, pattern := range []string{"src/**/*.ts", "docs/**", "*.md", "./src/*.go"} {
		if err := ValidateGlob(pattern); err != nil {
			t.Errorf("ValidateGlob(%q) = %v, want nil", pattern, err)
		}
	}
}

func TestWatch(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Triggers: []Trigger{{Name: "on-txt", Glob: "*.txt", Prompt: "p"}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan Event, 4)
	done := make(chan error, 1)
	go func() { done <- Watch(ctx, dir, cfg, 20*time.Millisecond, func(e Event) { events <- e }) }()

	time.Sleep(80 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.Trigger.Name != "on-txt" || len(ev.Changed) != 1 || ev.Changed[0] != "x.txt" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("no event fired")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Watch: %v", err)
	}
}
