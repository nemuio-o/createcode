package tool

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/denial"
	"github.com/nemuio-o/createcode/internal/policy"
	"github.com/nemuio-o/createcode/internal/risk"
)

type ShellSandbox struct {
	Risk       *risk.Context
	ScratchDir string
}

type Workspace struct {
	Root string

	ExtraRoots []string

	Profile string

	ShellSandbox *ShellSandbox

	mu            sync.Mutex
	seen          map[string]string
	deny          []string
	external      *policy.External
	beforeWrite   func(rel string, existed bool, old []byte)
	beforeWriteOp func(rel string, existed bool, old []byte, operation string)
	afterWriteOp  func(rel string, existed bool, data []byte, operation string)
}

func (w *Workspace) SetBeforeWrite(fn func(rel string, existed bool, old []byte)) {
	w.beforeWrite = fn
	w.beforeWriteOp = nil
}

func (w *Workspace) SetBeforeWriteOp(fn func(rel string, existed bool, old []byte, operation string)) {
	w.beforeWriteOp = fn
	w.beforeWrite = nil
}

func (w *Workspace) SetAfterWriteOp(fn func(rel string, exists bool, data []byte, operation string)) {
	w.afterWriteOp = fn
}

func (w *Workspace) recordBefore(abs string) {
	w.recordBeforeOp(abs, "write")
}

func (w *Workspace) recordBeforeOp(abs, operation string) {
	if w.beforeWriteOp == nil && w.beforeWrite == nil {
		return
	}
	rel, err := filepath.Rel(w.Root, abs)
	if err != nil {
		return
	}
	rel = filepath.ToSlash(rel)
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return
	}
	old, readErr := os.ReadFile(abs)
	existed := readErr == nil
	if readErr != nil {
		old = nil
	}
	if w.beforeWriteOp != nil {
		w.beforeWriteOp(rel, existed, old, operation)
		return
	}
	w.beforeWrite(rel, existed, old)
}

func (w *Workspace) recordAfterOp(abs, operation string) {
	if w.afterWriteOp == nil {
		return
	}
	rel, err := filepath.Rel(w.Root, abs)
	if err != nil {
		return
	}
	rel = filepath.ToSlash(rel)
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return
	}
	data, readErr := os.ReadFile(abs)
	exists := readErr == nil
	if readErr != nil {
		data = nil
	}
	w.afterWriteOp(rel, exists, data, operation)
}

func NewWorkspace(root string) (*Workspace, error) {
	return NewWorkspaceFor(root, "")
}

func NewWorkspaceFor(root, profile string) (*Workspace, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	w := &Workspace{
		Root:     abs,
		seen:     map[string]string{},
		deny:     approval.LoadDenyPaths(abs),
		external: policy.NewExternal(abs),
	}
	if err := w.AddExternal(config.ExternalDirectories(abs, profile)...); err != nil {
		return nil, fmt.Errorf("permissions.external_directory: %w", err)
	}

	if err := w.external.AddReadOnly(policy.DefaultReadOnlyRoots()...); err != nil {
		return nil, fmt.Errorf("read-only roots: %w", err)
	}
	if dirs := os.Getenv("CREATECODE_ALLOW_DIRS"); dirs != "" {
		for _, dir := range filepath.SplitList(dirs) {
			if err := w.AddRoot(dir); err != nil {
				return nil, fmt.Errorf("CREATECODE_ALLOW_DIRS: %w", err)
			}
		}
	}
	if dirs := os.Getenv("CREATECODE_ADD_DIR"); dirs != "" {
		for _, dir := range splitAddDirs(dirs) {
			if err := w.AddExternal(dir); err != nil {
				return nil, fmt.Errorf("CREATECODE_ADD_DIR: %w", err)
			}
		}
	}
	return w, nil
}

