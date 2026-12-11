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

// ShellSandbox makes BashTool run boundary-tier commands inside the OS sandbox.
type ShellSandbox struct {
	Risk       *risk.Context // shared with the approver; never nil when set
	ScratchDir string        // writable temp/cache dir outside the workspace
}

// Workspace confines all file operations to a root directory. Paths passed to
// tools are relative to the root unless they fall inside an explicitly added
// extra root. It also tracks the content hash of files that were read so a write
// can detect an external change.
type Workspace struct {
	Root string
	// ExtraRoots are canonical absolute directories outside Root that absolute
	// paths are allowed to target.
	ExtraRoots []string
	// Profile is the active configuration profile used to resolve
	// profile-scoped settings (e.g. `profile.<name>.env.*`) for commands run
	// through the tool set. It is "" when no profile is active.
	Profile string
	// ShellSandbox, when set, makes BashTool run boundary-tier commands inside
	// the OS sandbox. It is wired by sandboxmode.Setup before the tool registry
	// is built.
	ShellSandbox *ShellSandbox

	mu            sync.Mutex
	seen          map[string]string // abs path -> sha256 of the last observed content
	deny          []string          // path-deny globs (deny_path / CREATECODE_DENY_PATHS)
	external      *policy.External  // explicit allowlist for absolute paths outside Root
	beforeWrite   func(rel string, existed bool, old []byte)
	beforeWriteOp func(rel string, existed bool, old []byte, operation string)
	afterWriteOp  func(rel string, existed bool, data []byte, operation string)
}

// SetBeforeWrite registers a hook called before a file is overwritten, given the
// workspace-relative path, whether it existed, and its previous content.
func (w *Workspace) SetBeforeWrite(fn func(rel string, existed bool, old []byte)) {
	w.beforeWrite = fn
	w.beforeWriteOp = nil
}

// SetBeforeWriteOp is SetBeforeWrite plus the tool operation (write/edit).
func (w *Workspace) SetBeforeWriteOp(fn func(rel string, existed bool, old []byte, operation string)) {
	w.beforeWriteOp = fn
	w.beforeWrite = nil
}

// SetAfterWriteOp registers a hook called after a write/edit/delete succeeds,
// given the workspace-relative path, whether the file exists afterwards, its new
// content (nil when the file was deleted or unreadable) and the operation.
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

// recordAfterOp calls the after-write hook for a path that was just written or
// deleted. It reads the new content itself so callers do not have to. A path
// outside the workspace root is ignored, matching the before hook.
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

// NewWorkspaceFor is NewWorkspace with the config profile used to resolve
// profile-scoped external-directory settings.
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
	// Toolchain caches are readable so agents can inspect dependency sources,
	// but they stay out of the write allowlist.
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

// splitAddDirs splits CREATECODE_ADD_DIR on `;` and `,`, the same separators on
// every platform.
func splitAddDirs(v string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ';' || r == ',' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// AddExternal adds directory or glob entries to the external allowlist.
func (w *Workspace) AddExternal(entries ...string) error {
	if w.external == nil {
		w.external = policy.NewExternal(w.Root)
	}
	return w.external.AddAll(entries)
}

// ExternalDirectories returns the canonical external allowlist plus the extra
// roots added with --add-dir, for display and auditing.
func (w *Workspace) ExternalDirectories() []string {
	out := make([]string, 0, len(w.ExtraRoots))
	out = append(out, w.ExtraRoots...)
	if w.external != nil {
		out = append(out, w.external.Entries()...)
	}
	return out
}

// AllowedPath reports whether abs is inside the workspace, an extra root, or an
// explicitly allowed external directory after symlink resolution.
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

// AllowedReadPath reports whether abs may be read: the workspace, an explicit
// external root, or a read-only toolchain cache.
func (w *Workspace) AllowedReadPath(abs string) bool {
	if w.AllowedPath(abs) {
		return true
	}
	return w.external != nil && w.external.ReadOnlyAllowed(abs)
}

// ResolveRead resolves a read target, permitting read-only toolchain caches.
// Writes must keep using Resolve, which does not honour those caches.
func (w *Workspace) ResolveRead(p string) (string, error) {
	if filepath.IsAbs(strings.TrimSpace(p)) && w.external != nil && w.external.ReadOnlyAllowed(p) {
		return filepath.Clean(p), nil
	}
	return w.Resolve(p)
}

// scopeError renders an external-scope refusal with the reason and next step.
func scopeError(tool, detail string) error {
	return fmt.Errorf("%s", denial.Detail(tool, denial.Scope, detail))
}

// AddRoot allows absolute paths under dir in addition to the workspace root.
// dir must be an existing directory. It is canonicalized so Resolve compares
// against the real path rather than the spelling the caller used.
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

// samePath compares canonical paths the way the filesystem does.
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// SetDenyPaths overrides the path-deny globs (used in tests).
func (w *Workspace) SetDenyPaths(patterns []string) { w.deny = patterns }

// denied reports whether a workspace-relative path matches a deny glob.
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

// checkDenied returns an error when an absolute path (inside the workspace) is
// covered by a deny glob.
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

// Resolve turns a path into an absolute path, rejecting paths that escape the
// workspace. Relative paths must stay inside Root. Absolute paths are allowed
// only after an extra root has been added and when they resolve inside Root or
// one of the extra roots.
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
	// Reject escapes via a symlink anywhere on the path, including a symlinked
	// parent of a not-yet-existing file (EvalSymlinks alone misses that case).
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

// resolveAbs validates an absolute path against the canonical root set and the
// external-directory allowlist. The default stays closed: with no extra root
// and no external entry, every absolute path is refused.
func (w *Workspace) resolveAbs(p string) (string, error) {
	if len(w.ExtraRoots) == 0 && (w.external == nil || w.external.Empty()) {
		return "", scopeError("", "absolute paths are not allowed: "+p)
	}
	abs := filepath.Clean(p)
	roots := w.realRoots()
	// Check the deepest existing ancestor so a write target that does not exist
	// yet is still screened against the symlinks that do exist on the path.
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

// realRoots returns the canonical confinement roots: Root followed by the extra
// roots, all evaluated for symlinks.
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

// pathWithinRoot reports whether real is realRoot or inside it.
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

// withinRealRoot reports whether abs resolves (following symlinks) to a path
// strictly inside realRoot. A dangling symlink or an escape returns false. It is
// used by walk-based tools so a symlinked file inside the workspace cannot be
// read or written through to a path outside it.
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

// checkWrite reports a conflict when a file that was previously read has since
// changed on disk (someone else edited it), so we never clobber external edits.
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
