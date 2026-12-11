package cliui

import (
	"bufio"
	"strings"
	"testing"
)

func TestDecodeKeySequences(t *testing.T) {
	cases := []struct {
		name string
		in   string
		code keyCode
		r    rune
	}{
		{"enter", "\r", keyEnter, 0},
		{"newline", "\n", keyNewline, 0},
		{"up", "\x1b[A", keyUp, 0},
		{"down", "\x1b[B", keyDown, 0},
		{"right", "\x1b[C", keyRight, 0},
		{"left", "\x1b[D", keyLeft, 0},
		{"home", "\x1b[H", keyHome, 0},
		{"end", "\x1b[F", keyEnd, 0},
		{"delete", "\x1b[3~", keyDelete, 0},
		{"shift-tab", "\x1b[Z", keyShiftTab, 0},
		{"alt-p", "\x1bp", keyAltP, 0},
		{"ctrl-c", "\x03", keyCtrlC, 0},
		{"ctrl-s", "\x13", keyCtrlS, 0},
		{"tab", "\t", keyTab, 0},
		{"backspace", "\x7f", keyBackspace, 0},
		{"unicode", "あ", keyRune, 'あ'},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := decodeKey(bufio.NewReader(strings.NewReader(tc.in)))
			if err != nil {
				t.Fatal(err)
			}
			if ev.code != tc.code || ev.r != tc.r {
				t.Fatalf("decodeKey(%q) = %+v, want code=%v r=%q", tc.in, ev, tc.code, tc.r)
			}
		})
	}
}

func TestHistoryNavigation(t *testing.T) {
	h := &History{}
	h.Add("one")
	h.Add("two")
	h.Add("two")
	if got := h.Prev("draft"); got != "two" {
		t.Fatalf("Prev = %q", got)
	}
	if got := h.Prev(""); got != "one" {
		t.Fatalf("Prev = %q", got)
	}
	if got := h.Next(); got != "two" {
		t.Fatalf("Next = %q", got)
	}
	if got := h.Next(); got != "draft" {
		t.Fatalf("Next = %q", got)
	}
}

func TestLongestCommonPrefix(t *testing.T) {
	if got := longestCommonPrefix([]string{"/mode", "/model", "/models"}); got != "/mode" {
		t.Fatalf("prefix = %q", got)
	}
	if got := longestCommonPrefix([]string{"/help", "/model"}); got != "/" {
		t.Fatalf("prefix = %q", got)
	}
}

func TestVisibleLenIgnoresANSI(t *testing.T) {
	if got := visibleLen("\x1b[32m build \x1b[0m › "); got != 10 {
		t.Fatalf("visibleLen = %d", got)
	}
}
