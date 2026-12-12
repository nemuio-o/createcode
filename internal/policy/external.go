package policy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

type External struct {
	root     string
	entries  []string
	matchers []*regexp.Regexp

	readOnly []*regexp.Regexp
	fold     bool
}

func NewExternal(workspaceRoot string) *External {
	return &External{root: filepath.Clean(workspaceRoot), fold: runtime.GOOS == "windows"}
}

func (e *External) Add(entry string) error {
	if e == nil {
		return nil
	}
	expanded, err := ExpandPath(entry, e.root)
	if err != nil {
		return err
	}
	if expanded == "" {
		return nil
	}
	pattern := canonicalPattern(expanded)
	if pattern == "" {
		return nil
	}
	for _, existing := range e.entries {
		if pathEqual(existing, pattern, e.fold) {
			return nil
		}
	}
	re, err := compileGlob(pattern, e.fold)
	if err != nil {
		return fmt.Errorf("external directory %q: %w", entry, err)
	}
	e.entries = append(e.entries, pattern)
	e.matchers = append(e.matchers, re)
	return nil
}

func (e *External) AddAll(entries []string) error {
	for _, entry := range entries {
		if err := e.Add(entry); err != nil {
			return err
		}
	}
	return nil
}

func (e *External) Entries() []string {
	if e == nil {
		return nil
	}
	return append([]string(nil), e.entries...)
}

func (e *External) Empty() bool { return e == nil || len(e.matchers) == 0 }

func (e *External) Allowed(abs string) bool {
	if e == nil || len(e.matchers) == 0 || strings.TrimSpace(abs) == "" {
		return false
	}
	resolved, ok := resolveReal(abs)
	if !ok {
		resolved = abs
	}
	candidate := normalizePath(resolved)
	for _, re := range e.matchers {
		if matchPathOrAncestor(re, candidate) {
			return true
		}
	}
	return false
}

func (e *External) AddReadOnly(entries ...string) error {
	if e == nil {
		return nil
	}
	for _, entry := range entries {
		expanded, err := ExpandPath(entry, e.root)
		if err != nil {
			return err
		}
		if expanded == "" {
			continue
		}
		pattern := canonicalPattern(expanded)
		if pattern == "" {
			continue
		}
		re, err := compileGlob(pattern, e.fold)
		if err != nil {
			return fmt.Errorf("read-only directory %q: %w", entry, err)
		}
		e.readOnly = append(e.readOnly, re)
	}
	return nil
}

func (e *External) ReadOnlyAllowed(abs string) bool {
	if e == nil || len(e.readOnly) == 0 || strings.TrimSpace(abs) == "" {
		return false
	}
	resolved, ok := resolveReal(abs)
	if !ok {
		resolved = abs
	}
	candidate := normalizePath(resolved)
	for _, re := range e.readOnly {
		if matchPathOrAncestor(re, candidate) {
			return true
		}
	}
	return false
}

var defaultReadOnlyOnce struct {
	once sync.Once
	dirs []string
}

func DefaultReadOnlyRoots() []string {
	defaultReadOnlyOnce.once.Do(func() {
		out, err := exec.Command("go", "env", "GOMODCACHE", "GOCACHE", "GOROOT").Output()
		if err != nil {
			return
		}
		for _, dir := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			dir = strings.TrimSpace(dir)
			if dir == "" {
				continue
			}
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				continue
			}
			defaultReadOnlyOnce.dirs = append(defaultReadOnlyOnce.dirs, dir)
		}
	})
	return append([]string(nil), defaultReadOnlyOnce.dirs...)
}

func ExpandPath(entry, base string) (string, error) {
	p := strings.TrimSpace(entry)
	if p == "" {
		return "", nil
	}
	p = expandHome(p)
	if !filepath.IsAbs(p) {
		if strings.TrimSpace(base) == "" {
			return "", fmt.Errorf("relative external directory %q has no base directory", entry)
		}
		p = filepath.Join(base, p)
	}
	return filepath.Clean(p), nil
}

func expandHome(p string) string {
	home := strings.TrimSpace(os.Getenv("HOME"))
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		home = strings.TrimSpace(os.Getenv("USERPROFILE"))
	}
	if home == "" {
		return p
	}
	switch {
	case p == "~":
		return home
	case strings.HasPrefix(p, "~/"), strings.HasPrefix(p, `~\`):
		return filepath.Join(home, p[2:])
	}
	for _, prefix := range []string{"${HOME}", "$HOME"} {
		if p == prefix {
			return home
		}
		if strings.HasPrefix(p, prefix+"/") || strings.HasPrefix(p, prefix+`\`) {
			return filepath.Join(home, p[len(prefix)+1:])
		}
	}
	if profile := strings.TrimSpace(os.Getenv("USERPROFILE")); profile != "" {
		if p == "%USERPROFILE%" {
			return profile
		}
		if strings.HasPrefix(strings.ToUpper(p), "%USERPROFILE%\\") {
			return filepath.Join(profile, p[len("%USERPROFILE%")+1:])
		}
	}
	return p
}

func canonicalPattern(pattern string) string {
	norm := normalizePath(pattern)
	idx := strings.IndexAny(norm, "*?[")
	if idx < 0 {
		if real, ok := resolveReal(pattern); ok {
			return normalizePath(real)
		}
		return norm
	}
	prefix := norm[:idx]
	slash := strings.LastIndex(prefix, "/")
	if slash < 0 {
		return norm
	}
	static := prefix[:slash]
	rest := norm[slash:]
	if static == "" {
		static = "/"
	}
	if real, ok := resolveReal(filepath.FromSlash(static)); ok {
		static = normalizePath(real)
	}
	return strings.TrimRight(static, "/") + rest
}

func compileGlob(pattern string, fold bool) (*regexp.Regexp, error) {
	var b strings.Builder
	if fold {
		b.WriteString("(?i)")
	}
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

func matchPathOrAncestor(re *regexp.Regexp, candidate string) bool {
	p := strings.TrimRight(candidate, "/")
	for {
		if re.MatchString(p) {
			return true
		}
		parent := parentPath(p)
		if parent == p || parent == "" {
			return re.MatchString("/") && strings.HasPrefix(p, "/")
		}
		p = parent
	}
}

func parentPath(p string) string {
	p = strings.TrimRight(p, "/")
	if p == "" {
		return ""
	}
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	if i == 0 {
		return "/"
	}

	if i == 2 && len(p) >= 2 && p[1] == ':' {
		return p[:2] + "/"
	}
	return p[:i]
}

func resolveReal(abs string) (string, bool) {
	var missing []string
	cur := filepath.Clean(abs)
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				real = filepath.Join(real, missing[i])
			}
			return real, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, false
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
	}
}

func normalizePath(p string) string {
	p = strings.TrimSpace(p)
	up := strings.ToUpper(p)
	if strings.HasPrefix(up, `\\?\UNC\`) {
		p = `\\` + p[len(`\\?\UNC\`):]
	} else if strings.HasPrefix(p, `\\?\`) {
		p = p[len(`\\?\`):]
	} else if strings.HasPrefix(p, `\\.\`) {
		p = p[len(`\\.\`):]
	}
	p = filepath.ToSlash(filepath.Clean(p))
	for strings.Contains(p, "//") && !strings.HasPrefix(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	if len(p) > 2 && p[0] == '/' && p[1] != '/' && p[2] == ':' {
		p = p[1:]
	}
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func pathEqual(a, b string, fold bool) bool {
	if fold {
		return strings.EqualFold(normalizePath(a), normalizePath(b))
	}
	return normalizePath(a) == normalizePath(b)
}
