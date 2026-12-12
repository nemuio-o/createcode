package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeRule(t *testing.T, root, name, content string) {
	t.Helper()
	dir := filepath.Join(root, ".createcode", "rules")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadFileRulesParsesGlobs(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "go.md", "globs: **/*.go\n\nAlways run gofmt.")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := fr.RulesFor("internal/agent/agent.go"); !reflect.DeepEqual(got, []string{"Always run gofmt."}) {
		t.Fatalf("go match = %v", got)
	}
	if got := fr.RulesFor("README.md"); len(got) != 0 {
		t.Fatalf("non-go match = %v", got)
	}
}

func TestLoadFileRulesDefaultsToAll(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "all.md", "General project rule.\nSecond line.")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"General project rule.\nSecond line."}
	if got := fr.RulesFor("anything/at/all.txt"); !reflect.DeepEqual(got, want) {
		t.Fatalf("match = %v, want %v", got, want)
	}
}

func TestRulesForMatch(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "make.md", "globs: Makefile, Dockerfile\nUse tabs.")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := fr.RulesFor("sub/Makefile"); !reflect.DeepEqual(got, []string{"Use tabs."}) {
		t.Fatalf("base-name match = %v", got)
	}
	if got := fr.RulesFor("Dockerfile"); !reflect.DeepEqual(got, []string{"Use tabs."}) {
		t.Fatalf("dockerfile match = %v", got)
	}
	if got := fr.RulesFor("Makefile.txt"); len(got) != 0 {
		t.Fatalf("unexpected match = %v", got)
	}
}

func TestRulesForTrailingSubtree(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "docs.md", "globs: docs/**\n\nJapanese docs.")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := fr.RulesFor("docs/a/b.md"); !reflect.DeepEqual(got, []string{"Japanese docs."}) {
		t.Fatalf("subtree match = %v", got)
	}
	if got := fr.RulesFor("other.md"); len(got) != 0 {
		t.Fatalf("unexpected match = %v", got)
	}
}

func TestLoadFileRulesMissingDir(t *testing.T) {
	fr, err := LoadFileRules(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !fr.Empty() {
		t.Fatal("expected empty rule set")
	}
	if got := fr.RulesFor("x.go"); got != nil {
		t.Fatalf("RulesFor = %v, want nil", got)
	}
}

func TestLoadFileRulesSkipsEmptyBody(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "empty.md", "globs: **\n\n")
	writeRule(t, root, "real.md", "globs: **/x.go\n\nbody")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := fr.RulesFor("x.go"); !reflect.DeepEqual(got, []string{"body"}) {
		t.Fatalf("match = %v", got)
	}
}

func TestLoadFileRulesIgnoresNonMarkdown(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "notes.txt", "should be ignored")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	if !fr.Empty() {
		t.Fatal("non-markdown file was loaded")
	}
}

func TestLoadFileRulesBOMAndCRLF(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "crlf.md", "\ufeffglobs: **/*.ts\r\n\r\nUse 2 spaces.")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := fr.RulesFor("src/a.ts"); !reflect.DeepEqual(got, []string{"Use 2 spaces."}) {
		t.Fatalf("match = %v", got)
	}
}

func TestRulesForDedupesBodies(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "a.md", "globs: **/*.go\n\nSame body.")
	writeRule(t, root, "b.md", "globs: internal/**\n\nSame body.")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := fr.RulesFor("internal/a.go"); !reflect.DeepEqual(got, []string{"Same body."}) {
		t.Fatalf("dedup failed: %v", got)
	}
}

func TestRulesForOrderByFileName(t *testing.T) {
	root := t.TempDir()
	writeRule(t, root, "b.md", "globs: **\n\nsecond")
	writeRule(t, root, "a.md", "globs: **\n\nfirst")
	fr, err := LoadFileRules(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := fr.RulesFor("x"); !reflect.DeepEqual(got, []string{"first", "second"}) {
		t.Fatalf("order = %v, want [first second]", got)
	}
}
