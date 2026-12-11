package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/lsp"
)

// LSPTool queries the Go language server for definitions, references and
// diagnostics. It is read-only.
type LSPTool struct{ WS *Workspace }

func (LSPTool) Name() string { return "lsp" }
func (LSPTool) Description() string {
	return "Query the Go language server (gopls) at a 1-based line and column: {action: definition|references|diagnostics, path, line?, column?}. Requires gopls in PATH or CREATECODE_LSP_GOPLS."
}
func (LSPTool) RequiresApproval() bool { return false }
func (LSPTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"action":{"type":"string"},"path":{"type":"string"},"line":{"type":"integer"},"column":{"type":"integer"}},"required":["action","path"]}`)
}

func (t LSPTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Action string `json:"action"`
		Path   string `json:"path"`
		Line   int    `json:"line"`
		Column int    `json:"column"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	action := strings.ToLower(strings.TrimSpace(a.Action))
	switch action {
	case "definition", "references":
		if a.Line < 1 || a.Column < 1 {
			return Result{}, fmt.Errorf("%s requires line and column (1-based)", action)
		}
	case "diagnostics":
	default:
		return Result{}, fmt.Errorf("unknown lsp action %q (want definition, references, or diagnostics)", a.Action)
	}
	if strings.TrimSpace(a.Path) == "" {
		return Result{}, fmt.Errorf("lsp requires path")
	}
	abs, err := t.WS.Resolve(a.Path)
	if err != nil {
		return Result{}, err
	}

	client, err := lsp.Start(ctx, lsp.Options{Root: t.WS.Root})
	if err != nil {
		return lspFailure(err), nil
	}
	defer client.Close()

	switch action {
	case "definition":
		locs, err := client.Definition(ctx, abs, a.Line, a.Column)
		if err != nil {
			return lspFailure(err), nil
		}
		return Result{Title: "lsp", Output: t.formatLocations(locs)}, nil
	case "references":
		locs, err := client.References(ctx, abs, a.Line, a.Column)
		if err != nil {
			return lspFailure(err), nil
		}
		return Result{Title: "lsp", Output: t.formatLocations(locs)}, nil
	default:
		diags, err := client.Diagnostics(ctx, abs)
		if err != nil {
			return lspFailure(err), nil
		}
		return Result{Title: "lsp", Output: t.formatDiagnostics(diags)}, nil
	}
}

func lspFailure(err error) Result {
	if errors.Is(err, lsp.ErrUnavailable) {
		return Result{
			Title:   "lsp",
			IsError: true,
			Output:  fmt.Sprintf("language server unavailable: %v. Install gopls or set CREATECODE_LSP_GOPLS.", err),
		}
	}
	return Result{Title: "lsp", IsError: true, Output: "language server error: " + err.Error()}
}

func (t LSPTool) formatLocations(locs []lsp.Location) string {
	if len(locs) == 0 {
		return "no locations"
	}
	lines := make([]string, 0, len(locs))
	for _, loc := range locs {
		lines = append(lines, fmt.Sprintf("%s:%d:%d", t.relative(loc.Path), loc.Line, loc.Column))
	}
	return strings.Join(lines, "\n")
}

func (t LSPTool) formatDiagnostics(diags []lsp.Diagnostic) string {
	if len(diags) == 0 {
		return "no diagnostics"
	}
	lines := make([]string, 0, len(diags))
	for _, d := range diags {
		lines = append(lines, fmt.Sprintf("%s:%d:%d: %s: %s", t.relative(d.Path), d.Line, d.Column, d.Severity, d.Message))
	}
	return strings.Join(lines, "\n")
}

func (t LSPTool) relative(p string) string {
	if t.WS == nil || t.WS.Root == "" {
		return p
	}
	rel, err := filepath.Rel(t.WS.Root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(rel)
}
