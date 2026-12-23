package model

import "strings"

const DefaultContextWindow = 96000

func ContextWindow(nameOrID string) int {
	window, _ := KnownContextWindow(nameOrID)
	return window
}

// KnownContextWindow also reports whether the size belongs to this model, or is
// only DefaultContextWindow because the model is not known.
func KnownContextWindow(nameOrID string) (int, bool) {
	id := stripProviderPrefix(nameOrID)
	if learned, ok := learnedModel(id); ok && learned.ContextWindow > 0 {
		return learned.ContextWindow, true
	}
	name := strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	switch {
	case strings.Contains(name, "claude"):
		return 200000, true
	case strings.Contains(name, "gemini"):
		return 1000000, true
	case strings.Contains(name, "deepseek"):
		return 128000, true
	case strings.HasPrefix(name, "qwen"):
		return 262144, true
	case strings.Contains(name, "glm"):
		return 200000, true
	case strings.HasPrefix(name, "gpt-") || strings.HasPrefix(name, "gpt"):
		return 400000, true
	case strings.Contains(name, "grok"):
		return 256000, true
	case strings.Contains(name, "kimi"):
		return 256000, true
	case strings.Contains(name, "minimax"):
		return 1000000, true
	case strings.Contains(name, "mimo"):
		return 128000, true
	default:
		return DefaultContextWindow, false
	}
}
