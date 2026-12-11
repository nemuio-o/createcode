// Package workspacetrust records which folders the user trusts, following the
// VS Code Workspace Trust model.
//
// A workspace that is not trusted runs in Restricted Mode: configuration the
// repository ships with that would widen what runs without asking
// (.createcode/permissions allow rules, .createcode/hooks.json) is ignored
// until the user grants trust. Restrictions the repository declares (deny,
// ask, deny_path, deny_cmd) still apply, because they can only narrow access.
//
// Trust is inherited: trusting a folder trusts every folder below it. The
// nearest recorded ancestor decides, so an explicit "not trusted" entry on a
// child overrides a trusted parent. The store lives in the user config
// directory so a cloned repository cannot bring its own trust with it.
package workspacetrust

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Entry is one recorded decision.
type Entry struct {
	Path      string    `json:"path"`
	Trusted   bool      `json:"trusted"`
	UpdatedAt time.Time `json:"updated_at"`
}

type file struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// Decision explains whether a workspace is trusted and why.
type Decision struct {
	// Root is the canonical workspace path that was checked.
	Root string `json:"root"`
	// Trusted is false for Restricted Mode.
	Trusted bool `json:"trusted"`
	// Source is the recorded path that decided, empty when nothing matched.
	Source string `json:"source,omitempty"`
	// Inherited is true when Source is an ancestor of Root.
	Inherited bool `json:"inherited"`
	// Error is set when the store could not be read; the workspace is then
	// treated as not trusted (fail closed).
	Error string `json:"error,omitempty"`
}

// ErrFilesystemRoot is returned when asked to trust a volume or filesystem
// root, which would silently trust every folder on the disk.
var ErrFilesystemRoot = errors.New("refusing to trust a filesystem root; choose a project or parent folder instead")

// Canonical returns the absolute, symlink-resolved, cleaned form of path that
// trust decisions compare. On Windows it is lower-cased because the file
// system is case-insensitive.
func Canonical(path string) string {
	p, err := filepath.Abs(path)
	if err != nil {
		p = filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// StorePath is where trust decisions are kept.
func StorePath() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "createcode", "workspace-trust.json"), nil
}

func load() (file, error) {
	var f file
	path, err := StorePath()
	if err != nil {
		return f, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return f, fmt.Errorf("workspace trust store %s is corrupt: %w", path, err)
	}
	return f, nil
}

// within reports whether child equals parent or lies below it.
func within(child, parent string) bool {
	if child == parent {
		return true
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." {
		return err == nil
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func decide(entries []Entry, root string) Decision {
	d := Decision{Root: root}
	best := -1
	for i, e := range entries {
		p := filepath.Clean(e.Path)
		if !within(root, p) {
			continue
		}
		if best < 0 || len(p) > len(filepath.Clean(entries[best].Path)) {
			best = i
		}
	}
	if best >= 0 {
		e := entries[best]
		d.Trusted = e.Trusted
		d.Source = filepath.Clean(e.Path)
		d.Inherited = d.Source != root
	}
	return d
}

// Check returns the trust decision for root. Any error reading the store makes
// the workspace untrusted.
func Check(root string) Decision {
	c := Canonical(root)
	f, err := load()
	if err != nil {
		return Decision{Root: c, Error: err.Error()}
	}
	return decide(f.Entries, c)
}

// IsTrusted reports whether root runs outside Restricted Mode.
func IsTrusted(root string) bool {
	return Check(root).Trusted
}

// List returns every recorded decision, sorted by path.
func List() ([]Entry, error) {
	f, err := load()
	if err != nil {
		return nil, err
	}
	out := append([]Entry(nil), f.Entries...)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func isFilesystemRoot(p string) bool {
	return filepath.Dir(p) == p
}

// Set records an explicit decision for path (trusted or not trusted).
func Set(path string, trusted bool) error {
	c := Canonical(path)
	if trusted && isFilesystemRoot(c) {
		return ErrFilesystemRoot
	}
	return mutate(func(f *file) {
		now := time.Now().UTC()
		for i := range f.Entries {
			if filepath.Clean(f.Entries[i].Path) == c {
				f.Entries[i].Trusted = trusted
				f.Entries[i].UpdatedAt = now
				return
			}
		}
		f.Entries = append(f.Entries, Entry{Path: c, Trusted: trusted, UpdatedAt: now})
	})
}

// Forget removes the decision recorded for exactly path; ancestors still apply.
func Forget(path string) error {
	c := Canonical(path)
	return mutate(func(f *file) {
		kept := f.Entries[:0]
		for _, e := range f.Entries {
			if filepath.Clean(e.Path) != c {
				kept = append(kept, e)
			}
		}
		f.Entries = kept
	})
}

func mutate(change func(*file)) error {
	path, err := StorePath()
	if err != nil {
		return err
	}
	release, err := acquireLock(path)
	if err != nil {
		return err
	}
	defer release()
	// A corrupt store aborts the write instead of silently replacing every
	// recorded decision.
	f, err := load()
	if err != nil {
		return err
	}
	change(&f)
	f.Version = 1
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".workspace-trust-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

const (
	lockWait  = 3 * time.Second
	lockStale = 30 * time.Second
)

// acquireLock serializes store writes across processes with an exclusive lock
// file. A lock older than lockStale is treated as abandoned.
func acquireLock(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	lock := path + ".lock"
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(raw[:])
	deadline := time.Now().Add(lockWait)
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, werr := f.WriteString(token)
			cerr := f.Close()
			if werr != nil || cerr != nil {
				_ = os.Remove(lock)
				return nil, errors.Join(werr, cerr)
			}
			return func() {
				if data, err := os.ReadFile(lock); err == nil && strings.TrimSpace(string(data)) == token {
					_ = os.Remove(lock)
				}
			}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if info, serr := os.Stat(lock); serr == nil && time.Since(info.ModTime()) > lockStale {
			_ = os.Remove(lock)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("workspace trust store is locked by another process (%s)", lock)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
