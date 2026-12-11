package tool

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/policy"
)

// CheckCommand rejects shell commands that spell out an absolute path outside
// the workspace and the external-directory allowlist. This is a best-effort
// scan: it catches the direct form a mistaken tool call uses, while a command
// that computes a path at runtime still runs under the normal approver.
func (w *Workspace) CheckCommand(command string) error {
	for _, candidate := range shellPathCandidates(command) {
		if isSafeDevicePath(candidate) {
			continue
		}
		expanded, err := policy.ExpandPath(candidate, w.Root)
		if err != nil || expanded == "" {
			continue
		}
		if !w.AllowedPath(expanded) {
			return scopeError("bash", fmt.Sprintf("command references an external path %q; add it with --add-dir or permissions.external_directory if it is intended", candidate))
		}
	}
	return nil
}

// CheckGlob rejects an absolute glob pattern whose starting directory is outside
// the workspace and the external-directory allowlist.
func (w *Workspace) CheckGlob(pattern string) error {
	if !looksAbsolute(pattern) {
		return nil
	}
	base := globBase(pattern)
	if base == "" || w.AllowedReadPath(base) {
		return nil
	}
	return scopeError("glob", fmt.Sprintf("glob pattern %q targets an external path; add it with --add-dir or permissions.external_directory if it is intended", pattern))
}

func globBase(pattern string) string {
	p := filepath.Clean(pattern)
	idx := strings.IndexAny(p, "*?[")
	if idx < 0 {
		return p
	}
	prefix := p[:idx]
	// A glob base is the directory immediately before the first wildcard. Use
	// the last separator only once: on POSIX, '/' is also filepath.Separator,
	// so separate native and slash passes would incorrectly climb two levels.
	if i := strings.LastIndexAny(prefix, `/\\`); i >= 0 {
		prefix = prefix[:i]
	}
	if prefix == "" {
		return string(filepath.Separator)
	}
	return prefix
}

// shellPathCandidates extracts absolute path-looking arguments from a command.
// Quoted strings stay together and shell control operators split segments.
func shellPathCandidates(command string) []string {
	var out []string
	for _, tok := range shellTokens(command) {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		tok = strings.Trim(tok, `"'`)
		if i := strings.IndexByte(tok, '='); i >= 0 && i+1 < len(tok) {
			// Keep the value of an option/assignment (e.g. --out=C:\tmp\x).
			left := tok[:i]
			if strings.HasPrefix(left, "-") || !strings.ContainsAny(left, `/\`) {
				tok = strings.Trim(tok[i+1:], `"'`)
			}
		}
		tok = strings.TrimPrefix(tok, "<")
		tok = strings.TrimPrefix(tok, ">")
		tok = strings.TrimSpace(tok)
		if tok == "" || strings.HasPrefix(tok, "-") {
			continue
		}
		if !looksAbsolute(tok) && !strings.HasPrefix(tok, "~") && !strings.HasPrefix(tok, "$HOME") && !strings.HasPrefix(tok, "${HOME}") {
			continue
		}
		out = append(out, tok)
	}
	return out
}

func shellTokens(command string) []string {
	var tokens []string
	var b strings.Builder
	var quote rune
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, b.String())
			b.Reset()
		}
	}
	for _, r := range command {
		if quote != 0 {
			if r == quote {
				quote = 0
				continue
			}
			b.WriteRune(r)
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case ' ', '\t', '\n', '\r', ';', '|', '&', '(', ')', '<', '>', '`', '$':
			flush()
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return tokens
}

func looksAbsolute(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) {
		return true
	}
	return len(p) >= 3 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// isSafeDevicePath keeps the conventional null/console streams usable.
func isSafeDevicePath(p string) bool {
	p = strings.ToLower(strings.TrimSpace(p))
	switch p {
	case "/dev/null", "/dev/stdin", "/dev/stdout", "/dev/stderr", "/dev/zero", "/dev/random", "/dev/urandom":
		return true
	}
	return false
}
