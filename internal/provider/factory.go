package provider

import (
	"context"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

type Completer interface {
	Chat(ctx context.Context, model string, messages []Message, tools []Tool) (*ChatResponse, error)
}

func ForModel(baseURL, apiKey, model string) Completer {
	return ForModelWithKeys(baseURL, envKeys(apiKey), model)
}

func ForModelWithKeys(baseURL string, keys []string, model string) Completer {
	name := strings.ToLower(model)
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	_, custom := config.CustomProviderForURL(baseURL)
	protocol := config.ProtocolForBaseURL(baseURL)
	switch protocol {
	case "anthropic":
		if custom {
			return NewAnthropicWithKeys(baseURL, keys)
		}
		return NewAnthropicWithKeys(providerBaseURL(baseURL, "CREATECODE_ANTHROPIC_BASE_URL", defaultAnthropicBaseURL), keys)
	case "gemini":
		return NewGeminiWithKeys(providerBaseURL(baseURL, "CREATECODE_GEMINI_BASE_URL", defaultGeminiBaseURL), keys)
	case "openai":
		if !custom {
			if strings.HasPrefix(name, "claude") && strings.TrimSpace(os.Getenv("CREATECODE_ANTHROPIC_BASE_URL")) != "" {
				return NewAnthropicWithKeys(providerBaseURL(baseURL, "CREATECODE_ANTHROPIC_BASE_URL", defaultAnthropicBaseURL), keys)
			}
			if strings.HasPrefix(name, "gemini") && strings.TrimSpace(os.Getenv("CREATECODE_GEMINI_BASE_URL")) != "" {
				return NewGeminiWithKeys(providerBaseURL(baseURL, "CREATECODE_GEMINI_BASE_URL", defaultGeminiBaseURL), keys)
			}
		}
		return NewWithKeys(baseURL, keys)
	default:
		switch {
		case strings.HasPrefix(name, "claude"):
			return NewAnthropicWithKeys(providerBaseURL(baseURL, "CREATECODE_ANTHROPIC_BASE_URL", defaultAnthropicBaseURL), keys)
		case strings.HasPrefix(name, "gemini"):
			return NewGeminiWithKeys(providerBaseURL(baseURL, "CREATECODE_GEMINI_BASE_URL", defaultGeminiBaseURL), keys)
		default:
			return NewWithKeys(baseURL, keys)
		}
	}
}

func providerBaseURL(configured, envKey, fallback string) string {
	if override := strings.TrimSpace(os.Getenv(envKey)); override != "" {
		return strings.TrimRight(override, "/")
	}
	if configured = strings.TrimSpace(configured); configured != "" {
		return strings.TrimRight(configured, "/")
	}
	return fallback
}
