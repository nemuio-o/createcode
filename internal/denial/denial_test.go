package denial

import (
	"strings"
	"testing"
)

func TestTextExplainsWhyAndNext(t *testing.T) {
	for _, r := range []Reason{Policy, User, Sandbox, Scope, Unavailable, Unconfigured} {
		text := Text("bash", r)
		if !strings.HasPrefix(text, "denied: tool \"bash\"") {
			t.Errorf("%s: %q should start with a denial", r, text)
		}
		if !strings.Contains(text, "because") {
			t.Errorf("%s: %q should state a reason", r, text)
		}
		if !strings.Contains(text, "Next:") {
			t.Errorf("%s: %q should suggest the next step", r, text)
		}
		if strings.Contains(text, "Another reason") {
			t.Errorf("%s: %q leaked a placeholder", r, text)
		}
	}
}

func TestTextWithoutToolName(t *testing.T) {
	text := Text("  ", Policy)
	if !strings.HasPrefix(text, "denied: this call") {
		t.Fatalf("text = %q", text)
	}
}

func TestDetailAppendsContext(t *testing.T) {
	text := Detail("background_jobs", Policy, `command "rm -rf /"`)
	if !strings.Contains(text, `Context: command "rm -rf /"`) {
		t.Fatalf("text = %q", text)
	}
	if Detail("background_jobs", Policy, "  ") != Text("background_jobs", Policy) {
		t.Fatal("empty detail should not change the text")
	}
}

func TestReasonsAreDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range []Reason{Policy, User, Sandbox, Scope, Unavailable, Unconfigured} {
		text := Text("tool", r)
		if seen[text] {
			t.Fatalf("reason %s produced a duplicate message", r)
		}
		seen[text] = true
	}
}
