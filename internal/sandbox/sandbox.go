package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

var ErrTimeout = errors.New("sandbox: timed out")

var ErrUnsupported = errors.New("sandbox: unsupported platform")

type Profile struct {
	Name           string   `json:"name"`
	AllowWriteDirs []string `json:"allow_write_dirs,omitempty"`

	RequireAppContainer bool     `json:"require_app_container,omitempty"`
	AllowReadDirs       []string `json:"allow_read_dirs,omitempty"`

	InspectDirs []string `json:"inspect_dirs,omitempty"`

	DenyReadDirs []string `json:"deny_read_dirs,omitempty"`
	EnvAllowlist []string `json:"env_allowlist,omitempty"`

	ExtraEnv map[string]string `json:"-"`

	ExtraPathDirs []string `json:"-"`

	PinPaths      []string `json:"-"`
	MaxMemoryMB   int      `json:"max_memory_mb,omitempty"`
	MaxCPUPercent int      `json:"max_cpu_percent,omitempty"`
	KillOnClose   bool     `json:"kill_on_close,omitempty"`
	TimeoutSec    int      `json:"timeout_sec,omitempty"`
}

type WriteViolation struct {
	Path   string `json:"path"`
	Change string `json:"change"`
}

type Result struct {
	ExitCode             int              `json:"exit_code"`
	Stdout               string           `json:"stdout"`
	Stderr               string           `json:"stderr"`
	StdoutTruncated      bool             `json:"stdout_truncated,omitempty"`
	StderrTruncated      bool             `json:"stderr_truncated,omitempty"`
	CaptureIncomplete    bool             `json:"capture_incomplete,omitempty"`
	TimedOut             bool             `json:"timed_out"`
	Duration             time.Duration    `json:"duration_ns"`
	WriteViolations      []WriteViolation `json:"write_violations,omitempty"`
	InspectionEnabled    bool             `json:"inspection_enabled"`
	InspectionIncomplete bool             `json:"inspection_incomplete,omitempty"`
	DenyReadEnforced     bool             `json:"deny_read_enforced"`
	AppContainerEnforced bool             `json:"app_container_enforced"`
	Warnings             []string         `json:"warnings,omitempty"`
}

func (p Profile) Validate() error {
	if !p.RequireAppContainer && len(p.AllowReadDirs) > 0 {
		return fmt.Errorf("sandbox: allow_read_dirs requires require_app_container")
	}
	if p.MaxMemoryMB < 0 {
		return fmt.Errorf("sandbox: profile %q: max_memory_mb must be >= 0", p.Name)
	}
	if p.MaxCPUPercent < 0 || p.MaxCPUPercent > 100 {
		return fmt.Errorf("sandbox: profile %q: max_cpu_percent must be between 0 and 100", p.Name)
	}
	if p.TimeoutSec < 0 {
		return fmt.Errorf("sandbox: profile %q: timeout_sec must be >= 0", p.Name)
	}
	return nil
}

func Run(ctx context.Context, profile Profile, argv []string) (Result, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Result{}, fmt.Errorf("sandbox: working directory: %w", err)
	}
	return RunAt(ctx, profile, cwd, argv)
}

func RunAt(ctx context.Context, profile Profile, cwd string, argv []string) (Result, error) {
	return runAt(ctx, profile, cwd, argv, "")
}

func RunWindowsShellAt(ctx context.Context, profile Profile, cwd, shell, command string) (Result, error) {
	if runtime.GOOS != "windows" {
		return Result{}, fmt.Errorf("%w: Windows command shell is only supported on Windows", ErrUnsupported)
	}
	if !profile.RequireAppContainer {
		return Result{}, errors.New("sandbox: Windows shell command requires AppContainer")
	}
	if strings.TrimSpace(command) == "" {
		return Result{}, errors.New("sandbox: empty shell command")
	}
	return runAt(ctx, profile, cwd, []string{shell, "/D", "/C", command}, command)
}

