package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/risk"
)

// RefactorTool applies an AST-based `gofmt -r` rewrite rule ("old -> new") to
// Go files in the workspace, so a migration is not limited to literal text.
type RefactorTool struct{ WS *Workspace }

func (RefactorTool) Name() string { return "refactor" }
func (RefactorTool) Description() string {
	return "Apply a gofmt rewrite rule to Go files in the workspace: {rule: \"old -> new\", glob?, dry_run?}. Uses AST rewriting, so it is safer than literal replacement."
}
func (RefactorTool) RequiresApproval() bool { return true }
func (RefactorTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"rule":{"type":"string"},"glob":{"type":"string"},"dry_run":{"type":"boolean"}},"required":["rule"]}`)
}

func (t RefactorTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Rule   string `json:"rule"`
		Glob   string `json:"glob"`
		DryRun bool   `json:"dry_run"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	if !strings.Contains(a.Rule, "->") {
		return Result{}, fmt.Errorf("rule must have the form \"old -> new\"")
	}
	files, err := t.goFiles(a.Glob)
	if err != nil {
		return Result{}, err
	}
	if len(files) == 0 {
		return Result{Title: "refactor", Output: "no Go files matched"}, nil
	}
	var changed []string
	var lastErr error
	ok := false
	for _, abs := range files {
		rel, _ := filepath.Rel(t.WS.Root, abs)
		rel = filepath.ToSlash(rel)
		orig, err := os.ReadFile(abs)
		if err != nil {
			continue
		}
		updated, err := gofmtRewrite(a.Rule, orig)
		if err != nil {
			lastErr = err
			continue
		}
		ok = true
		if bytes.Equal(orig, updated) {
			continue
		}
		if err := checkNoNewSecret(rel, orig, updated); err != nil {
			return Result{}, err
		}
		changed = append(changed, rel)
		if a.DryRun {
			continue
		}
		if err := t.WS.checkWrite(abs); err != nil {
			return Result{}, err
		}
		t.WS.recordBeforeOp(abs, "edit")
		if err := os.WriteFile(abs, updated, 0o644); err != nil {
			return Result{}, err
		}
		t.WS.noteWrite(abs, updated)
		t.WS.recordAfterOp(abs, "edit")
	}
	if len(changed) == 0 {
		if !ok && lastErr != nil {
			return Result{}, lastErr
		}
		return Result{Title: "refactor", Output: "no changes"}, nil
	}
	verb := "refactored"
	if a.DryRun {
		verb = "would refactor"
	}
	return Result{Title: "refactor", Output: fmt.Sprintf("%s %d file(s):\n%s", verb, len(changed), strings.Join(changed, "\n"))}, nil
}

func (t RefactorTool) goFiles(glob string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(t.WS.Root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		// Protected paths are never rewritten in bulk (see ReplaceTool).
		if rel, rerr := filepath.Rel(t.WS.Root, p); rerr == nil && rel != "." && risk.IsProtected(filepath.ToSlash(rel)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(d.Name()) != ".go" {
			return nil
		}
		rel, rerr := filepath.Rel(t.WS.Root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if t.WS.denied(rel) {
			return nil
		}
		if glob != "" && !approval.MatchPath(glob, rel) {
			return nil
		}
		files = append(files, p)
		return nil
	})
	return files, err
}

// gofmtRewrite runs `gofmt -r rule` on src and returns the formatted output
// without touching the file.
func gofmtRewrite(rule string, src []byte) ([]byte, error) {
	cmd := exec.Command("gofmt", "-r", rule)
	cmd.Stdin = bytes.NewReader(src)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("gofmt -r: %s", msg)
	}
	return out.Bytes(), nil
}
