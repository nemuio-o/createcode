package rules

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAndFor(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"rules":[{"glob":"**/*.go","text":"go style"},{"glob":"docs/**","text":"docs tone"},{"glob":"*.sql","text":"migrations"}]}`
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "rules.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load(dir)
	if len(cfg.Rules) != 3 {
		t.Fatalf("cfg = %+v", cfg)
	}
	if got := For(cfg, "internal/a.go"); len(got) != 1 || got[0].Text != "go style" {
		t.Fatalf("go rules = %+v", got)
	}
	if got := For(cfg, "docs/guide.md"); len(got) != 1 || got[0].Text != "docs tone" {
		t.Fatalf("docs rules = %+v", got)
	}
	if got := For(cfg, "schema.sql"); len(got) != 1 || got[0].Text != "migrations" {
		t.Fatalf("sql rules = %+v", got)
	}
	if got := For(cfg, "README.md"); len(got) != 0 {
		t.Fatalf("unmatched = %+v, want none", got)
	}
	if got := For(cfg, ""); got != nil {
		t.Fatalf("empty path = %+v, want nil", got)
	}
	if got := Load(t.TempDir()); len(got.Rules) != 0 {
		t.Fatalf("missing config = %+v", got)
	}
}
