package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/nemuio-o/createcode/internal/risk"
)

// ReplaceTool replaces a literal string or a regexp across the files under a
// workspace-relative path. It is mutating (requires approval), workspace-scoped,
// and either applies to every matched file or reports a conflict before writing.
type ReplaceTool struct{ WS *Workspace }

func (ReplaceTool) Name() string { return "replace" }
func (ReplaceTool) Description() string {
	return "Replace a literal string or regexp across files under a path (workspace-scoped)."
}
func (ReplaceTool) RequiresApproval() bool { return true }
func (ReplaceTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"pattern":{"type":"string"},"replacement":{"type":"string"},"path":{"type":"string"},"glob":{"type":"string"},"regex":{"type":"boolean"},"max_files":{"type":"integer"}},"required":["pattern","replacement"]}`)
}

func (t ReplaceTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Pattern     string `json:"pattern"`
		Replacement string `json:"replacement"`
		Path        string `json:"path"`
		Glob        string `json:"glob"`
		Regex       bool   `json:"regex"`
		MaxFiles    int    `json:"max_files"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	if a.Pattern == "" {
		return Result{}, fmt.Errorf("pattern must not be empty")
	}
	root := t.WS.Root
	if strings.TrimSpace(a.Path) != "" {
		abs, err := t.WS.Resolve(a.Path)
		if err != nil {
			return Result{}, err
		}
		root = abs
	}
	// A replace aimed at a protected path itself has passed the approval
	// gate, so it may rewrite there; a wider replace skips protected paths.
	rootProtected := false
	if rel, err := filepath.Rel(t.WS.Root, root); err == nil && rel != "." {
		rootProtected = risk.IsProtected(filepath.ToSlash(rel))
	}
	glob := strings.TrimSpace(a.Glob)
	if glob == "" {
		glob = "*"
	}
	maxFiles := a.MaxFiles
	if maxFiles <= 0 {
		maxFiles = 100
	}
	var re *regexp.Regexp
	if a.Regex {
		var err error
		re, err = regexp.Compile(a.Pattern)
		if err != nil {
			return Result{}, fmt.Errorf("invalid regexp: %w", err)
		}
	}
	// Resolve the workspace root once so a symlinked file inside the workspace
	// cannot be read or written through to a path outside it.
	realRoot := t.WS.Root
	if r, err := filepath.EvalSymlinks(t.WS.Root); err == nil {
		realRoot = r
	}

	type edit struct {
		abs     string
		rel     string
		orig    []byte
		updated string
		n       int
	}
	var edits []edit
	truncated := false
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		// Protected paths (hooks, CI workflows, agent and editor config, .env
		// files) are never rewritten in bulk; edit them one by one, which goes
		// through the approval gate.
		if rel, rerr := filepath.Rel(t.WS.Root, p); rerr == nil && rel != "." && !rootProtected && risk.IsProtected(filepath.ToSlash(rel)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		// Never follow a symlink (a file symlink could point outside the
		// workspace) and require the real path to stay within the workspace.
		if d.Type()&os.ModeSymlink != 0 || !withinRealRoot(realRoot, p) {
			return nil
		}
		if ok, _ := filepath.Match(glob, d.Name()); !ok {
			return nil
		}
		// Do not touch files covered by a path deny glob.
		if rel, rerr := filepath.Rel(t.WS.Root, p); rerr == nil && t.WS.denied(filepath.ToSlash(rel)) {
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil || bytesLooksBinary(data) {
			return nil
		}
		text := string(data)
		var updated string
		var n int
		if re != nil {
			n = len(re.FindAllStringIndex(text, -1))
			if n == 0 {
				return nil
			}
			updated = re.ReplaceAllString(text, a.Replacement)
		} else {
			n = strings.Count(text, a.Pattern)
			if n == 0 {
				return nil
			}
			updated = strings.ReplaceAll(text, a.Pattern, a.Replacement)
		}
		if len(edits) >= maxFiles {
			truncated = true
			return filepath.SkipAll
		}
		rel, _ := filepath.Rel(t.WS.Root, p)
		edits = append(edits, edit{abs: p, rel: filepath.ToSlash(rel), orig: data, updated: updated, n: n})
		return nil
	})

	// Verify every target first so a single conflict aborts before any write.
	for _, e := range edits {
		if err := checkNoNewSecret(e.rel, e.orig, []byte(e.updated)); err != nil {
			return Result{}, err
		}
		if err := t.WS.checkWrite(e.abs); err != nil {
			return Result{}, err
		}
	}
	total := 0
	var lines []string
	for _, e := range edits {
		t.WS.recordBeforeOp(e.abs, "edit")
		if err := os.WriteFile(e.abs, []byte(e.updated), 0o644); err != nil {
			return Result{}, err
		}
		t.WS.noteWrite(e.abs, []byte(e.updated))
		t.WS.recordAfterOp(e.abs, "edit")
		total += e.n
		lines = append(lines, fmt.Sprintf("%s (%d)", e.rel, e.n))
	}
	sort.Strings(lines)
	out := fmt.Sprintf("replaced %d occurrence(s) in %d file(s)", total, len(edits))
	if len(lines) > 0 {
		out += "\n" + strings.Join(lines, "\n")
	}
	if truncated {
		out += fmt.Sprintf("\n(stopped at max_files=%d)", maxFiles)
	}
	return Result{Title: a.Pattern, Output: out}, nil
}
