package model

import "strings"

const DefaultContextWindow = 96000

func ContextWindow(nameOrID string) int {
	id := stripProviderPrefix(nameOrID)
	if learned, ok := learnedModel(id); ok && learned.ContextWindow > 0 {
		return learned.ContextWindow
	}
	name := strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	switch {
	case strings.Contains(name, "claude"):
		return 200000
	case strings.Contains(name, "gemini"):
		return 1000000
	case strings.Contains(name, "deepseek"):
		return 128000
	case strings.HasPrefix(name, "qwen"):
		return 262144
	case strings.Contains(name, "glm"):
		return 200000
	case strings.HasPrefix(name, "gpt-") || strings.HasPrefix(name, "gpt"):
		return 400000
	case strings.Contains(name, "grok"):
		return 256000
	case strings.Contains(name, "kimi"):
		return 256000
	case strings.Contains(name, "minimax"):
		return 1000000
	case strings.Contains(name, "mimo"):
		return 128000
	default:
		return DefaultContextWindow
	}
}
