package textutil

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeToolOutputRemovesNUL(t *testing.T) {
	got, replaced := SanitizeToolOutput("a\x00b\x00c")
	if got != "abc\n[sanitized: 2 invalid bytes removed]" {
		t.Fatalf("got %q", got)
	}
	if replaced != 2 {
		t.Fatalf("replaced = %d, want 2", replaced)
	}
	if strings.ContainsRune(got, 0) {
		t.Fatal("NUL survived sanitization")
	}
}

func TestSanitizeToolOutputReplacesInvalidUTF8(t *testing.T) {
	got, replaced := SanitizeToolOutput("ok\xffend")
	if got != "ok\ufffdend\n[sanitized: 1 invalid bytes removed]" {
		t.Fatalf("got %q", got)
	}
	if replaced != 1 {
		t.Fatalf("replaced = %d, want 1", replaced)
	}
	if !utf8.ValidString(got) {
		t.Fatal("output is not valid UTF-8")
	}
}

func TestSanitizeToolOutputUsesOneReplacementPerInvalidRun(t *testing.T) {
	got, replaced := SanitizeToolOutput("a\xff\xfeb")
	if got != "a\ufffdb\n[sanitized: 2 invalid bytes removed]" {
		t.Fatalf("got %q", got)
	}
	if replaced != 2 {
		t.Fatalf("replaced = %d, want 2", replaced)
	}
}

func TestSanitizeToolOutputRemovesANSI(t *testing.T) {
	got, replaced := SanitizeToolOutput("\x1b[31mred\x1b[0m")
	if strings.ContainsRune(got, 0x1b) || strings.Contains(got, "[31m") {
		t.Fatalf("ANSI survived: %q", got)
	}
	if !strings.HasPrefix(got, "red\n[sanitized: ") {
		t.Fatalf("got %q", got)
	}
	if replaced != len("\x1b[31m")+len("\x1b[0m") {
		t.Fatalf("replaced = %d, want %d", replaced, len("\x1b[31m")+len("\x1b[0m"))
	}
}

func TestSanitizeToolOutputReplacesControlsAndKeepsWhitespace(t *testing.T) {
	got, replaced := SanitizeToolOutput("a\x01b\x7f\tc\n\r")
	if got != "a?b?\tc\n\r\n[sanitized: 2 invalid bytes removed]" {
		t.Fatalf("got %q", got)
	}
	if replaced != 2 {
		t.Fatalf("replaced = %d, want 2", replaced)
	}
}

func TestSanitizeToolOutputLeavesUnicodeAlone(t *testing.T) {
	const text = "日本語の出力 🚀\nsecond line"
	got, replaced := SanitizeToolOutput(text)
	if got != text || replaced != 0 {
		t.Fatalf("got %q replaced=%d", got, replaced)
	}
}

func TestSanitizeToolOutputCapsLongOutput(t *testing.T) {
	got, replaced := SanitizeToolOutput(strings.Repeat("a", MaxToolOutputBytes+64))
	if replaced != 0 {
		t.Fatalf("replaced = %d, want 0", replaced)
	}
	if len(got) > MaxToolOutputBytes {
		t.Fatalf("len = %d, want <= %d", len(got), MaxToolOutputBytes)
	}
	if !strings.HasSuffix(got, "[truncated at 1048576 bytes]") {
		t.Fatalf("missing truncation marker: %q", got[len(got)-64:])
	}
}

func TestSanitizeToolOutputEmpty(t *testing.T) {
	got, replaced := SanitizeToolOutput("")
	if got != "" || replaced != 0 {
		t.Fatalf("got %q replaced=%d", got, replaced)
	}
}
