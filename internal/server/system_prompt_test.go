package server

import (
	"strings"
	"testing"
)

func TestBaseServerSystemPromptIncludesResponseStyle(t *testing.T) {
	for _, rules := range []string{"", "Project rules"} {
		system := baseServerSystemPrompt(rules)
		if !strings.Contains(system, "Do not use emoji in responses. Reply in the user's language.") {
			t.Fatalf("system prompt %q does not contain the response style rule: %q", rules, system)
		}
		if strings.Contains(system, "Suggested work location") {
			t.Fatalf("system prompt %q still contains the workspace suggestion: %q", rules, system)
		}
	}
}
