package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// CopyTool copies a file or directory within the workspace.
type CopyTool struct{ WS *Workspace }

func (CopyTool) Name() string { return "copy" }
func (CopyTool) Description() string {
	return "Copy a file or directory within the workspace. An existing file destination needs overwrite; a directory destination must not exist yet."
}
func (CopyTool) RequiresApproval() bool { return true }
func (CopyTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"from":{"type":"string"},"to":{"type":"string"},"overwrite":{"type":"boolean"}},"required":["from","to"]}`)
}

func (t CopyTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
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
	info, err := os.Lstat(src)
	if err != nil {
		return Result{}, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return Result{}, fmt.Errorf("refusing to copy a symlink: %s", a.From)
	}
	if info.IsDir() {
		if rel, err := filepath.Rel(src, dst); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return Result{}, fmt.Errorf("cannot copy a directory into itself: %s -> %s", a.From, a.To)
		}
		if _, err := os.Lstat(dst); err == nil {
			return Result{}, fmt.Errorf("destination already exists: %s", a.To)
		}
		if err := t.copyDir(src, dst); err != nil {
			return Result{}, err
		}
	} else {
		if sd, serr := os.Lstat(dst); serr == nil && sd.IsDir() {
			dst = filepath.Join(dst, filepath.Base(src))
		}
		if err := t.copyFile(src, dst, a.Overwrite); err != nil {
			return Result{}, err
		}
	}
	return Result{Title: "copy", Output: fmt.Sprintf("copied %s -> %s", filepath.ToSlash(a.From), filepath.ToSlash(a.To))}, nil
}

func (t CopyTool) copyFile(src, dst string, overwrite bool) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if dstInfo, err := os.Lstat(dst); err == nil {
		if !overwrite {
			if dstInfo.Mode().IsRegular() && dstInfo.Mode().Perm() == info.Mode().Perm() {
				if data, readErr := os.ReadFile(src); readErr == nil {
					if existing, readErr := os.ReadFile(dst); readErr == nil && bytes.Equal(existing, data) {
						return nil
					}
				}
			}
			return fmt.Errorf("destination already exists: %s (set overwrite to replace)", filepath.ToSlash(dst))
		}
		if err := t.WS.checkWrite(dst); err != nil {
			return err
		}
		t.WS.recordBefore(dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	var existing []byte
	if _, statErr := os.Lstat(dst); statErr == nil {
		existing, _ = os.ReadFile(dst)
	}
	if err := checkNoNewSecret(filepath.ToSlash(dst), existing, data); err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, info.Mode().Perm()); err != nil {
		return err
	}
	t.WS.noteWrite(dst, data)
	t.WS.recordAfterOp(dst, "write")
	return nil
}

func (t CopyTool) copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			return nil // don't follow links out of the tree
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		default:
			return t.copyFile(p, target, false)
		}
	})
}
