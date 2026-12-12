package provider

import (
	"strings"
	"testing"
)

func TestNormalizeFinishReason(t *testing.T) {
	cases := map[string]string{
		"length":         "truncated",
		"max_tokens":     "truncated",
		"MAX_TOKENS":     "truncated",
		"content_filter": "filtered",
		"SAFETY":         "filtered",
		"RECITATION":     "filtered",
		"refusal":        "filtered",
		"stop":           "",
		"tool_calls":     "",
		"end_turn":       "",
		"":               "",
	}
	for raw, want := range cases {
		if got := NormalizeFinishReason(raw); got != want {
			t.Errorf("NormalizeFinishReason(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestMessageMetaIsNeverMarshaledForProviders(t *testing.T) {
	m := Message{
		Role:    RoleAssistant,
		Content: "hi",
		Meta:    &MessageMeta{FinishReason: "length", Uncertain: []UncertainReason{{Code: "truncated"}}},
	}
	b, err := m.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if strings.Contains(got, "meta") || strings.Contains(got, "finish_reason") || strings.Contains(got, "uncertain") {
		t.Fatalf("Meta leaked into provider JSON: %s", got)
	}
}
