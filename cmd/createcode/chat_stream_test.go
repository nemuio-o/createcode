package main

import (
	"bytes"
	"testing"
)

func TestStreamWriterIndentsEveryLine(t *testing.T) {
	var buf bytes.Buffer
	w := newStreamWriter(&buf)
	w.Write("hello\nworld")
	if got, want := buf.String(), "  hello\n  world"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	if !w.Wrote() || w.AtLineStart() {
		t.Fatalf("wrote = %v lineStart = %v", w.Wrote(), w.AtLineStart())
	}
	w.finish()
	if got := buf.String(); got != "  hello\n  world\n" {
		t.Fatalf("finished output = %q", got)
	}
}

func TestStreamWriterJoinsChunksWithoutIndent(t *testing.T) {
	var buf bytes.Buffer
	w := newStreamWriter(&buf)
	w.Write("he")
	w.Write("llo")
	if got := buf.String(); got != "  hello" {
		t.Fatalf("output = %q, want one indented word", got)
	}
}

func TestStreamWriterNewlineKeepsLineStart(t *testing.T) {
	var buf bytes.Buffer
	w := newStreamWriter(&buf)
	w.Write("first")
	w.Write("\n")
	w.Write("second")
	if got, want := buf.String(), "  first\n  second"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestStreamWriterBareNewlineDoesNotIndentEmptyLine(t *testing.T) {
	var buf bytes.Buffer
	w := newStreamWriter(&buf)
	w.Write("\n")
	if w.Wrote() {
		t.Fatal("a bare newline must not count as streamed text")
	}
	if got := buf.String(); got != "" {
		t.Fatalf("output = %q, want empty", got)
	}
	w.Write("text")
	if got := buf.String(); got != "  text" {
		t.Fatalf("output = %q", got)
	}
}

func TestStreamingDisabledByEnv(t *testing.T) {
	t.Setenv("CREATECODE_NO_STREAM", "1")
	if streamingEnabled(false) {
		t.Fatal("CREATECODE_NO_STREAM=1 must disable streaming")
	}
	t.Setenv("CREATECODE_NO_STREAM", "")
	if !streamingEnabled(false) || streamingEnabled(true) {
		t.Fatal("streaming should be enabled unless the flag is set")
	}
}