func runAt(ctx context.Context, profile Profile, cwd string, argv []string, windowsShellCommand string) (Result, error) {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return Result{}, errors.New("sandbox: empty command")
	}
	profile.Name = strings.TrimSpace(profile.Name)
	if profile.Name == "" {
		profile.Name = DefaultProfileName
	}
	if err := profile.Validate(); err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(cwd) == "" {
		return Result{}, errors.New("sandbox: empty working directory")
	}
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return Result{}, fmt.Errorf("sandbox: resolve working directory: %w", err)
	}
	info, err := os.Stat(cwd)
	if err != nil {
		return Result{}, fmt.Errorf("sandbox: working directory: %w", err)
	}
	if !info.IsDir() {
		return Result{}, fmt.Errorf("sandbox: working directory is not a directory: %s", cwd)
	}

	inspectRoots := resolveInspectDirs(cwd, profile.InspectDirs)
	runCtx, cancel, ownTimeout := profileDeadline(ctx, profile)
	defer cancel()

	var before *treeSnapshot
	if len(inspectRoots) > 0 {
		before = captureTrees(runCtx, inspectRoots)
	} else {
		before = newTreeSnapshot()
	}
	if err := runCtx.Err(); err != nil {
		res := Result{
			InspectionEnabled:    len(inspectRoots) > 0,
			InspectionIncomplete: before.incomplete,
		}
		applyProfileWarnings(&res, profile)
		if ownTimeout && ctx.Err() == nil {
			res.TimedOut = true
			return res, ErrTimeout
		}
		return res, err
	}

	res, runErr := runPlatform(runCtx, profile, argv, cwd, windowsShellCommand)

	res.InspectionEnabled = len(inspectRoots) > 0
	if res.InspectionEnabled {
		after := captureTrees(runCtx, inspectRoots)
		res.WriteViolations, res.InspectionIncomplete = diffTrees(before, after, cwd, profile.AllowWriteDirs)
		if before.incomplete || after.incomplete {
			res.InspectionIncomplete = true
		}
	}
	applyProfileWarnings(&res, profile)

	if ownTimeout && errors.Is(runErr, context.DeadlineExceeded) && ctx.Err() == nil {
		res.TimedOut = true
		runErr = ErrTimeout
	}
	if runErr != nil {
		return res, runErr
	}
	return res, nil
}

func applyProfileWarnings(res *Result, profile Profile) {
	if len(profile.DenyReadDirs) > 0 && !res.DenyReadEnforced {
		res.Warnings = append(res.Warnings, "deny_read_dirs is not enforced on this platform")
	}
	if !profile.RequireAppContainer && len(profile.InspectDirs) == 0 && len(profile.AllowWriteDirs) > 0 {
		res.Warnings = append(res.Warnings, "allow_write_dirs only excludes paths from write inspection; set inspect_dirs to enable it")
	}
	if runtime.GOOS == "linux" && profile.MaxCPUPercent > 0 && profile.TimeoutSec <= 0 {
		res.Warnings = append(res.Warnings, "max_cpu_percent requires timeout_sec on Linux; no CPU limit was applied")
	}
}

func profileDeadline(ctx context.Context, p Profile) (context.Context, context.CancelFunc, bool) {
	if p.TimeoutSec <= 0 {
		return ctx, func() {}, false
	}
	d := time.Duration(p.TimeoutSec) * time.Second
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= d {
		return ctx, func() {}, false
	}
	runCtx, cancel := context.WithTimeout(ctx, d)
	return runCtx, cancel, true
}

var minimalEnvNames = []string{
	"PATH", "PATHEXT", "SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC",
	"TEMP", "TMP", "TMPDIR", "HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH",
	"APPDATA", "LOCALAPPDATA", "USER", "LOGNAME", "SHELL", "TERM", "LANG",
	"LC_ALL", "LC_CTYPE", "TZ", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "OS",
}

func ShellSupported() bool {
	return runtime.GOOS == "windows"
}

func applyExtraEnv(env []string, extra map[string]string) []string {
	if len(extra) == 0 {
		return env
	}
	index := make(map[string]int, len(env))
	for i, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok {
			index[envKey(k)] = i
		}
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		entry := k + "=" + extra[k]
		if i, ok := index[envKey(k)]; ok {
			env[i] = entry
			continue
		}
		index[envKey(k)] = len(env)
		env = append(env, entry)
	}
	return env
}

