package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DepsTool inventories declared dependencies from common manifests (go.mod,
// package.json, requirements.txt). Read-only; useful for update planning.
type DepsTool struct{ WS *Workspace }

func (DepsTool) Name() string { return "deps" }
func (DepsTool) Description() string {
	return "List declared dependencies from go.mod, package.json, and requirements.txt as `manifest: name version`."
}
func (DepsTool) RequiresApproval() bool { return false }
func (DepsTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)
}

func (t DepsTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path string `json:"path"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	root := t.WS.Root
	if strings.TrimSpace(a.Path) != "" {
		var err error
		root, err = t.WS.Resolve(a.Path)
		if err != nil {
			return Result{}, err
		}
	}
	var lines []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(t.WS.Root, p)
		rel = filepath.ToSlash(rel)
		if t.WS.denied(rel) {
			return nil
		}
		switch d.Name() {
		case "go.mod":
			lines = append(lines, parseGoMod(rel, p)...)
		case "package.json":
			lines = append(lines, parsePackageJSON(rel, p)...)
		case "requirements.txt":
			lines = append(lines, parseRequirements(rel, p)...)
		}
		return nil
	})
	if len(lines) == 0 {
		return Result{Title: "deps", Output: "no dependency manifests found"}, nil
	}
	sort.Strings(lines)
	return Result{Title: "deps", Output: strings.Join(lines, "\n")}, nil
}

func parseGoMod(rel, path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	inBlock := false
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch {
		case inBlock:
			if line == ")" {
				inBlock = false
				continue
			}
			if f := strings.Fields(line); len(f) >= 2 {
				out = append(out, fmt.Sprintf("%s: %s %s", rel, f[0], f[1]))
			}
		case line == "require (":
			inBlock = true
		case strings.HasPrefix(line, "require "):
			if f := strings.Fields(line); len(f) >= 3 {
				out = append(out, fmt.Sprintf("%s: %s %s", rel, f[1], f[2]))
			}
		}
	}
	return out
}

func parsePackageJSON(rel, path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return nil
	}
	var out []string
	for _, m := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
		for name, ver := range m {
			out = append(out, fmt.Sprintf("%s: %s %s", rel, name, ver))
		}
	}
	return out
}

func parseRequirements(rel, path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "-") {
			continue
		}
		name, spec := line, ""
		if i := strings.IndexAny(line, "=<>!~"); i >= 0 {
			name = strings.TrimSpace(line[:i])
			spec = strings.TrimSpace(line[i:])
		}
		if name != "" {
			out = append(out, fmt.Sprintf("%s: %s %s", rel, name, spec))
		}
	}
	return out
}
