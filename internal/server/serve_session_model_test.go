package server

import "testing"

func TestResolveSessionModelUsesSessionChoiceAndConfigFallback(t *testing.T) {
	if got := resolveSessionModel("config/model", "session/model"); got != "session/model" {
		t.Fatalf("stored session model = %q", got)
	}
	if got := resolveSessionModel("config/model", "  "); got != "config/model" {
		t.Fatalf("config fallback = %q", got)
	}
}
