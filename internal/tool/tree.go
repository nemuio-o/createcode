package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// TreeTool lists the workspace as an indented tree. It is read-only and respects
// the workspace boundary and any deny globs.
type TreeTool struct{ WS *Workspace }

func (TreeTool) Name() string { return "tree" }
func (TreeTool) Description() string {
	return "List workspace files as an indented tree (optional path, depth, and entry cap)."
}
func (TreeTool) RequiresApproval() bool { return false }
func (TreeTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"depth":{"type":"integer"},"max_entries":{"type":"integer"}}}`)
}

func (t TreeTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path       string `json:"path"`
		Depth      int    `json:"depth"`
		MaxEntries int    `json:"max_entries"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	label := "."
	root := t.WS.Root
	if strings.TrimSpace(a.Path) != "" {
		abs, err := t.WS.Resolve(a.Path)
		if err != nil {
			return Result{}, err
		}
		root = abs
		label = filepath.ToSlash(a.Path)
	}
	depth := a.Depth
	if depth <= 0 {
		depth = 2
	}
	if depth > 6 {
		depth = 6
	}
	maxEntries := a.MaxEntries
	if maxEntries <= 0 {
		maxEntries = 200
	}

	var b strings.Builder
	b.WriteString(label + "\n")
	count := 0
	truncated := false

	var walk func(dir string, level int)
	walk = func(dir string, level int) {
		if level > depth || truncated {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			di, dj := entries[i].IsDir(), entries[j].IsDir()
			if di != dj {
				return di // directories first
			}
			return entries[i].Name() < entries[j].Name()
		})
		for _, e := range entries {
			if e.Name() == ".git" {
				continue
			}
			p := filepath.Join(dir, e.Name())
			rel, err := filepath.Rel(t.WS.Root, p)
			if err != nil {
				continue
			}
			if t.WS.denied(filepath.ToSlash(rel)) {
				continue
			}
			if count >= maxEntries {
				truncated = true
				return
			}
			count++
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			b.WriteString(strings.Repeat("  ", level) + name + "\n")
			if e.IsDir() {
				walk(p, level+1)
			}
		}
	}
	walk(root, 1)
	if truncated {
		fmt.Fprintf(&b, "(truncated at %d entries)\n", maxEntries)
	}
	return Result{Title: label, Output: strings.TrimRight(b.String(), "\n")}, nil
}
