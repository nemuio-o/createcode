package tool

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/risk"
)

// The OS sandbox lets a command write anywhere in the workspace, including
// protected paths (Git hooks and config, CI workflows, agent and editor
// config, .env files): an AppContainer deny ACE is not applied on every host.
// So a sandboxed run is bracketed instead:
//
//   - before: the protected contents are copied into memory, and the
//     protected directories (and every directory above them) are pinned by
//     the sandbox so they cannot be renamed or deleted;
//   - after: any protected file the run changed or removed is restored, and
//     anything the run added under a protected path is removed.
//
// The command is told what was undone, so it can ask for approval instead.

// gitProtected are the parts of a .git directory whose contents later run
// code or redirect Git. Objects, refs and the index stay outside the check so
// commits work in the sandbox.
var gitProtected = []string{"hooks", "config", "info", "modules"}

// createcodeRuntime are .createcode entries the server itself writes during a
// run (logs, history, caches, the database) or that hold whole checkouts or a
// browser profile; they are not part of the check.
var createcodeRuntime = map[string]bool{
	"worktrees": true, "audit": true, "verify": true, "comments.json": true, "bgjobs": true,
	"browser-profile": true, "cli-history": true, "serve.log": true, "knowledge": true,
	"shares": true, "update-cache.json": true, "sandbox-undone": true,
}

// Snapshot limits. A workspace whose protected contents exceed them does not
// run commands in the sandbox without approval.
const (
	maxProtectedEntries = 20000
	maxProtectedBytes   = 64 << 20
)

var errProtectedTooLarge = errors.New("protected paths (Git hooks and config, agent and editor config) are too large to check after a sandboxed run")

type protectedEntry struct {
	mode    fs.FileMode
	content []byte // regular files only
	link    string // symlinks only
}

// shellProtection is the snapshot taken before a sandboxed run.
type shellProtection struct {
	root    string
	roots   []string                  // checked roots, relative and slash-separated
	entries map[string]protectedEntry // every entry under a checked root
	pins    []string                  // absolute directories the sandbox pins
}

// protectedRoots lists the workspace-relative protected roots to check.
func protectedRoots(root string) []string {
	var out []string
	for _, rel := range risk.ProtectedPaths() {
		if strings.ContainsAny(rel, "*?[") {
			continue // .env* is matched against the root listing below
		}
		if rel == ".git" {
			if info, err := os.Lstat(filepath.Join(root, ".git")); err == nil && info.IsDir() {
				for _, sub := range gitProtected {
					out = append(out, ".git/"+sub)
				}
				continue
			}
		}
		out = append(out, rel)
	}
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			if isEnvFile(e.Name()) {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}

func isEnvFile(name string) bool {
	return risk.IsProtected(name) && strings.HasPrefix(strings.ToLower(name), ".env") && !strings.EqualFold(name, ".envrc")
}

// skipProtected reports protected-tree entries that are not checked: server
// runtime files under .createcode, whole checkouts under .claude/worktrees,
// and the object stores of submodules under .git/modules (only their hooks,
// config and info are checked, like the top-level .git).
func skipProtected(rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return false
	}
	switch parts[0] {
	case ".createcode":
		return createcodeRuntime[parts[1]] || strings.HasPrefix(parts[1], "createcode.db")
	case ".claude":
		return parts[1] == "worktrees"
	case ".git":
		i := 1
		for i+1 < len(parts) && parts[i] == "modules" {
			i += 2
		}
		return i >= 3 && i < len(parts) && !containsString(gitProtected, parts[i])
	}
	return false
}

func snapshotShellProtection(root string) (shellProtection, error) {
	p := shellProtection{root: root, entries: map[string]protectedEntry{}}
	p.roots = protectedRoots(root)
	total := 0
	for _, rel := range p.roots {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		err := filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			r, rerr := filepath.Rel(root, path)
			if rerr != nil {
				return rerr
			}
			r = filepath.ToSlash(r)
			if skipProtected(r) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			info, ierr := d.Info()
			if ierr != nil {
				return ierr
			}
			e := protectedEntry{mode: info.Mode()}
			switch {
			case info.Mode()&fs.ModeSymlink != 0:
				e.link, _ = os.Readlink(path)
			case info.Mode().IsRegular():
				total += int(info.Size())
				if total > maxProtectedBytes {
					return errProtectedTooLarge
				}
				data, rerr := os.ReadFile(path)
				if rerr != nil {
					return rerr
				}
				e.content = data
			}
			p.entries[r] = e
			if len(p.entries) > maxProtectedEntries {
				return errProtectedTooLarge
			}
			return nil
		})
		if err != nil {
			return shellProtection{}, err
		}
	}
	// Pin the protected directories that exist (the sandbox also pins every
	// directory above them, up to the workspace root), so the run cannot move
	// one aside and put a planted copy in its place.
	for _, rel := range append([]string{".git"}, p.roots...) {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if info, err := os.Lstat(abs); err == nil && info.IsDir() {
			p.pins = append(p.pins, abs)
		}
	}
	return p, nil
}

