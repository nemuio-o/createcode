// Package skill discovers SKILL.md files (optionally with YAML front matter).
package skill

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/plugin"
)

type Skill struct {
	Name        string
	Description string
	Body        string
	Path        string
	Origin      string `json:"origin"`
	Plugin      string `json:"plugin"`

	nameDeclared bool
	descDeclared bool
}

// Discover reads <root>/<name>/SKILL.md under each root.
func Discover(roots ...string) []Skill {
	var out []Skill
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(root, e.Name(), "SKILL.md")
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			s := parse(e.Name(), p, string(data))
			if Validate(s) != nil {
				continue
			}
			out = append(out, s)
		}
	}
	return out
}

// DiscoverWorkspace collects skills from the workspace, its ancestors up to the
// git root, user roots and trusted plugins. Higher priority roots win on
// duplicate names.
func DiscoverWorkspace(root string) []Skill {
	out := []Skill{}
	seen := map[string]bool{}
	add := func(dir, origin, owner string) {
		for _, s := range Discover(dir) {
			if seen[s.Name] {
				continue
			}
			seen[s.Name] = true
			s.Origin = origin
			s.Plugin = owner
			out = append(out, s)
		}
	}
	for _, level := range workspaceLevels(root) {
		add(filepath.Join(level, ".createcode", "skills"), "native", "")
		add(filepath.Join(level, ".claude", "skills"), "claude", "")
		add(filepath.Join(level, ".agents", "skills"), "claude", "")
		add(filepath.Join(level, ".opencode", "skills"), "opencode", "")
	}
	for _, r := range userSkillRoots() {
		add(r.dir, r.origin, "")
	}
	for _, p := range plugin.DiscoverClaude(root, plugin.UserRoots()...) {
		if !p.Trusted {
			continue
		}
		for _, s := range Discover(p.SkillsDir) {
			name := p.Name + ":" + s.Name
			if seen[name] {
				continue
			}
			seen[name] = true
			s.Name = name
			s.Origin = "plugin"
			s.Plugin = p.Name
			out = append(out, s)
		}
	}
	return out
}

func workspaceLevels(root string) []string {
	levels := []string{root}
	gitRoot := findGitRoot(root)
	if gitRoot == "" || filepath.Clean(gitRoot) == filepath.Clean(root) {
		return levels
	}
	for cur := filepath.Dir(root); ; cur = filepath.Dir(cur) {
		levels = append(levels, cur)
		if filepath.Clean(cur) == filepath.Clean(gitRoot) || filepath.Dir(cur) == cur {
			break
		}
	}
	return levels
}

func findGitRoot(root string) string {
	for cur := filepath.Clean(root); ; cur = filepath.Dir(cur) {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		if parent := filepath.Dir(cur); parent == cur {
			return ""
		}
	}
}

type skillRoot struct {
	dir    string
	origin string
}

func userSkillRoots() []skillRoot {
	if raw, ok := os.LookupEnv("CREATECODE_SKILL_ROOTS"); ok {
		var out []skillRoot
		for _, p := range strings.Split(raw, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, skillRoot{dir: p, origin: originForRoot(p)})
			}
		}
		return out
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []skillRoot{
		{filepath.Join(home, ".createcode", "skills"), "native"},
		{filepath.Join(home, ".claude", "skills"), "claude"},
		{filepath.Join(home, ".config", "opencode", "skills"), "opencode"},
	}
}

func originForRoot(dir string) string {
	p := filepath.ToSlash(dir)
	switch {
	case strings.Contains(p, "/.createcode/skills"):
		return "native"
	case strings.Contains(p, "/.opencode/skills"), strings.Contains(p, "/.config/opencode/skills"):
		return "opencode"
	case strings.Contains(p, "/.claude/skills"), strings.Contains(p, "/.agents/skills"):
		return "claude"
	}
	return "claude"
}

func parse(dirName, path, content string) Skill {
	name, description, body := dirName, "", content
	nameDeclared, descDeclared := false, false
	if strings.HasPrefix(content, "---") {
		rest := strings.TrimPrefix(content, "---")
		rest = strings.TrimLeft(rest, "\r\n")
		if end := strings.Index(rest, "\n---"); end >= 0 {
			front := rest[:end]
			body = strings.TrimLeft(strings.TrimPrefix(rest[end:], "\n---"), "\r\n")
			for _, line := range strings.Split(front, "\n") {
				key, value, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				switch strings.TrimSpace(key) {
				case "name":
					name = strings.TrimSpace(value)
					nameDeclared = true
				case "description":
					description = strings.TrimSpace(value)
					descDeclared = true
				}
			}
		}
	}
	return Skill{
		Name:         name,
		Description:  description,
		Body:         body,
		Path:         path,
		nameDeclared: nameDeclared,
		descDeclared: descDeclared,
	}
}
