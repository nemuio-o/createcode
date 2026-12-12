package provider

import "testing"

func TestForModelSelectsByPrefix(t *testing.T) {
	cases := []struct {
		model string
		check func(Completer) bool
		name  string
	}{
		{"claude-sonnet-4", func(c Completer) bool { _, ok := c.(*AnthropicClient); return ok }, "anthropic"},
		{"Claude-3-7", func(c Completer) bool { _, ok := c.(*AnthropicClient); return ok }, "anthropic"},
		{"anthropic/claude-sonnet-4", func(c Completer) bool { _, ok := c.(*AnthropicClient); return ok }, "anthropic"},
		{"gemini-2.5-pro", func(c Completer) bool { _, ok := c.(*GeminiClient); return ok }, "gemini"},
		{"google/gemini-2.0-flash", func(c Completer) bool { _, ok := c.(*GeminiClient); return ok }, "gemini"},
		{"gpt-4o", func(c Completer) bool { _, ok := c.(*Client); return ok }, "openai"},
		{"openrouter/qwen", func(c Completer) bool { _, ok := c.(*Client); return ok }, "openai"},
	}
	for _, tc := range cases {
		if c := ForModel("https://openai.example", "key", tc.model); !tc.check(c) {
			t.Errorf("%s: got %T", tc.model, c)
		}
	}
}

func TestForModelNativeBaseURLs(t *testing.T) {
	t.Setenv("CREATECODE_ANTHROPIC_BASE_URL", "")
	t.Setenv("CREATECODE_GEMINI_BASE_URL", "")

	ac, ok := ForModel("", "key", "claude-sonnet-4").(*AnthropicClient)
	if !ok {
		t.Fatal("want AnthropicClient")
	}
	if ac.BaseURL != defaultAnthropicBaseURL || ac.APIKey != "key" {
		t.Fatalf("anthropic = %+v", ac)
	}

	gc, ok := ForModel("", "key", "gemini-2.5-pro").(*GeminiClient)
	if !ok {
		t.Fatal("want GeminiClient")
	}
	if gc.BaseURL != defaultGeminiBaseURL || gc.APIKey != "key" {
		t.Fatalf("gemini = %+v", gc)
	}

	oc, ok := ForModel("https://openai.example", "key", "gpt-4o").(*Client)
	if !ok || oc.BaseURL != "https://openai.example" || oc.APIKey != "key" {
		t.Fatalf("openai = %+v", oc)
	}
}

func TestForModelUsesConfiguredNativeBaseURL(t *testing.T) {
	t.Setenv("CREATECODE_ANTHROPIC_BASE_URL", "")
	t.Setenv("CREATECODE_GEMINI_BASE_URL", "")

	ac := ForModel("https://custom.example/anthropic/", "key", "claude-sonnet-5").(*AnthropicClient)
	if ac.BaseURL != "https://custom.example/anthropic" {
		t.Fatalf("anthropic base = %q", ac.BaseURL)
	}
	gc := ForModel("https://custom.example/gemini/", "key", "gemini-3.8-flash").(*GeminiClient)
	if gc.BaseURL != "https://custom.example/gemini" {
		t.Fatalf("gemini base = %q", gc.BaseURL)
	}
}

func TestForModelBaseURLOverrides(t *testing.T) {
	t.Setenv("CREATECODE_ANTHROPIC_BASE_URL", "https://proxy.example/anthropic/")
	t.Setenv("CREATECODE_GEMINI_BASE_URL", "https://proxy.example/gemini/")

	ac := ForModel("https://configured.example", "key", "claude-sonnet-4").(*AnthropicClient)
	if ac.BaseURL != "https://proxy.example/anthropic" {
		t.Fatalf("anthropic base = %q", ac.BaseURL)
	}
	gc := ForModel("https://configured.example", "key", "gemini-2.5-pro").(*GeminiClient)
	if gc.BaseURL != "https://proxy.example/gemini" {
		t.Fatalf("gemini base = %q", gc.BaseURL)
	}
}
