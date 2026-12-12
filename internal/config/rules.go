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

type Rule struct {
	Globs  []string
	Body   string
	Source string
}

type FileRules struct {
	rules []Rule
}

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

func (f *FileRules) Empty() bool { return f == nil || len(f.rules) == 0 }

func (f *FileRules) All() []Rule {
	if f == nil {
		return nil
	}
	return append([]Rule(nil), f.rules...)
}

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
