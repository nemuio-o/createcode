package cliui

import (
	"os"
	"strings"
	"testing"
)

func newTestTerminal(t *testing.T, input string) (*Terminal, *os.File) {
	t.Helper()
	in, err := os.CreateTemp(t.TempDir(), "in-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(t.TempDir(), "out-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		out.Close()
	})
	return &Terminal{In: in, Out: out, Err: out, theme: NewTheme(false)}, out
}

func TestEditorReadLineBackspaceAndSubmit(t *testing.T) {
	term, out := newTestTerminal(t, "abc\x7fd\r")
	editor := NewEditor(term, &History{}, nil)
	line, action, err := editor.ReadLine("> ")
	if err != nil {
		t.Fatal(err)
	}
	if line != "abd" || action != ActionSubmit {
		t.Fatalf("line=%q action=%v", line, action)
	}
	body, _ := os.ReadFile(out.Name())
	if !strings.Contains(string(body), "> abd") {
		t.Fatalf("rendered output missing prompt: %q", string(body))
	}
}

func TestEditorHistoryUp(t *testing.T) {
	term, _ := newTestTerminal(t, "first\r\x1b[A\r")
	history := &History{}
	editor := NewEditor(term, history, nil)
	line, action, err := editor.ReadLine("> ")
	if err != nil || line != "first" || action != ActionSubmit {
		t.Fatalf("first read = %q %v %v", line, action, err)
	}
	line, action, err = editor.ReadLine("> ")
	if err != nil || line != "first" || action != ActionSubmit {
		t.Fatalf("history read = %q %v %v", line, action, err)
	}
}

func TestEditorModeAndModelKeys(t *testing.T) {
	term, _ := newTestTerminal(t, "\x1b[Z")
	editor := NewEditor(term, &History{}, nil)
	_, action, err := editor.ReadLine("> ")
	if err != nil || action != ActionModeCycle {
		t.Fatalf("shift-tab action = %v err = %v", action, err)
	}
	term, _ = newTestTerminal(t, "\x1bp")
	editor = NewEditor(term, &History{}, nil)
	_, action, err = editor.ReadLine("> ")
	if err != nil || action != ActionModelPicker {
		t.Fatalf("alt-p action = %v err = %v", action, err)
	}
}

func TestEditorCtrlC(t *testing.T) {
	term, _ := newTestTerminal(t, "abc\x03")
	editor := NewEditor(term, &History{}, nil)
	_, action, err := editor.ReadLine("> ")
	if err != nil || action != ActionInterrupt {
		t.Fatalf("ctrl-c action = %v err = %v", action, err)
	}
}

func TestSlashCompletionKeepsAmbiguousCommandsOpen(t *testing.T) {
	editor := &Editor{slash: []string{"/help", "/mode", "/model", "/sessions"}}
	buf := []rune("/mo")
	cur := len(buf)
	if !editor.completeSlash(&buf, &cur) {
		t.Fatal("expected a completion")
	}
	if string(buf) != "/mode" {
		t.Fatalf("ambiguous completion = %q, want /mode", string(buf))
	}
	buf = append(buf, 'l')
	cur = len(buf)
	if string(buf) != "/model" {
		t.Fatalf("typing after ambiguous completion = %q, want /model", string(buf))
	}

	buf = []rune("/he")
	cur = len(buf)
	if !editor.completeSlash(&buf, &cur) {
		t.Fatal("expected a unique completion")
	}
	if string(buf) != "/help " {
		t.Fatalf("unique completion = %q, want /help with a space", string(buf))
	}
}
