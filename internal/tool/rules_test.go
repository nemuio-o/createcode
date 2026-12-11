package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRulesTool(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"rules":[{"glob":"**/*.go","text":"use gofmt"},{"glob":"ui/**","text":"no inline styles"}]}`
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "rules.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (RulesTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"ui/app.go"}`))
	if err != nil {
		t.Fatalf("rules: %v", err)
	}
	for _, want := range []string{"[**/*.go] use gofmt", "[ui/**] no inline styles"} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("output = %q, want %q", res.Output, want)
		}
	}

	res, err = (RulesTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"README.md"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "no file rules" {
		t.Fatalf("output = %q, want no file rules", res.Output)
	}

	if _, err := (RulesTool{WS: ws}).Run(context.Background(), json.RawMessage(`{}`)); err == nil {
		t.Fatalf("missing path: err = nil, want error")
	}
}
