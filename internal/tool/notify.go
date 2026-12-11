package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nemuio-o/createcode/internal/notify"
)

// NotifyTool posts a message to the configured chat webhook
// (<workspace>/.createcode/notify.json).
type NotifyTool struct{ WS *Workspace }

func (NotifyTool) Name() string { return "notify" }
func (NotifyTool) Description() string {
	return "Post a message to the chat webhook in .createcode/notify.json: {text, url?}. Sends externally, so it requires approval."
}
func (NotifyTool) RequiresApproval() bool { return true }
func (NotifyTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"},"url":{"type":"string"}},"required":["text"]}`)
}

func (t NotifyTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Text string `json:"text"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	webhook := strings.TrimSpace(a.URL)
	if webhook == "" {
		webhook = notify.Load(t.WS.Root).Webhook
	}
	if strings.TrimSpace(webhook) == "" {
		return Result{}, fmt.Errorf("no webhook configured (set .createcode/notify.json or pass url)")
	}
	if err := notify.Slack(ctx, webhook, a.Text); err != nil {
		return Result{}, err
	}
	return Result{Title: "notify", Output: "sent"}, nil
}
