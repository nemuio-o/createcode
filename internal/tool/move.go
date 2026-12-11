package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MoveTool moves or renames a file or directory inside the workspace.
type MoveTool struct{ WS *Workspace }

func (MoveTool) Name() string { return "move" }
func (MoveTool) Description() string {
	return "Move or rename a file or directory within the workspace (creates the destination's parent directories). Set overwrite to replace an existing destination."
}
func (MoveTool) RequiresApproval() bool { return true }
func (MoveTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"from":{"type":"string"},"to":{"type":"string"},"overwrite":{"type":"boolean"}},"required":["from","to"]}`)
}

func (t MoveTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	src, err := t.WS.Resolve(a.From)
	if err != nil {
		return Result{}, err
	}
	dst, err := t.WS.Resolve(a.To)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(src); err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(dst); err != nil {
		return Result{}, err
	}
	if src == dst {
		return Result{}, fmt.Errorf("from and to are the same path: %s", a.From)
	}
	info, err := os.Stat(src)
	if err != nil {
		return Result{}, err
	}
	if info.IsDir() {
		if rel, err := filepath.Rel(src, dst); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return Result{}, fmt.Errorf("cannot move a directory into itself: %s -> %s", a.From, a.To)
		}
	}
	if _, err := os.Lstat(dst); err == nil {
		if !a.Overwrite {
			return Result{}, fmt.Errorf("destination already exists: %s (set overwrite to replace)", a.To)
		}
		if err := t.WS.checkWrite(dst); err != nil {
			return Result{}, err
		}
		t.WS.recordBeforeOp(dst, "write")
	} else if !info.IsDir() {
		t.WS.recordBeforeOp(dst, "write")
	}
	if !info.IsDir() {
		t.WS.recordBeforeOp(src, "delete")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return Result{}, err
	}
	if err := os.Rename(src, dst); err != nil {
		return Result{}, err
	}
	if !info.IsDir() {
		if data, err := os.ReadFile(dst); err == nil {
			t.WS.noteWrite(dst, data)
		}
		t.WS.recordAfterOp(dst, "write")
		t.WS.recordAfterOp(src, "delete")
	}
	return Result{Title: "move", Output: fmt.Sprintf("moved %s -> %s", filepath.ToSlash(a.From), filepath.ToSlash(a.To))}, nil
}
