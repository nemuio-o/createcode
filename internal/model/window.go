package model

import "strings"

// DefaultContextWindow is used when the model window is unknown.
const DefaultContextWindow = 96000

// ContextWindow returns the approximate context window for a model. The values
// are conservative defaults for families the catalog knows; unknown models use
// DefaultContextWindow.
func ContextWindow(nameOrID string) int {
	name := strings.ToLower(strings.TrimSpace(nameOrID))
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