func BuildEnv(allowlist []string) []string {
	wanted := make(map[string]bool, len(minimalEnvNames)+len(allowlist))
	for _, name := range minimalEnvNames {
		wanted[envKey(name)] = true
	}
	for _, name := range allowlist {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		wanted[envKey(name)] = true
	}

	out := make([]string, 0, len(wanted))
	seen := make(map[string]bool, len(wanted))
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		key := envKey(k)
		if !wanted[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, kv)
	}
	sort.Slice(out, func(i, j int) bool {
		a, _, _ := strings.Cut(out[i], "=")
		b, _, _ := strings.Cut(out[j], "=")
		return strings.ToUpper(a) < strings.ToUpper(b)
	})
	return out
}

func envKey(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

const (
	maxInspectEntries = 20000
	maxInspectDepth   = 24
)

type fileState struct {
	path    string
	size    int64
	mode    os.FileMode
	modTime time.Time
}

type treeSnapshot struct {
	files      map[string]fileState
	incomplete bool
}

func newTreeSnapshot() *treeSnapshot {
	return &treeSnapshot{files: make(map[string]fileState)}
}

func captureTrees(ctx context.Context, roots []string) *treeSnapshot {
	s := newTreeSnapshot()
	for _, root := range roots {
		if ctx.Err() != nil {
			s.incomplete = true
			break
		}
		captureTree(ctx, s, root)
		if len(s.files) >= maxInspectEntries {
			s.incomplete = true
			break
		}
	}
	return s
}

func captureTree(ctx context.Context, s *treeSnapshot, root string) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		s.incomplete = true
		return
	}
	err = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			s.incomplete = true
			return filepath.SkipAll
		}
		if walkErr != nil {
			s.incomplete = true
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(absRoot, path)
		if relErr != nil {
			s.incomplete = true
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel != "." && strings.Count(rel, "/") > maxInspectDepth {
			s.incomplete = true
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if len(s.files) >= maxInspectEntries {
			s.incomplete = true
			return filepath.SkipAll
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			s.incomplete = true
			return nil
		}
		full := filepath.Clean(path)
		s.files[snapshotKey(full)] = fileState{
			path:    full,
			size:    info.Size(),
			mode:    info.Mode(),
			modTime: info.ModTime(),
		}
		return nil
	})
	if err != nil {
		s.incomplete = true
	}
}

func snapshotKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func diffTrees(before, after *treeSnapshot, cwd string, allow []string) ([]WriteViolation, bool) {
	allowed := resolveAllowDirs(cwd, allow)
	var out []WriteViolation
	for key, state := range after.files {
		if withinAny(state.path, allowed) {
			continue
		}
		old, ok := before.files[key]
		switch {
		case !ok:
			out = append(out, WriteViolation{Path: state.path, Change: "created"})
		case old != state:
			out = append(out, WriteViolation{Path: state.path, Change: "modified"})
		}
	}
	for key, state := range before.files {
		if _, ok := after.files[key]; ok {
			continue
		}
		if withinAny(state.path, allowed) {
			continue
		}
		out = append(out, WriteViolation{Path: state.path, Change: "deleted"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, before.incomplete || after.incomplete
}

func resolveInspectDirs(root string, dirs []string) []string {
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		out = append(out, filepath.Clean(dir))
	}
	return out
}

func resolveAllowDirs(root string, dirs []string) []string {
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		out = append(out, filepath.Clean(dir))
	}
	return out
}

func withinAny(path string, dirs []string) bool {
	for _, dir := range dirs {
		if runtime.GOOS == "windows" {
			if pathWithinFold(path, dir) {
				return true
			}
			continue
		}
		if pathWithin(path, dir) {
			return true
		}
	}
	return false
}

func pathWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func pathWithinFold(path, dir string) bool {
	return pathWithin(strings.ToLower(path), strings.ToLower(dir))
}