func splitAddDirs(v string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ';' || r == ',' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (w *Workspace) AddExternal(entries ...string) error {
	if w.external == nil {
		w.external = policy.NewExternal(w.Root)
	}
	return w.external.AddAll(entries)
}

func (w *Workspace) ExternalDirectories() []string {
	out := make([]string, 0, len(w.ExtraRoots))
	out = append(out, w.ExtraRoots...)
	if w.external != nil {
		out = append(out, w.external.Entries()...)
	}
	return out
}

func (w *Workspace) AllowedPath(abs string) bool {
	real, ok := realExistingAncestor(abs)
	if !ok {
		real = filepath.Clean(abs)
	}
	if pathWithinAnyRoot(w.realRoots(), real) {
		return true
	}
	return w.external != nil && w.external.Allowed(abs)
}

func (w *Workspace) AllowedReadPath(abs string) bool {
	if w.AllowedPath(abs) {
		return true
	}
	return w.external != nil && w.external.ReadOnlyAllowed(abs)
}

func (w *Workspace) ResolveRead(p string) (string, error) {
	if filepath.IsAbs(strings.TrimSpace(p)) && w.external != nil && w.external.ReadOnlyAllowed(p) {
		return filepath.Clean(p), nil
	}
	return w.Resolve(p)
}

func scopeError(tool, detail string) error {
	return fmt.Errorf("%s", denial.Detail(tool, denial.Scope, detail))
}

func (w *Workspace) AddRoot(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return fmt.Errorf("cannot add root %q: empty path", dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("cannot add root %s: %v", dir, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("cannot add root %s: %v", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("cannot add root %s: not a directory", dir)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return fmt.Errorf("cannot add root %s: %v", dir, err)
	}
	real = filepath.Clean(real)
	for _, existing := range w.ExtraRoots {
		if samePath(existing, real) {
			return fmt.Errorf("cannot add root %s: already added", dir)
		}
	}
	w.ExtraRoots = append(w.ExtraRoots, real)
	return nil
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (w *Workspace) SetDenyPaths(patterns []string) { w.deny = patterns }

func (w *Workspace) denied(rel string) bool {
	if len(w.deny) == 0 || rel == "" {
		return false
	}
	rel = filepath.ToSlash(rel)
	for _, pat := range w.deny {
		if approval.MatchPath(pat, rel) {
			return true
		}
	}
	return false
}

func (w *Workspace) checkDenied(abs string) error {
	rel, err := filepath.Rel(w.Root, abs)
	if err != nil {
		return nil
	}
	slash := filepath.ToSlash(rel)
	if w.denied(slash) {
		return fmt.Errorf("%s", denial.Detail("", denial.Policy, "path is denied by policy: "+slash))
	}
	return nil
}

func (w *Workspace) Resolve(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", fmt.Errorf("empty path")
	}
	if filepath.IsAbs(p) {
		return w.resolveAbs(p)
	}
	abs := filepath.Clean(filepath.Join(w.Root, p))
	rel, err := filepath.Rel(w.Root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", scopeError("", "path escapes the workspace: "+p)
	}

	realRoot := w.Root
	if r, err := filepath.EvalSymlinks(w.Root); err == nil {
		realRoot = r
	}
	existing := abs
	for {
		real, err := filepath.EvalSymlinks(existing)
		if err == nil {
			if !pathWithinRoot(realRoot, real) {
				return "", scopeError("", "path escapes the workspace via a symlink: "+p)
			}
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	return abs, nil
}

func (w *Workspace) resolveAbs(p string) (string, error) {
	if len(w.ExtraRoots) == 0 && (w.external == nil || w.external.Empty()) {
		return "", scopeError("", "absolute paths are not allowed: "+p)
	}
	abs := filepath.Clean(p)
	roots := w.realRoots()

	real, ok := realExistingAncestor(abs)
	insideReal := ok && pathWithinAnyRoot(roots, real)
	insideLexical := pathWithinAnyRoot(roots, abs)
	if w.external != nil && w.external.Allowed(abs) {
		return abs, nil
	}
	if ok && insideReal {
		return abs, nil
	}
	if ok && insideLexical {
		return "", scopeError("", "path escapes the workspace via a symlink: "+p)
	}
	return "", scopeError("", "absolute paths are not allowed: "+p)
}

func (w *Workspace) realRoots() []string {
	realRoot := w.Root
	if r, err := filepath.EvalSymlinks(w.Root); err == nil {
		realRoot = r
	}
	roots := make([]string, 0, 1+len(w.ExtraRoots))
	roots = append(roots, filepath.Clean(realRoot))
	for _, root := range w.ExtraRoots {
		roots = append(roots, filepath.Clean(root))
	}
	return roots
}

func realExistingAncestor(abs string) (string, bool) {
	existing := abs
	for {
		if real, err := filepath.EvalSymlinks(existing); err == nil {
			return real, true
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", false
		}
		existing = parent
	}
}

func pathWithinAnyRoot(roots []string, p string) bool {
	for _, root := range roots {
		if pathWithinRoot(root, p) {
			return true
		}
	}
	return false
}

func pathWithinRoot(realRoot, real string) bool {
	rel, err := filepath.Rel(realRoot, real)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func withinRealRoot(realRoot, abs string) bool {
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(realRoot, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func (w *Workspace) noteRead(abs string, data []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seen[abs] = hash(data)
}

func (w *Workspace) noteWrite(abs string, data []byte) {
	w.noteRead(abs, data)
}

func (w *Workspace) checkWrite(abs string) error {
	w.mu.Lock()
	expected, tracked := w.seen[abs]
	w.mu.Unlock()
	if !tracked {
		return nil
	}
	cur, err := os.ReadFile(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if hash(cur) != expected {
		return fmt.Errorf("conflict: %s changed since it was read; re-read it before writing", filepath.Base(abs))
	}
	return nil
}
