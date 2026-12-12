package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

func responseWithFinish(content, finish string) provider.ChatResponse {
	return provider.ChatResponse{Choices: []provider.Choice{{
		Message:      provider.Message{Role: provider.RoleAssistant, Content: content},
		FinishReason: finish,
	}}}
}

func metaFor(messages []provider.Message, content string) *provider.MessageMeta {
	for _, m := range messages {
		if m.Role == provider.RoleAssistant && m.Content == content {
			return m.Meta
		}
	}
	return nil
}

func TestAssistantMetaTruncated(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{responseWithFinish("partial", "length")}}
	a := New(fake, "m", "", nil, nil)
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	meta := metaFor(a.NewMessages(), "partial")
	if meta == nil || meta.FinishReason != "length" {
		t.Fatalf("meta = %+v, want finish_reason length", meta)
	}
	if len(meta.Uncertain) != 1 || meta.Uncertain[0].Code != "truncated" {
		t.Fatalf("uncertain = %+v, want [truncated]", meta.Uncertain)
	}
}

func TestAssistantMetaFiltered(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{responseWithFinish("blocked", "content_filter")}}
	a := New(fake, "m", "", nil, nil)
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	meta := metaFor(a.NewMessages(), "blocked")
	if meta == nil || len(meta.Uncertain) != 1 || meta.Uncertain[0].Code != "filtered" {
		t.Fatalf("meta = %+v, want [filtered]", meta)
	}
}

func TestAssistantMetaNilWhenNothingToRecord(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{responseWithFinish("plain", "")}}
	a := New(fake, "m", "", nil, nil)
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if meta := metaFor(a.NewMessages(), "plain"); meta != nil {
		t.Fatalf("meta = %+v, want nil", meta)
	}
}

type failingExitTool struct{}

func (f *failingExitTool) Name() string                { return "echo" }
func (f *failingExitTool) Description() string         { return "fails" }
func (f *failingExitTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (f *failingExitTool) RequiresApproval() bool      { return false }
func (f *failingExitTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	return tool.Result{Output: "boom", IsError: true, ExitCode: 2}, nil
}

func TestToolResultMetaAndToolFailedAnswer(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "call-1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, responseWithFinish("after failure", "")}}
	a := New(fake, "m", "", tool.NewRegistry(&failingExitTool{}), approval.Auto{})
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	var toolMeta *provider.MessageMeta
	for _, m := range a.NewMessages() {
		if m.Role == provider.RoleTool {
			toolMeta = m.Meta
		}
	}
	if toolMeta == nil || !toolMeta.IsError || toolMeta.ExitCode == nil || *toolMeta.ExitCode != 2 {
		t.Fatalf("tool meta = %+v, want is_error exit_code 2", toolMeta)
	}
	meta := metaFor(a.NewMessages(), "after failure")
	if meta == nil || len(meta.Uncertain) != 1 || meta.Uncertain[0].Code != "tool_failed" {
		t.Fatalf("assistant meta = %+v, want [tool_failed]", meta)
	}
}

func TestToolResultMetaNilForSuccess(t *testing.T) {
	if meta := toolResultMeta(tool.Result{Output: "ok"}); meta != nil {
		t.Fatalf("meta = %+v, want nil for a successful tool", meta)
	}
}