// undoneDir is where restore keeps the content it overwrites or removes, so
// an edit made outside the sandbox during the run is never lost.
const undoneDir = ".createcode/sandbox-undone"

// restore undoes what a run did to the protected paths and returns the
// changed paths, relative and slash-separated, plus the workspace-relative
// folder holding the overwritten content ("" when nothing was kept).
func (p shellProtection) restore() ([]string, string) {
	changed := map[string]bool{}
	backup := filepath.Join(p.root, filepath.FromSlash(undoneDir), time.Now().UTC().Format("20060102T150405.000000000Z"))
	kept := false
	keep := func(r, abs string, info fs.FileInfo) {
		if !info.Mode().IsRegular() {
			return
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return
		}
		dst := filepath.Join(backup, filepath.FromSlash(r))
		if os.MkdirAll(filepath.Dir(dst), 0o700) == nil && os.WriteFile(dst, data, 0o600) == nil {
			kept = true
		}
	}
	// Remove what the run added (deepest first), and anything whose type
	// changed, before writing originals back.
	var current []string
	for _, rel := range p.roots {
		abs := filepath.Join(p.root, filepath.FromSlash(rel))
		_ = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			r, rerr := filepath.Rel(p.root, path)
			if rerr != nil {
				return nil
			}
			r = filepath.ToSlash(r)
			if skipProtected(r) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			current = append(current, r)
			return nil
		})
	}
	for name := range rootNames(p.root) {
		if isEnvFile(name) && !containsString(p.roots, name) {
			current = append(current, name)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(current)))
	for _, r := range current {
		abs := filepath.Join(p.root, filepath.FromSlash(r))
		info, err := os.Lstat(abs)
		if err != nil {
			continue
		}
		orig, known := p.entries[r]
		if known && orig.mode.Type() == info.Mode().Type() {
			continue
		}
		keep(r, abs, info)
		removeNoFollow(abs, info)
		changed[r] = true
	}
	// Write back every original entry that is missing or differs.
	rels := make([]string, 0, len(p.entries))
	for r := range p.entries {
		rels = append(rels, r)
	}
	sort.Strings(rels)
	for _, r := range rels {
		orig := p.entries[r]
		abs := filepath.Join(p.root, filepath.FromSlash(r))
		info, err := os.Lstat(abs)
		switch {
		case orig.mode.IsDir():
			if err != nil {
				_ = os.MkdirAll(abs, orig.mode.Perm()|0o700)
				changed[r] = true
			}
		case orig.mode&fs.ModeSymlink != 0:
			if link, lerr := os.Readlink(abs); err != nil || lerr != nil || link != orig.link {
				if err == nil {
					removeNoFollow(abs, info)
				}
				_ = os.Symlink(orig.link, abs)
				changed[r] = true
			}
		case orig.mode.IsRegular():
			if err == nil {
				if data, rerr := os.ReadFile(abs); rerr == nil && bytes.Equal(data, orig.content) {
					continue
				}
				keep(r, abs, info)
			}
			_ = os.MkdirAll(filepath.Dir(abs), 0o755)
			_ = os.WriteFile(abs, orig.content, orig.mode.Perm())
			changed[r] = true
		}
	}
	out := make([]string, 0, len(changed))
	for r := range changed {
		out = append(out, r)
	}
	sort.Strings(out)
	if !kept {
		return out, ""
	}
	rel, _ := filepath.Rel(p.root, backup)
	return out, filepath.ToSlash(rel)
}

// removeNoFollow removes path; a link or junction is removed itself and
// never followed.
func removeNoFollow(path string, info fs.FileInfo) {
	if info.Mode().Type() == fs.ModeDir {
		_ = os.RemoveAll(path)
		return
	}
	_ = os.Remove(path)
}

func rootNames(root string) map[string]bool {
	out := map[string]bool{}
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			out[e.Name()] = true
		}
	}
	return out
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// protectedRestoredNote tells the agent what the sandbox undid.
func protectedRestoredNote(changed []string, kept string) string {
	const max = 10
	shown := changed
	more := ""
	if len(shown) > max {
		more = fmt.Sprintf(" and %d more", len(shown)-max)
		shown = shown[:max]
	}
	return fmt.Sprintf("[Undid changes to protected paths: %s%s. "+
		"Git hooks and config, CI workflows, agent or editor config, and .env files change only with the user's approval: "+
		"use the write or edit tool, or retry with sandbox: false.%s]", strings.Join(shown, ", "), more, keptNote(kept))
}

func keptNote(kept string) string {
	if kept == "" {
		return ""
	}
	return " The overwritten content is kept in " + kept + "."
}
