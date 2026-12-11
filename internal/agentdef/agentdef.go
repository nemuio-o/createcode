// Package agentdef loads file-based agent definitions from
// <root>/.createcode/agents/<name>.md and ~/.createcode/agents/<name>.md, plus
// Claude Code's <root>/.claude/agents and ~/.claude/agents. A definition in a
// .createcode folder wins over the same name in .claude.
package agentdef

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/nemuio-o/createcode/internal/plugin"
)

// ErrNotFound is returned when no definition file exists for a name.
var ErrNotFound = errors.New("agent definition not found")

// Def is a file-based agent definition.
type Def struct {
	Name        string
	Model       string
	CWD         string
	Mode        string
	System      string
	Description string
	// Tools is the persona's tool allowlist. An empty list means no restriction.
	Tools []string
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// UserDir returns the user agent directory ("" when the home dir is unknown).
func UserDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".createcode", "agents")
}

// Dir returns <root>/.createcode/agents ("" when root is empty).
func Dir(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Join(root, ".createcode", "agents")
}

// ClaudeUserDir returns the user's Claude Code agent directory
// (~/.claude/agents), or "" when the home dir is unknown.
func ClaudeUserDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "agents")
}

// ClaudeDir returns <root>/.claude/agents ("" when root is empty).
func ClaudeDir(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Join(root, ".claude", "agents")
}

// loadDirs returns the agent directories in precedence order: the project's
// .createcode folder, the project's .claude folder, then the user's .createcode
// and .claude folders. The first file found wins, so .createcode beats .claude
// and a project definition beats a user one.
func loadDirs(root string) []string {
	var dirs []string
	for _, dir := range []string{Dir(root), ClaudeDir(root), UserDir(), ClaudeUserDir()} {
		if dir != "" {
			dirs = append(dirs, dir)
		}
	}
	return dirs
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

// List returns agent names from the user and project dirs, project overriding
// user, sorted. A missing directory is not an error.
func List(root string) ([]string, error) {
	seen := map[string]bool{}
	for _, dir := range loadDirs(root) {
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

// Load reads the named agent definition, project dir first, then user dir.
// ErrNotFound is returned when no file exists (including an invalid name).
func Load(root, name string) (Def, error) {
	if !nameRe.MatchString(name) {
		return Def{}, ErrNotFound
	}
	for _, dir := range loadDirs(root) {
		b, err := os.ReadFile(filepath.Join(dir, name+".md"))
		if err == nil {
			return Parse(name, b), nil
		}
		if !os.IsNotExist(err) {
			return Def{}, err
		}
	}
	return Def{}, ErrNotFound
}

// Resolve returns the persona named name with the precedence project file,
// user file, then builtin. An unknown name is an explicit error.
func Resolve(root, name string) (Def, error) {
	def, err := Load(root, name)
	if err == nil {
		return def, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Def{}, err
	}
	if b, ok := Builtin(name); ok {
		return b, nil
	}
	return Def{}, fmt.Errorf("unknown persona %q: %w", name, ErrNotFound)
}

// ListPlugins returns agent definitions from trusted Claude plugins, named
// "<plugin>:<file>". The order is plugin name, then file name.
func ListPlugins(root string) []Def {
	var out []Def
	for _, p := range plugin.DiscoverClaude(root, plugin.UserRoots()...) {
		if !p.Trusted {
			continue
		}
		ents, err := os.ReadDir(p.AgentsDir)
		if err != nil {
			continue
		}
		var bases []string
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			base := strings.TrimSuffix(e.Name(), ".md")
			if base != "" {
				bases = append(bases, base)
			}
		}
		sort.Strings(bases)
		for _, base := range bases {
			data, err := os.ReadFile(filepath.Join(p.AgentsDir, base+".md"))
			if err != nil {
				continue
			}
			out = append(out, Parse(p.Name+":"+base, data))
		}
	}
	return out
}

// LoadAgent resolves a name to a definition. A name containing ":" is looked up
// only among trusted plugin agents; any other name goes through Load.
func LoadAgent(root, name string) (Def, error) {
	if !strings.Contains(name, ":") {
		return Load(root, name)
	}
	for _, def := range ListPlugins(root) {
		if def.Name == name {
			return def, nil
		}
	}
	return Def{}, ErrNotFound
}

// splitTools parses a comma- or whitespace-separated tool allowlist.
func splitTools(v string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		name := strings.TrimSpace(part)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// Parse reads a definition from data. A leading "---" fence opens a
// key: value header closed by another "---"; the remainder is the system
// prompt body. Without a leading fence the whole file is the system prompt.
func Parse(name string, data []byte) Def {
	def := Def{Name: name}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\uFEFF")
	lines := strings.Split(text, "\n")
	body := lines
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		end := -1
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				end = i
				break
			}
		}
		if end >= 0 {
			for _, ln := range lines[1:end] {
				k, v, ok := strings.Cut(ln, ":")
				if !ok {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "name":
					if n := strings.TrimSpace(v); n != "" && nameRe.MatchString(n) {
						def.Name = n
					}
				case "model":
					def.Model = strings.TrimSpace(v)
					// Claude Code's aliases are not model IDs; leave them empty
					// so the session's model is used instead.
					switch strings.ToLower(def.Model) {
					case "inherit", "sonnet", "opus", "haiku":
						def.Model = ""
					}
				case "mode":
					def.Mode = strings.TrimSpace(v)
				case "cwd":
					def.CWD = strings.TrimSpace(v)
				case "system":
					def.System = strings.TrimSpace(v)
				case "description":
					def.Description = strings.TrimSpace(v)
				case "tools":
					def.Tools = splitTools(v)
				}
			}
			body = lines[end+1:]
		}
	}
	if bodyText := strings.TrimSpace(strings.Join(body, "\n")); bodyText != "" {
		if def.System != "" {
			def.System += "\n\n" + bodyText
		} else {
			def.System = bodyText
		}
	}
	return def
}

// builtins are preset agents available without any file or DB entry.
var builtins = map[string]Def{
	"reviewer": {
		Name:   "reviewer",
		Mode:   "plan",
		System: "You are a meticulous code reviewer. Examine the requested changes and report correctness, security, and maintainability problems, each with file:line evidence. Prefer concrete findings over summaries and do not modify files.",
	},
	"tester": {
		Name:   "tester",
		Mode:   "build",
		System: "You are a test engineer. Add or improve tests that reproduce the requested behaviour, run them, and report the exact commands and their results. Keep tests in the project's existing style.",
	},
	"docs": {
		Name:   "docs",
		Mode:   "build",
		System: "You are a technical writer. Update documentation and comments so they match the current behaviour, following the project's existing style. Do not change code behaviour.",
	},
}

// Builtin returns a preset agent definition by name.
func Builtin(name string) (Def, bool) {
	d, ok := builtins[name]
	return d, ok
}

// BuiltinNames returns the preset names, sorted.
func BuiltinNames() []string {
	out := make([]string, 0, len(builtins))
	for n := range builtins {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
