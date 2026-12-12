package textutil

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const MaxToolOutputBytes = 1 << 20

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

func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
