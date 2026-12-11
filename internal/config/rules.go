package config

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Rule is a file-scoped project rule: Body applies to paths matching any Glob.
type Rule struct {
	Globs  []string
	Body   string
	Source string
}

// FileRules is the set of file-scoped rules loaded from a workspace.
type FileRules struct {
	rules []Rule
}

// LoadFileRules reads <root>/.createcode/rules/*.md in file-name order. A rule
// file may start with a "globs:" line listing comma/whitespace separated globs;
// without it the rule applies to every path ("**"). Files with an empty body are
// ignored, and a missing directory yields an empty set.
func LoadFileRules(root string) (*FileRules, error) {
	dir := filepath.Join(root, ".createcode", "rules")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &FileRules{}, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	fr := &FileRules{}
	for _, name := range names {
		p := filepath.Join(dir, name)
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if r, ok := parseRule(p, data); ok {
			fr.rules = append(fr.rules, r)
		}
	}
	return fr, nil
}

// parseRule parses one rule file. It reports ok=false when the body is empty.
func parseRule(source string, data []byte) (Rule, bool) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")

	globs := []string{"**"}
	bodyStart := 0
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if key, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(key), "globs") {
			if g := splitGlobs(value); len(g) > 0 {
				globs = g
			}
			bodyStart = i + 1
		}
		break
	}
	body := strings.TrimSpace(strings.Join(lines[bodyStart:], "\n"))
	if body == "" {
		return Rule{}, false
	}
	return Rule{Globs: globs, Body: body, Source: source}, true
}

func splitGlobs(value string) []string {
	var out []string
	for _, g := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	}) {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}
	return out
}

// RulesFor returns the bodies of the rules matching a workspace-relative path,
// in load order. Identical bodies are returned once.
func (f *FileRules) RulesFor(relPath string) []string {
	if f == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, r := range f.rules {
		matched := false
		for _, g := range r.Globs {
			if matchRuleGlob(g, relPath) {
				matched = true
				break
			}
		}
		if matched && !seen[r.Body] {
			seen[r.Body] = true
			out = append(out, r.Body)
		}
	}
	return out
}

// Empty reports whether no rules are loaded.
func (f *FileRules) Empty() bool { return f == nil || len(f.rules) == 0 }

// All returns the loaded rules in file-name order (a copy).
func (f *FileRules) All() []Rule {
	if f == nil {
		return nil
	}
	return append([]Rule(nil), f.rules...)
}

// matchRuleGlob matches a slash-separated glob against a workspace-relative
// path. "**" matches everything, a trailing "/**" matches a subtree, a leading
// "**/" matches at any depth, and otherwise path.Match is tried against the
// whole path and the base name (so "*.go" matches any .go file).
func matchRuleGlob(pattern, p string) bool {
	pattern = filepath.ToSlash(strings.TrimSpace(pattern))
	p = filepath.ToSlash(strings.TrimSpace(p))
	if pattern == "" || p == "" {
		return false
	}
	if pattern == "**" {
		return true
	}
	if strings.HasPrefix(pattern, "**/") {
		rest := pattern[len("**/"):]
		for {
			if matchRuleGlob(rest, p) {
				return true
			}
			i := strings.IndexByte(p, '/')
			if i < 0 {
				return false
			}
			p = p[i+1:]
		}
	}
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "/**")
		return p == prefix || strings.HasPrefix(p, prefix+"/")
	}
	if ok, err := path.Match(pattern, p); err == nil && ok {
		return true
	}
	if ok, err := path.Match(pattern, path.Base(p)); err == nil && ok {
		return true
	}
	return false
}
