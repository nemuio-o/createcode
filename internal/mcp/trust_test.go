package mcp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrustSetPersists(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	list := LoadTrust(root)
	if list.Has(SourceClaudeProject, "srv") {
		t.Fatal("empty trust list should not allow anything")
	}
	if err := list.Set(root, SourceClaudeProject, "srv", true, "digest-1"); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadTrust(root)
	if !reloaded.Has(SourceClaudeProject, "srv") {
		t.Fatal("entry not persisted")
	}
	if entry, _ := reloaded.Get(SourceClaudeProject, "srv"); entry.Digest != "digest-1" {
		t.Fatalf("digest not persisted: %+v", entry)
	}
	if reloaded.Has(SourceCreateCode, "srv") {
		t.Fatal("trust must be scoped to the source")
	}
	if !reloaded.Matches(SourceClaudeProject, "srv", "digest-1") {
		t.Fatal("matching digest must be accepted")
	}
	if reloaded.Matches(SourceClaudeProject, "srv", "digest-2") {
		t.Fatal("a changed definition must not match")
	}
	if err := reloaded.Set(root, SourceClaudeProject, "srv", false, ""); err != nil {
		t.Fatal(err)
	}
	if LoadTrust(root).Has(SourceClaudeProject, "srv") {
		t.Fatal("entry not removed")
	}
	path, err := trustPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".createcode", "mcp-trust.json")); !os.IsNotExist(err) {
		t.Fatal("the trust file must not live in the repository")
	}
}

func TestTrustRemoveDropsEverySource(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	list := LoadTrust(root)
	if err := list.Set(root, SourceClaudeProject, "srv", true, "a"); err != nil {
		t.Fatal(err)
	}
	if err := list.Set(root, SourceCreateCode, "srv", true, "b"); err != nil {
		t.Fatal(err)
	}
	if err := list.Set(root, SourceCreateCode, "other", true, "c"); err != nil {
		t.Fatal(err)
	}
	if err := list.Remove(root, "srv"); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadTrust(root)
	if reloaded.Has(SourceClaudeProject, "srv") || reloaded.Has(SourceCreateCode, "srv") {
		t.Fatal("remove must drop entries for every source")
	}
	if !reloaded.Has(SourceCreateCode, "other") {
		t.Fatal("remove must leave other names alone")
	}
}

func TestTrustFileInRepositoryIsIgnored(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	data := `{"allowed":[{"source":"claude-project","name":"srv"}]}`
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "mcp-trust.json"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if LoadTrust(root).Has(SourceClaudeProject, "srv") {
		t.Fatal("a trust file inside the repository must not be honoured")
	}
}
