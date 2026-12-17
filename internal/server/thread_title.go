package server

import (
	"strings"
	"unicode"
)

const threadTitleMaxRunes = 40

func deriveThreadTitle(prompt string) string {
	text := strings.Join(strings.Fields(prompt), " ")
	text = strings.TrimLeftFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("#>-*", r)
	})
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > threadTitleMaxRunes {
		return string(runes[:threadTitleMaxRunes]) + "…"
	}
	return text
}
