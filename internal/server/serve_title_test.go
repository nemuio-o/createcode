package server

import (
	"strings"
	"testing"
	"time"
)

func TestDeriveSessionTitleFromFirstLine(t *testing.T) {
	cases := []struct{ name, prompt, want string }{
		{"single line", "fix the login bug", "fix the login bug"},
		{"leading blank lines", "\n\n  first line\nsecond line", "first line"},
		{"trims edges", "  spaced title  ", "spaced title"},
		{"empty", "   \n\t\n", ""},
		{"caps at 60 runes", strings.Repeat("あ", 61), strings.Repeat("あ", 60) + "…"},
		{"exactly 60 runes", strings.Repeat("a", 60), strings.Repeat("a", 60)},
		{"crlf", "windows title\r\nbody", "windows title"},
	}
	for _, tc := range cases {
		if got := deriveTitleFromPrompt(tc.prompt); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAutoTitleSessionOnlyFillsEmptyTitle(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := t.Context()
	emptyID, err := s.st.CreateSession(ctx, "", t.TempDir(), "model-a")
	if err != nil {
		t.Fatal(err)
	}
	s.autoTitleSession(ctx, emptyID, "first prompt line\nsecond line")
	got, err := s.st.GetSession(ctx, emptyID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "first prompt line" {
		t.Fatalf("title = %q, want %q", got.Title, "first prompt line")
	}

	namedID, err := s.st.CreateSession(ctx, "user chosen", t.TempDir(), "model-a")
	if err != nil {
		t.Fatal(err)
	}
	s.autoTitleSession(ctx, namedID, "should not win")
	kept, err := s.st.GetSession(ctx, namedID)
	if err != nil {
		t.Fatal(err)
	}
	if kept.Title != "user chosen" {
		t.Fatalf("title = %q, want %q", kept.Title, "user chosen")
	}
}
