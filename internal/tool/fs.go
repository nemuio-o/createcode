package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ---- read ----

type ReadTool struct{ WS *Workspace }

func (ReadTool) Name() string           { return "read" }
func (ReadTool) Description() string    { return "Read a UTF-8 file (path is relative to the workspace)." }
func (ReadTool) RequiresApproval() bool { return false }
func (ReadTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"offset":{"type":"integer"},"limit":{"type":"integer"}},"required":["path"]}`)
}

func (t ReadTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	abs, err := t.WS.ResolveRead(a.Path)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(abs); err != nil {
		return Result{}, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return Result{}, err
	}
	t.WS.noteRead(abs, data)
	lines := strings.Split(string(data), "\n")
	if a.Offset > 0 {
		if a.Offset > len(lines) {
			return Result{Title: a.Path, Output: ""}, nil
		}
		lines = lines[a.Offset-1:]
	}
	if a.Limit > 0 && a.Limit < len(lines) {
		lines = lines[:a.Limit]
	}
	return Result{Title: a.Path, Output: strings.Join(lines, "\n")}, nil
}

// ---- write ----

type WriteTool struct{ WS *Workspace }

func (WriteTool) Name() string { return "write" }
func (WriteTool) Description() string {
	return "Write a file (creates parent directories). Overwrites if it exists."
}
func (WriteTool) RequiresApproval() bool { return true }
func (WriteTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`)
}

func (t WriteTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	abs, err := t.WS.Resolve(a.Path)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(abs); err != nil {
		return Result{}, err
	}
	if err := t.WS.checkWrite(abs); err != nil {
		return Result{}, err
	}
	existing, readErr := os.ReadFile(abs)
	existed := readErr == nil
	if existed && bytes.Equal(existing, []byte(a.Content)) {
		return Result{Title: a.Path, Output: fmt.Sprintf("%s already contains the requested content", a.Path)}, nil
	} else if readErr != nil && !os.IsNotExist(readErr) {
		return Result{}, readErr
	}
	if err := checkNoNewSecret(a.Path, existing, []byte(a.Content)); err != nil {
		return Result{}, err
	}
	t.WS.recordBeforeOp(abs, "write")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(abs, []byte(a.Content), 0o644); err != nil {
		return Result{}, err
	}
	if err := applyEditorConfig(abs, existed, existing); err != nil {
		return Result{}, err
	}
	formatStatus := autoFormat(ctx, t.WS, abs)
	final, err := os.ReadFile(abs)
	if err != nil {
		return Result{}, err
	}
	t.WS.noteWrite(abs, final)
	t.WS.recordAfterOp(abs, "write")
	out := withFormatStatus(fmt.Sprintf("wrote %d bytes to %s", len(final), a.Path), formatStatus)
	return Result{Title: a.Path, Output: out}, nil
}

// ---- edit ----

type EditTool struct{ WS *Workspace }

func (EditTool) Name() string { return "edit" }
func (EditTool) Description() string {
	return "Replace one occurrence of old with new in a file (set all to replace every occurrence)."
}
func (EditTool) RequiresApproval() bool { return true }
func (EditTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"old":{"type":"string"},"new":{"type":"string"},"all":{"type":"boolean"},"force":{"type":"boolean"},"line":{"type":"integer"}},"required":["path","old","new"]}`)
}

const minEditAnchorLen = 8

func (t EditTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path  string `json:"path"`
		Old   string `json:"old"`
		New   string `json:"new"`
		All   bool   `json:"all"`
		Force bool   `json:"force"`
		Line  int    `json:"line"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	if a.Old == "" {
		return Result{}, fmt.Errorf("old string must not be empty")
	}
	if a.Line < 0 {
		return Result{}, fmt.Errorf("line must be at least 1")
	}
	abs, err := t.WS.Resolve(a.Path)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(abs); err != nil {
		return Result{}, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return Result{}, err
	}
	text := string(data)
	if a.Line == 0 && !a.Force && utf8.RuneCountInString(a.Old) < minEditAnchorLen {
		return Result{}, fmt.Errorf("old string is too short (%d characters; minimum is %d), so it may match unintended locations in %s; provide a longer old string with more context, set line to search from a specific line, or set force:true to override",
			utf8.RuneCountInString(a.Old), minEditAnchorLen, a.Path)
	}
	search := text
	start := 0
	if a.Line > 0 {
		start, err = lineStartOffset(text, a.Line)
		if err != nil {
			return Result{}, fmt.Errorf("%s in %s", err, a.Path)
		}
		search = text[start:]
	}
	count := strings.Count(search, a.Old)
	if count == 0 {
		return Result{}, fmt.Errorf("old string not found in %s", a.Path)
	}
	if count > 1 && !a.All {
		return Result{}, fmt.Errorf("old string matches %d locations in %s; refusing to replace. Provide a longer old string with more surrounding context, or set all:true to replace every occurrence", count, a.Path)
	}
	updated := search
	if a.All {
		updated = strings.ReplaceAll(search, a.Old, a.New)
	} else {
		updated = strings.Replace(search, a.Old, a.New, 1)
	}
	if start > 0 {
		updated = text[:start] + updated
	}
	if err := checkNoNewSecret(a.Path, data, []byte(updated)); err != nil {
		return Result{}, err
	}
	if err := t.WS.checkWrite(abs); err != nil {
		return Result{}, err
	}
	t.WS.recordBeforeOp(abs, "edit")
	if err := os.WriteFile(abs, []byte(updated), 0o644); err != nil {
		return Result{}, err
	}
	if err := applyEditorConfig(abs, true, data); err != nil {
		return Result{}, err
	}
	formatStatus := autoFormat(ctx, t.WS, abs)
	final, err := os.ReadFile(abs)
	if err != nil {
		return Result{}, err
	}
	t.WS.noteWrite(abs, final)
	t.WS.recordAfterOp(abs, "edit")
	out := withFormatStatus(fmt.Sprintf("replaced %d occurrence(s) in %s", count, a.Path), formatStatus)
	return Result{Title: a.Path, Output: out}, nil
}

