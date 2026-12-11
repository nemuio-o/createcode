// Package command discovers reusable prompt templates ("custom commands") from
// createcode, Claude and opencode directories and expands them into prompts.
package command

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/tool"
)

// Command is one markdown template with optional frontmatter.
type Command struct {
	Name        string
	Description string
	Agent       string
	Model       string
	Subtask     bool
	Body        string
	Path        string
	Source      string
}

const (
	maxIncludeBytes = 64 << 10
	maxIncludes     = 20
	shellTimeout    = 60 * time.Second
)

var includePattern = regexp.MustCompile(`(^|[\s(])@([^\s"']+)`)

type sourceDir struct {
	dir    string
	source string
}

// Load scans the command directories, lowest precedence first, and returns the
// merged commands sorted by name. Native createcode commands win over claude,
// opencode and trusted plugin ones with the same name.
func Load(root string) ([]Command, []string) {
	var dirs []sourceDir
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, sourceDir{filepath.Join(home, ".claude", "commands"), "claude-user"})
	}
	dirs = append(dirs,
		sourceDir{filepath.Join(root, ".opencode", "commands"), "opencode"},
		sourceDir{filepath.Join(root, ".claude", "commands"), "claude-project"},
		sourceDir{filepath.Join(root, ".createcode", "commands"), "createcode"},
	)
	byName := map[string]Command{}
	var warnings []string
	for _, d := range dirs {
		cmds, warns := loadDir(d.dir, d.source)
		warnings = append(warnings, warns...)
		for _, c := range cmds {
			key := strings.ToLower(c.Name)
			if prev, ok := byName[key]; ok && prev.Source == "createcode" {
				continue
			}
			byName[key] = c
		}
	}
	for _, p := range plugin.PluginCommands(root) {
		cmds, warns := loadDir(p.CommandsDir, "plugin:"+p.Name)
		warnings = append(warnings, warns...)
		for _, c := range cmds {
			c.Name = p.Name + ":" + c.Name
			key := strings.ToLower(c.Name)
			if _, ok := byName[key]; ok {
				continue
			}
			byName[key] = c
		}
	}
	out := make([]Command, 0, len(byName))
	for _, c := range byName {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, warnings
}

// Find returns the named command (case-insensitive).
func Find(cmds []Command, name string) (Command, bool) {
	name = strings.TrimSpace(name)
	for _, c := range cmds {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return Command{}, false
}

func loadDir(dir, source string) ([]Command, []string) {
	var out []Command
	var warnings []string
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, nil
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", p, err))
			return nil
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".md") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", p, err))
			return nil
		}
		meta, body := splitFrontmatter(string(data))
		out = append(out, Command{
			Name:        nameFromPath(rel),
			Description: meta["description"],
			Agent:       meta["agent"],
			Model:       meta["model"],
			Subtask:     truthy(meta["subtask"]),
			Body:        body,
			Path:        p,
			Source:      source,
		})
		return nil
	})
	return out, warnings
}

func nameFromPath(rel string) string {
	rel = strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel))
	rel = strings.TrimSuffix(rel, "/")
	return strings.ReplaceAll(rel, "/", ":")
}

func splitFrontmatter(data string) (map[string]string, string) {
	meta := map[string]string{}
	text := strings.ReplaceAll(data, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return meta, text
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return meta, text
	}
	block := rest[:end]
	body := strings.TrimPrefix(rest[end:], "\n---")
	body = strings.TrimPrefix(body, "\n")
	for _, line := range strings.Split(block, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		val = strings.Trim(val, `"'`)
		if key != "" {
			meta[key] = val
		}
	}
	return meta, body
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "yes", "on", "1":
		return true
	}
	return false
}

// Expand renders a command body with the given arguments. $ARGUMENTS, $1..$9,
// @path includes and !shell lines are supported. Shell lines run in root and
// only when allowShell approves them; otherwise expansion fails instead of
// running them.
func Expand(c Command, args string, ws *tool.Workspace, root string, allowShell func(string) bool) (string, error) {
	body := strings.ReplaceAll(c.Body, "$ARGUMENTS", args)
	fields := strings.Fields(args)
	for i := 1; i <= 9 && i <= len(fields); i++ {
		body = strings.ReplaceAll(body, fmt.Sprintf("$%d", i), fields[i-1])
	}
	if !strings.Contains(c.Body, "$ARGUMENTS") && strings.TrimSpace(args) != "" {
		body = strings.TrimRight(body, "\n") + "\n\n" + args
	}

	body, err := expandIncludes(body, ws)
	if err != nil {
		return "", err
	}
	return expandShell(body, root, allowShell)
}

func expandIncludes(body string, ws *tool.Workspace) (string, error) {
	if ws == nil {
		return body, nil
	}
	count := 0
	var firstErr error
	out := includePattern.ReplaceAllStringFunc(body, func(m string) string {
		sub := includePattern.FindStringSubmatch(m)
		if sub == nil || len(sub) < 3 {
			return m
		}
		if count >= maxIncludes {
			return m
		}
		p, err := ws.Resolve(sub[2])
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return m
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return m
		}
		count++
		if len(data) > maxIncludeBytes {
			data = data[:maxIncludeBytes]
		}
		return sub[1] + string(data)
	})
	return out, firstErr
}

func expandShell(body, root string, allowShell func(string) bool) (string, error) {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "!") {
			continue
		}
		cmd := strings.TrimSpace(strings.TrimPrefix(trimmed, "!"))
		if cmd == "" {
			lines[i] = ""
			continue
		}
		if allowShell == nil || !allowShell(cmd) {
			return "", fmt.Errorf("shell expansion %q is not allowed by the permission policy (add allow_cmd=%s)", cmd, strings.Fields(cmd)[0])
		}
		out, err := runShell(cmd, root)
		if err != nil {
			return "", fmt.Errorf("shell expansion %q failed: %w", cmd, err)
		}
		lines[i] = strings.TrimRight(out, "\n")
	}
	return strings.Join(lines, "\n"), nil
}

func runShell(command, root string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), shellTimeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if len(out) > maxIncludeBytes {
		out = out[:maxIncludeBytes]
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", errors.New("timed out")
		}
		return "", err
	}
	return string(out), nil
}
