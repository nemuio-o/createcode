package server

import (
	"strings"
	"testing"
)

func TestDeriveThreadTitle(t *testing.T) {
	cases := []struct{ name, prompt, want string }{
		{"ascii", "fix the login bug", "fix the login bug"},
		{"collapses whitespace", "hello   world\n\nnext line", "hello world next line"},
		{"trims edges", "  spaced title  ", "spaced title"},
		{"leading heading", "### Fix the login bug", "Fix the login bug"},
		{"leading quote and list markers", "> - * note this", "note this"},
		{"crlf", "line one\r\nline two", "line one line two"},
		{"exactly 40 runes", strings.Repeat("a", 40), strings.Repeat("a", 40)},
		{"more than 40 runes", strings.Repeat("a", 41), strings.Repeat("a", 40) + "…"},
		{"japanese within limit", strings.Repeat("あ", 40), strings.Repeat("あ", 40)},
		{"japanese over limit", strings.Repeat("あ", 41), strings.Repeat("あ", 40) + "…"},
		{"whitespace only", "   \n\t\r\n", ""},
		{"markdown only", "### > - *", ""},
	}
	for _, tc := range cases {
		if got := deriveThreadTitle(tc.prompt); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
