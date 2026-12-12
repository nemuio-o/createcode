package tool

import (
	"context"
	"strings"
	"testing"
)

func TestLSPToolUnavailable(t *testing.T) {
	ws := mustWS(t)
	t.Setenv("CREATECODE_LSP_GOPLS", "createcode-definitely-missing-lsp")
	res, err := (LSPTool{ws}).Run(context.Background(), mustJSON(t, map[string]any{
		"action": "definition", "path": "main.go", "line": 1, "column": 1,
	}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.IsError || !strings.Contains(res.Output, "unavailable") || !strings.Contains(res.Output, "gopls") {
		t.Fatalf("result = %+v", res)
	}
}

func TestLSPToolValidation(t *testing.T) {
	ws := mustWS(t)
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"unknown action", map[string]any{"action": "hover", "path": "main.go"}},
		{"missing action", map[string]any{"path": "main.go"}},
		{"missing path", map[string]any{"action": "diagnostics"}},
		{"missing position", map[string]any{"action": "definition", "path": "main.go"}},
		{"escaping path", map[string]any{"action": "diagnostics", "path": "../outside.go"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := (LSPTool{ws}).Run(context.Background(), mustJSON(t, tc.args)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestLSPToolRegistration(t *testing.T) {
	ws := mustWS(t)
	for _, reg := range []*Registry{DefaultRegistry(ws), ReadOnlyRegistry(ws)} {
		if _, ok := reg.Get("lsp"); !ok {
			t.Fatalf("lsp is missing from %v", reg.Names())
		}
	}
}
