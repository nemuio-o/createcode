package main

import (
	"io"
	"os"
	"strings"
)

// streamWriter renders streamed assistant text as it arrives. Each line starts
// with a two-space indent so it lines up with the themed reply block, and no
// markdown rendering happens while the model is still writing.
type streamWriter struct {
	out       io.Writer
	lineStart bool
	wrote     bool
}

func newStreamWriter(out io.Writer) *streamWriter {
	return &streamWriter{out: out, lineStart: true}
}

// Write emits one content delta. A bare newline continues on the next line
// without indenting an empty line.
func (w *streamWriter) Write(text string) {
	if text == "" {
		return
	}
	if text == "\n" {
		if !w.lineStart {
			_, _ = io.WriteString(w.out, "\n")
			w.lineStart = true
		}
		return
	}
	parts := strings.Split(text, "\n")
	for i, part := range parts {
		if i > 0 {
			_, _ = io.WriteString(w.out, "\n")
			w.lineStart = true
		}
		if part == "" {
			continue
		}
		if w.lineStart {
			_, _ = io.WriteString(w.out, "  ")
			w.lineStart = false
		}
		_, _ = io.WriteString(w.out, part)
		w.wrote = true
	}
}

// Wrote reports whether any text was streamed for this turn.
func (w *streamWriter) Wrote() bool { return w.wrote }

// AtLineStart reports whether the cursor is at the start of a line.
func (w *streamWriter) AtLineStart() bool { return w.lineStart }

// finish terminates a streamed block that does not end with a newline.
func (w *streamWriter) finish() {
	if w.wrote && !w.lineStart {
		_, _ = io.WriteString(w.out, "\n")
		w.lineStart = true
	}
}

// streamingEnabled reports whether the interactive chat should stream.
func streamingEnabled(noStream bool) bool {
	if noStream {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CREATECODE_NO_STREAM"))) {
	case "1", "true", "yes", "on":
		return false
	}
	return true
}
