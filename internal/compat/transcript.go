package compat

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

const maxTranscriptBytes = 64 << 20

func ClaudeProjectsRoot() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

var transcriptIDRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,80}$`)

func ValidateTranscriptPath(path string) (string, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return "", errors.New("path is required")
	}
	if !strings.EqualFold(filepath.Ext(p), ".jsonl") {
		return "", fmt.Errorf("refusing %q: only .jsonl transcript files can be imported", p)
	}
	if hasParentSegment(p) {
		return "", fmt.Errorf("refusing %q: path must not contain ..", p)
	}
	root := ClaudeProjectsRoot()
	if root == "" {
		return "", errors.New("cannot locate the Claude Code projects folder")
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("cannot read the Claude Code projects folder: %w", err)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("refusing %q: %w", p, err)
	}
	if !withinDir(rootReal, target) {
		return "", fmt.Errorf("refusing %q: it is not under %s", p, root)
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("refusing %q: not a regular file", p)
	}
	if info.Size() > maxTranscriptBytes {
		return "", fmt.Errorf("refusing %q: file is larger than %d bytes", p, maxTranscriptBytes)
	}
	return target, nil
}

func hasParentSegment(path string) bool {
	for _, seg := range strings.FieldsFunc(filepath.ToSlash(path), func(r rune) bool { return r == '/' }) {
		if seg == ".." {
			return true
		}
	}
	return false
}

func withinDir(dir, target string) bool {
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func ReadClaudeTranscript(path string) (session.Export, error) {
	resolved, err := ValidateTranscriptPath(path)
	if err != nil {
		return session.Export{}, err
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return session.Export{}, err
	}
	id := strings.TrimSuffix(filepath.Base(resolved), filepath.Ext(resolved))
	return ConvertClaudeTranscript(id, data)
}

func ConvertClaudeTranscript(id string, data []byte) (session.Export, error) {
	if !transcriptIDRe.MatchString(id) {
		id = "claude-code"
	}
	if len(data) > maxTranscriptBytes {
		return session.Export{}, fmt.Errorf("transcript is larger than %d bytes", maxTranscriptBytes)
	}

	var (
		messages    []provider.Message
		createdAt   []int64
		cwd         string
		firstTS     int64
		lastTS      int64
		titleSource string
	)

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 1<<20), 32<<20)
	for sc.Scan() {
		var line transcriptLine
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		if line.CWD != "" && cwd == "" {
			cwd = line.CWD
		}
		ts := parseTranscriptTime(line.Timestamp)
		if ts > 0 {
			if firstTS == 0 {
				firstTS = ts
			}
			lastTS = ts
		}
		if line.IsMeta || line.IsSidechain || (line.Type != "user" && line.Type != "assistant") {
			continue
		}
		text, tools := transcriptContent(line.Message.Content)
		switch line.Type {
		case "user":
			text = strings.TrimSpace(reminderTagRe.ReplaceAllString(text, ""))
			if text == "" || commandTagRe.MatchString(text) {
				continue
			}
			if titleSource == "" {
				titleSource = text
			}
			messages = append(messages, provider.Message{Role: provider.RoleUser, Content: text})
			createdAt = append(createdAt, ts)
		case "assistant":
			var parts []string
			if t := strings.TrimSpace(text); t != "" {
				parts = append(parts, t)
			}
			parts = append(parts, tools...)
			if len(parts) == 0 {
				continue
			}
			add := strings.Join(parts, "\n")

			if n := len(messages); n > 0 && messages[n-1].Role == provider.RoleAssistant {
				messages[n-1].Content += "\n\n" + add
				continue
			}
			messages = append(messages, provider.Message{Role: provider.RoleAssistant, Content: add})
			createdAt = append(createdAt, ts)
		}
	}
	if err := sc.Err(); err != nil {
		return session.Export{}, err
	}

	if firstTS == 0 {
		firstTS = time.Now().UnixMilli()
	}
	if lastTS == 0 {
		lastTS = firstTS
	}
	title := transcriptTitle(titleSource)
	if title == "" {
		title = id
	}
	export := session.Export{
		Session: session.Session{
			ID:        id,
			Title:     title,
			CWD:       cwd,
			CreatedAt: firstTS,
			UpdatedAt: lastTS,
		},
		Messages:         messages,
		MessageCreatedAt: createdAt,
	}
	return export, nil
}

type transcriptLine struct {
	Type        string `json:"type"`
	CWD         string `json:"cwd"`
	Timestamp   string `json:"timestamp"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type transcriptBlock struct {
	Type  string         `json:"type"`
	Text  string         `json:"text"`
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

var (
	reminderTagRe = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	commandTagRe  = regexp.MustCompile(`(?s)^\s*<(command-name|command-message|command-args|local-command-stdout|local-command-stderr|local-command-caveat)>`)
)

func transcriptContent(raw json.RawMessage) (string, []string) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	var blocks []transcriptBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return "", nil
	}
	var text, tools []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			text = append(text, b.Text)
		case "tool_use":
			tools = append(tools, "- *Used "+b.Name+toolSummary(b.Input)+"*")
		}
	}
	return strings.Join(text, "\n"), tools
}

func toolSummary(input map[string]any) string {
	for _, key := range []string{"file_path", "path", "command", "pattern", "url", "query", "description", "prompt"} {
		if v, ok := input[key].(string); ok && strings.TrimSpace(v) != "" {
			v = strings.Join(strings.Fields(v), " ")
			if r := []rune(v); len(r) > 100 {
				v = string(r[:99]) + "..."
			}
			return ": " + v
		}
	}
	return ""
}

func parseTranscriptTime(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixMilli()
	}
	return 0
}

func transcriptTitle(s string) string {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0])
	if r := []rune(line); len(r) > 80 {
		line = string(r[:79]) + "..."
	}
	return line
}
