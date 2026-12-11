package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDepsToolInventory(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module example.com/x\n\ngo 1.27\n\nrequire (\n\tgithub.com/a/b v1.2.3\n\tgithub.com/c/d v0.9.0 // indirect\n)\n\nrequire golang.org/x/sys v0.48.0\n")
	writeFile(t, dir, "package.json", `{"dependencies":{"react":"^18.2.0"},"devDependencies":{"vitest":"^1.0.0"}}`)
	writeFile(t, dir, "requirements.txt", "# deps\nflask==3.0.0\nrequests>=2.31\n")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (DepsTool{WS: ws}).Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("deps: %v", err)
	}
	for _, want := range []string{
		"go.mod: github.com/a/b v1.2.3",
		"go.mod: github.com/c/d v0.9.0",
		"go.mod: golang.org/x/sys v0.48.0",
		"package.json: react ^18.2.0",
		"package.json: vitest ^1.0.0",
		"requirements.txt: flask ==3.0.0",
		"requirements.txt: requests >=2.31",
	} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("output missing %q:\n%s", want, res.Output)
		}
	}
}

func TestDepsToolScopeAndEmpty(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "clean.txt", "nothing")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (DepsTool{WS: ws}).Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "no dependency manifests found" {
		t.Fatalf("output = %q", res.Output)
	}

	if err := os.MkdirAll(filepath.Join(dir, "svc"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("svc", "go.mod"), "module m\n\nrequire x v1.0.0\n")
	writeFile(t, dir, "go.mod", "module top\n\nrequire y v2.0.0\n")
	res, err = (DepsTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"svc"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "svc/go.mod: x v1.0.0") || strings.Contains(res.Output, "y v2.0.0") {
		t.Fatalf("scoped output = %q", res.Output)
	}
}
