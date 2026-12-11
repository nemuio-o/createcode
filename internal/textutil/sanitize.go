// Package textutil contains small, dependency-free text helpers shared by the
// CLI, serve and agent paths.
package textutil

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxToolOutputBytes caps sanitized tool output. Tools that enforce a smaller
// limit keep it; this is the shared ceiling for everything that reaches a
// message or an event stream.
const MaxToolOutputBytes = 1 << 20

// SanitizeToolOutput makes untrusted tool output safe to store and display.
//
// Invalid UTF-8 is replaced with U+FFFD, NUL bytes are removed, other C0
// control bytes (except tab, LF and CR) and DEL become '?', and ANSI escape
// sequences are removed. When any byte is changed, one diagnostic line is
// appended so the transformation is visible instead of silent. Output over
// MaxToolOutputBytes is truncated with an explicit marker.
//
// replaced is the number of input bytes that were removed or replaced; the
// appended diagnostic lines are not part of the count.
func SanitizeToolOutput(s string) (clean string, replaced int) {
	if s == "" {
		return "", 0
	}

	s, ansiBytes := stripANSI(s)
	replaced += ansiBytes

	if !utf8.ValidString(s) {
		replaced += invalidUTF8Bytes(s)
		s = strings.ToValidUTF8(s, "\uFFFD")
	}

	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch {
			case c == 0:
				replaced++
			case c == '\t' || c == '\n' || c == '\r':
				b.WriteByte(c)
			case c < 0x20 || c == 0x7f:
				b.WriteByte('?')
				replaced++
			default:
				b.WriteByte(c)
			}
			i++
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		b.WriteString(s[i : i+size])
		i += size
	}

	clean = b.String()
	if len(clean) > MaxToolOutputBytes {
		marker := fmt.Sprintf("[truncated at %d bytes]", MaxToolOutputBytes)
		limit := MaxToolOutputBytes - len(marker) - 1
		if limit < 0 {
			limit = 0
		}
		clean = appendLine(truncateUTF8(clean, limit), marker)
	}
	if replaced > 0 {
		clean = appendLine(clean, fmt.Sprintf("[sanitized: %d invalid bytes removed]", replaced))
	}
	return clean, replaced
}

// stripANSI removes terminal escape sequences and returns the number of bytes
// removed.
func stripANSI(s string) (string, int) {
	if strings.IndexByte(s, 0x1b) < 0 {
		return s, 0
	}
	var b strings.Builder
	b.Grow(len(s))
	removed := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			if n := ansiSequenceLen(s[i:]); n > 0 {
				removed += n
				i += n
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), removed
}

// invalidUTF8Bytes counts the bytes that do not belong to a valid UTF-8
// encoding. A run of invalid bytes counts as one byte per byte.
func invalidUTF8Bytes(s string) int {
	n := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			n++
		}
		i += size
	}
	return n
}

// ansiSequenceLen returns the byte length of the ANSI escape sequence at the
// start of s, or 0 when s does not begin with a complete sequence. Control
// sequences (CSI), operating-system commands (OSC) and two-byte escapes are
// recognized so terminal state cannot be injected through output.
func ansiSequenceLen(s string) int {
	if len(s) < 2 || s[0] != 0x1b {
		return 0
	}
	switch s[1] {
	case '[':
		for i := 2; i < len(s); i++ {
			c := s[i]
			if c >= 0x40 && c <= 0x7e {
				return i + 1
			}
			if c < 0x20 || c > 0x3f {
				return 0
			}
		}
	case ']':
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
	default:
		if s[1] >= 0x40 && s[1] <= 0x5f {
			return 2
		}
	}
	return 0
}

// appendLine adds line on its own line, without leaving a blank line when s
// already ends with a newline.
func appendLine(s, line string) string {
	switch {
	case s == "":
		return line
	case strings.HasSuffix(s, "\n"):
		return s + line
	default:
		return s + "\n" + line
	}
}

// truncateUTF8 cuts s to at most max bytes without splitting a rune.
func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