// lineStartOffset returns the byte offset where the 1-based line begins.
func lineStartOffset(text string, line int) (int, error) {
	if line <= 1 {
		return 0, nil
	}
	offset := 0
	for l := 1; l < line; l++ {
		next := strings.IndexByte(text[offset:], '\n')
		if next < 0 {
			return 0, fmt.Errorf("line %d is past the end of the file", line)
		}
		offset += next + 1
	}
	return offset, nil
}

// ---- glob ----

type GlobTool struct{ WS *Workspace }

func (GlobTool) Name() string { return "glob" }
func (GlobTool) Description() string {
	return "List files matching a glob pattern (e.g. **/*.go is not supported; use dir patterns like internal/*/*.go)."
}
func (GlobTool) RequiresApproval() bool { return false }
func (GlobTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"pattern":{"type":"string"}},"required":["pattern"]}`)
}

func (t GlobTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Pattern string `json:"pattern"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(a.Pattern) == "" {
		return Result{}, fmt.Errorf("empty pattern")
	}
	absPattern := looksAbsolute(a.Pattern)
	if absPattern {
		if err := t.WS.CheckGlob(a.Pattern); err != nil {
			return Result{}, err
		}
	}
	pattern := filepath.FromSlash(a.Pattern)
	if !absPattern {
		pattern = filepath.Join(t.WS.Root, pattern)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return Result{}, err
	}
	var rels []string
	for _, m := range matches {
		// A symlink must not expose a path outside what is allowed.
		if !t.WS.AllowedReadPath(m) {
			continue
		}
		rel, err := filepath.Rel(t.WS.Root, m)
		if err != nil {
			continue
		}
		slash := filepath.ToSlash(rel)
		if strings.HasPrefix(slash, "../") || slash == ".." {
			// An explicitly allowed external match is reported by its absolute path.
			slash = filepath.ToSlash(filepath.Clean(m))
		} else if t.WS.denied(slash) {
			// A deny glob hides denied paths from listings (name enumeration).
			continue
		}
		rels = append(rels, slash)
	}
	return Result{Title: a.Pattern, Output: strings.Join(rels, "\n")}, nil
}

// ---- grep ----

type GrepTool struct{ WS *Workspace }

func (GrepTool) Name() string { return "grep" }
func (GrepTool) Description() string {
	return "Search files for a regular expression; returns path:line: text."
}
func (GrepTool) RequiresApproval() bool { return false }
func (GrepTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"pattern":{"type":"string"},"path":{"type":"string"}},"required":["pattern"]}`)
}

func (t GrepTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	re, err := regexp.Compile(a.Pattern)
	if err != nil {
		return Result{}, fmt.Errorf("invalid regexp: %w", err)
	}
	root := t.WS.Root
	if a.Path != "" {
		root, err = t.WS.Resolve(a.Path)
		if err != nil {
			return Result{}, err
		}
	}
	var out []string
	truncated := false
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		// A symlink must not expose or read a path outside what is allowed.
		if !t.WS.AllowedReadPath(p) {
			return nil
		}
		rel, _ := filepath.Rel(t.WS.Root, p)
		slash := filepath.ToSlash(rel)
		if strings.HasPrefix(slash, "../") || slash == ".." {
			slash = filepath.ToSlash(filepath.Clean(p))
		} else if t.WS.denied(slash) {
			// A deny glob hides denied files from search (content leak).
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil || bytesLooksBinary(data) {
			return nil
		}
		for i, line := range strings.Split(string(data), "\n") {
			if re.MatchString(line) {
				out = append(out, fmt.Sprintf("%s:%d: %s", slash, i+1, line))
				if len(out) >= 200 {
					truncated = true
					return filepath.SkipAll
				}
			}
		}
		return nil
	})
	output := strings.Join(out, "\n")
	if truncated {
		output += "\n(truncated at 200 matches)"
	}
	return Result{Title: a.Pattern, Output: output}, nil
}

func bytesLooksBinary(b []byte) bool {
	n := len(b)
	if n > 8000 {
		n = 8000
	}
	for i := 0; i < n; i++ {
		if b[i] == 0 {
			return true
		}
	}
	return false
}
