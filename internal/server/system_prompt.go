package server

import "strings"

const serverResponseStyleInstruction = "Do not use emoji in responses. Reply in the user's language."

func baseServerSystemPrompt(rules string) string {
	rules = strings.TrimSpace(rules)
	if rules == "" {
		return serverResponseStyleInstruction
	}
	return rules + "\n\n" + serverResponseStyleInstruction
}
