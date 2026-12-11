package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// planWriteMaxBytes caps plan/note writes so a plan-mode run cannot fill the
// workspace with an accidental dump.
const planWriteMaxBytes = 256 * 1024

// PlanWriteTool writes Markdown plans and notes during plan mode. Code changes
// stay blocked: the mode explains its direction, and build mode implements it.
type PlanWriteTool struct{ WS *Workspace }

func (PlanWriteTool) Name() string { return "plan_write" }
func (PlanWriteTool) Description() string {
	return "Write a Markdown plan or note during plan mode: {path, content, mode}. mode is create (default), append, or overwrite. Only .md and .markdown files inside the workspace are allowed; code changes belong in build mode."
}
func (PlanWriteTool) RequiresApproval() bool  { return false }
func (PlanWriteTool) TracksSideEffects() bool { return true }
func (PlanWriteTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"workspace-relative .md or .markdown path"},"content":{"type":"string"},"mode":{"type":"string","enum":["create","append","overwrite"],"default":"create"}},"required":["path","content"]}`)
}

func (t PlanWriteTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Mode    string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	mode := strings.ToLower(strings.TrimSpace(a.Mode))
	if mode == "" {
		mode = "create"
	}
	switch mode {
	case "create", "append", "overwrite":
	default:
		return Result{}, fmt.Errorf("plan_write: mode must be create, append, or overwrite, got %q", a.Mode)
	}
	if strings.TrimSpace(a.Path) == "" {
		return Result{}, fmt.Errorf("plan_write: path is required")
	}
	if filepath.IsAbs(a.Path) {
		return Result{}, fmt.Errorf("plan_write: path must be relative to the workspace: %s", a.Path)
	}
	abs, err := t.WS.Resolve(a.Path)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(abs); err != nil {
		return Result{}, err
	}
	switch strings.ToLower(filepath.Ext(abs)) {
	case ".md", ".markdown":
	default:
		return Result{}, fmt.Errorf("plan_write: only .md and .markdown files are allowed in plan mode: %s is not a Markdown plan or note, because implementation changes belong in build mode", a.Path)
	}

	existing, readErr := os.ReadFile(abs)
	existed := readErr == nil
	if readErr != nil && !os.IsNotExist(readErr) {
		return Result{}, readErr
	}
	if mode == "create" && existed {
		return Result{}, fmt.Errorf("plan_write: %s already exists; use mode=overwrite or mode=append", a.Path)
	}
	if err := t.WS.checkWrite(abs); err != nil {
		return Result{}, err
	}

	var content []byte
	switch mode {
	case "append":
		content = append(append([]byte(nil), existing...), a.Content...)
	default:
		content = []byte(a.Content)
	}
	if len(content) > planWriteMaxBytes {
		return Result{}, fmt.Errorf("plan_write: final file would be %d bytes, over the %d byte limit; keep Markdown plans and notes small", len(content), planWriteMaxBytes)
	}
	if err := checkNoNewSecret(a.Path, existing, content); err != nil {
		return Result{}, err
	}

	t.WS.recordBefore(abs)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(abs, content, 0o644); err != nil {
		return Result{}, err
	}
	t.WS.noteWrite(abs, content)
	t.WS.recordAfterOp(abs, "write")
	out := fmt.Sprintf("wrote %d bytes to %s (mode=%s). plan mode allows only .md and .markdown files because code changes belong in build mode.", len(content), a.Path, mode)
	return Result{Title: a.Path, Output: out}, nil
}
