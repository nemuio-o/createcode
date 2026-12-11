package agent

import (
	"unicode/utf8"

	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/provider"
)

const defaultCompactPct = 0.75

// SetCompactBudget enables token-usage compaction alongside the message-count
// limit. pct is the share of the model window that triggers compaction; values
// above 1 are treated as a percentage (75 == 0.75). A window of 0 uses the
// model-aware default. pct <= 0 disables the token rule.
func (a *Agent) SetCompactBudget(pct float64, window int) {
	if pct > 1 && pct <= 100 {
		pct /= 100
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	a.compactPct = pct
	if window > 0 {
		a.compactWindow = window
	}
}

func (a *Agent) contextWindow() int {
	if a.compactWindow > 0 {
		return a.compactWindow
	}
	if w := model.ContextWindow(a.model); w > 0 {
		return w
	}
	return model.DefaultContextWindow
}

func estimateMessageTokens(m provider.Message) int {
	tokens := 4
	tokens += estimateTextTokens(m.Content)
	if len(m.Parts) > 0 {
		tokens = 4
		for _, p := range m.Parts {
			switch p.Type {
			case provider.PartText:
				tokens += estimateTextTokens(p.Text)
			case provider.PartImageURL, provider.PartImageBase64:
				tokens += 1000
			}
		}
	}
	for _, tc := range m.ToolCalls {
		tokens += 8 + estimateTextTokens(tc.Function.Name) + estimateTextTokens(tc.Function.Arguments)
	}
	return tokens
}

func estimateMessagesTokens(messages []provider.Message) int {
	total := 0
	for _, m := range messages {
		total += estimateMessageTokens(m)
	}
	return total
}

func estimateTextTokens(text string) int {
	if text == "" {
		return 0
	}
	runes := utf8.RuneCountInString(text)
	return (runes + 3) / 4
}
