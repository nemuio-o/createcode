package tasktpl

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
var placeRe = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// UserDir returns the user template directory: CREATECODE_TEMPLATES when set,
// otherwise ~/.createcode/templates ("" when the home directory is unknown).
func UserDir() string {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_TEMPLATES")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".createcode", "templates")
}

// ProjectDir returns <root>/.createcode/templates ("" when root is empty).
func ProjectDir(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Join(root, ".createcode", "templates")
}

func normalizeName(name string) string {
	return strings.TrimSuffix(strings.TrimSpace(name), ".md")
}

func listDir(dir string) ([]string, error) {
	if dir == "" {
		return nil, nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		base := strings.TrimSuffix(e.Name(), ".md")
		if nameRe.MatchString(base) {
			out = append(out, base)
		}
	}
	return out, nil
}

// List returns template names (without .md) from the user and project dirs,
// project overriding user, sorted. A missing directory is not an error.
func List(root string) ([]string, error) {
	seen := map[string]bool{}
	for _, dir := range []string{UserDir(), ProjectDir(root)} {
		names, err := listDir(dir)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			seen[n] = true
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

// Load returns the body of the named template, project dir first, then user dir.
func Load(root, name string) (string, error) {
	name = normalizeName(name)
	if !nameRe.MatchString(name) {
		return "", fmt.Errorf("invalid template name %q", name)
	}
	for _, dir := range []string{ProjectDir(root), UserDir()} {
		if dir == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name+".md"))
		if err == nil {
			return string(b), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("template %q not found", name)
}

// Render replaces {{key}} placeholders (surrounding spaces tolerated) with vars;
// unknown placeholders are left unchanged.
func Render(body string, vars map[string]string) string {
	if len(vars) == 0 {
		return body
	}
	return placeRe.ReplaceAllStringFunc(body, func(m string) string {
		key := strings.TrimSpace(m[2 : len(m)-2])
		if v, ok := vars[key]; ok {
			return v
		}
		return m
	})
}
