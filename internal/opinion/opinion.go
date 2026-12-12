package opinion

import (
	"context"

	"github.com/nemuio-o/createcode/internal/provider"
)

type Result struct {
	Model   string `json:"model"`
	Content string `json:"content"`
	Error   string `json:"error,omitempty"`
}

func Ask(ctx context.Context, c *provider.Client, models []string, prompt, system string) []Result {
	out := make([]Result, 0, len(models))
	for _, m := range models {
		msgs := make([]provider.Message, 0, 2)
		if system != "" {
			msgs = append(msgs, provider.Message{Role: provider.RoleSystem, Content: system})
		}
		msgs = append(msgs, provider.Message{Role: provider.RoleUser, Content: prompt})
		resp, err := c.Chat(ctx, m, msgs, nil)
		if err != nil {
			out = append(out, Result{Model: m, Error: err.Error()})
			continue
		}
		content := ""
		if len(resp.Choices) > 0 {
			content = resp.Choices[0].Message.Content
		}
		out = append(out, Result{Model: m, Content: content})
	}
	return out
}
