package main

import (
	"io"
	"os"
	"strings"
)

type streamWriter struct {
	out       io.Writer
	lineStart bool
	wrote     bool
}

func newStreamWriter(out io.Writer) *streamWriter {
	return &streamWriter{out: out, lineStart: true}
}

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

func (w *streamWriter) Wrote() bool { return w.wrote }

func (w *streamWriter) AtLineStart() bool { return w.lineStart }

func (w *streamWriter) finish() {
	if w.wrote && !w.lineStart {
		_, _ = io.WriteString(w.out, "\n")
		w.lineStart = true
	}
}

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
