package compat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

// isolateHome points the Claude Code root at a temp dir and returns it.
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	return home
}

const fixture = `{"type":"user","cwd":"C:\\work\\proj","timestamp":"2026-11-01T10:00:00Z","message":{"role":"user","content":"Fix the login bug"}}
{"type":"assistant","timestamp":"2026-11-01T10:00:05Z","message":{"role":"assistant","content":[{"type":"text","text":"Looking now."},{"type":"tool_use","name":"Read","input":{"file_path":"a.go"}}]}}
{"type":"user","timestamp":"2026-11-01T10:00:06Z","message":{"role":"user","content":[{"type":"tool_result","content":"package a"}]}}
{"type":"assistant","timestamp":"2026-11-01T10:00:07Z","message":{"role":"assistant","content":[{"type":"text","text":"Fixed it."}]}}
this is not json
{"type":"system","timestamp":"2026-11-01T10:00:08Z","message":{"role":"user","content":"ignored"}}
{"type":"user","timestamp":"2026-11-01T10:00:09Z","message":{"role":"user","content":"<system-reminder>internal</system-reminder>"}}
`

func TestConvertClaudeTranscript(t *testing.T) {
	exp, err := ConvertClaudeTranscript("abc-123", []byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if exp.Session.ID != "abc-123" {
		t.Fatalf("ID = %q", exp.Session.ID)
	}
	if exp.Session.Title != "Fix the login bug" {
		t.Fatalf("Title = %q", exp.Session.Title)
	}
	if exp.Session.CWD != `C:\work\proj` {
		t.Fatalf("CWD = %q", exp.Session.CWD)
	}
	// The tool-result user line is skipped, so the two assistant lines are
	// consecutive and form one reply.
	if len(exp.Messages) != 2 {
		t.Fatalf("messages = %d (%+v)", len(exp.Messages), exp.Messages)
	}
	if exp.Messages[0].Role != provider.RoleUser || exp.Messages[0].Content != "Fix the login bug" {
		t.Fatalf("message 0 = %+v", exp.Messages[0])
	}
	if exp.Messages[1].Role != provider.RoleAssistant {
		t.Fatalf("message 1 role = %q", exp.Messages[1].Role)
	}
	if !strings.Contains(exp.Messages[1].Content, "Looking now.") || !strings.Contains(exp.Messages[1].Content, "Used Read: a.go") || !strings.Contains(exp.Messages[1].Content, "Fixed it.") {
		t.Fatalf("assistant text/tool summary = %q", exp.Messages[1].Content)
	}
	if len(exp.MessageCreatedAt) != len(exp.Messages) {
		t.Fatalf("timestamps = %d, messages = %d", len(exp.MessageCreatedAt), len(exp.Messages))
	}
	if exp.MessageCreatedAt[0] == 0 {
		t.Fatal("first message should have a timestamp")
	}
	if exp.Session.CreatedAt == 0 || exp.Session.UpdatedAt < exp.Session.CreatedAt {
		t.Fatalf("session times = %d, %d", exp.Session.CreatedAt, exp.Session.UpdatedAt)
	}
}

func TestConvertTranscriptSkipsUnknownWithoutFailing(t *testing.T) {
	exp, err := ConvertClaudeTranscript("id", []byte("garbage\n{\"type\":\"nope\"}\n"))
	if err != nil {
		t.Fatalf("unknown lines must not be fatal: %v", err)
	}
	if len(exp.Messages) != 0 {
		t.Fatalf("messages = %+v", exp.Messages)
	}
}

func TestValidateTranscriptPath(t *testing.T) {
	home := isolateHome(t)
	proj := filepath.Join(home, ".claude", "projects", "-work-proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(proj, "11111111-2222-3333-4444-555555555555.jsonl")
	if err := os.WriteFile(good, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateTranscriptPath(good); err != nil {
		t.Fatalf("valid path rejected: %v", err)
	}

	// A .txt file is refused.
	txt := filepath.Join(proj, "notes.txt")
	if err := os.WriteFile(txt, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateTranscriptPath(txt); err == nil {
		t.Fatal("non-.jsonl should be refused")
	}

	// A path outside ~/.claude/projects is refused.
	outside := filepath.Join(home, "outside.jsonl")
	if err := os.WriteFile(outside, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateTranscriptPath(outside); err == nil {
		t.Fatal("path outside the projects root should be refused")
	}

	// A ".." segment is refused even when it resolves inside.
	withDots := good + string(filepath.Separator) + ".." + string(filepath.Separator) + filepath.Base(good)
	if _, err := ValidateTranscriptPath(withDots); err == nil {
		t.Fatal("path with .. should be refused")
	}

	// A missing file is an error, not a panic.
	if _, err := ValidateTranscriptPath(filepath.Join(proj, "missing.jsonl")); err == nil {
		t.Fatal("missing file should be refused")
	}
}

func TestValidateTranscriptRejectsSymlinkEscape(t *testing.T) {
	home := isolateHome(t)
	proj := filepath.Join(home, ".claude", "projects", "p")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home, "secret.jsonl")
	if err := os.WriteFile(outside, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(proj, "escape.jsonl")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create symlink on this system: %v", err)
	}
	if _, err := ValidateTranscriptPath(link); err == nil {
		t.Fatal("symlink escaping the projects root should be refused")
	}
}
