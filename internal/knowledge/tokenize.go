package knowledge

import (
	"strings"
	"unicode"
)

func tokenize(s string) []string {
	var out []string
	var run []rune
	flush := func() {
		if len(run) == 0 {
			return
		}
		if containsCJK(run) {
			if len(run) == 1 {
				out = append(out, strings.ToLower(string(run)))
			} else {
				for i := 0; i+1 < len(run); i++ {
					out = append(out, strings.ToLower(string(run[i:i+2])))
				}
			}
		} else {
			out = append(out, strings.ToLower(string(run)))
		}
		run = run[:0]
	}
	for _, r := range s {
		switch {
		case isCJK(r):
			if len(run) > 0 && !containsCJK(run) {
				flush()
			}
			run = append(run, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if len(run) > 0 && containsCJK(run) {
				flush()
			}
			run = append(run, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

func isCJK(r rune) bool {

	return r == '\u30fc' || unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r)
}

func containsCJK(runes []rune) bool {
	for _, r := range runes {
		if isCJK(r) {
			return true
		}
	}
	return false
}

func uniqueTokens(s string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, tok := range tokenize(s) {
		if tok == "" || seen[tok] {
			continue
		}
		seen[tok] = true
		out = append(out, tok)
	}
	return out
}
