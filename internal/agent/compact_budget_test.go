package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

func largeHistory(count int) []provider.Message {
	out := make([]provider.Message, 0, count)
	for i := 0; i < count; i++ {
		role := provider.RoleAssistant
		if i%2 == 0 {
			role = provider.RoleUser
		}
		out = append(out, provider.Message{
			Role:    role,
			Content: fmt.Sprintf("message %d %s", i, strings.Repeat("detail ", 400)),
		})
	}
	return out
}

func TestCompactTokenBudgetTriggers(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{
		text("summary of earlier conversation"),
		text("done"),
	}}
	a := New(fake, "unknown-model", "", nil, nil)
	a.SetHistory(largeHistory(20))
	a.SetCompactBudget(0.75, 4000)

	if _, err := a.Run(context.Background(), "continue"); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 2 {
		t.Fatalf("calls = %d, want summary + reply", fake.calls)
	}
	found := false
	for _, m := range a.History() {
		if strings.HasPrefix(m.Content, "[summary of earlier conversation]") {
			found = true
		}
	}
	if !found {
		t.Fatalf("history was not replaced by a summary: %d messages", len(a.History()))
	}
}

func TestCompactTokenBudgetStaysBelowThreshold(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("done")}}
	a := New(fake, "unknown-model", "", nil, nil)
	a.SetHistory(largeHistory(20))
	a.SetCompactBudget(0.75, 200000)

	if _, err := a.Run(context.Background(), "continue"); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 {
		t.Fatalf("calls = %d, want no compaction call", fake.calls)
	}
	for _, m := range a.History() {
		if strings.HasPrefix(m.Content, "[summary of earlier conversation]") {
			t.Fatal("history was compacted below the token threshold")
		}
	}
}

func TestCompactTokenBudgetSummaryFailureKeepsHistory(t *testing.T) {
	fake := &fakeCompleter{err: errors.New("provider down")}
	a := New(fake, "unknown-model", "", nil, nil)
	seed := largeHistory(20)
	a.SetHistory(seed)
	a.SetCompactBudget(0.75, 1000)

	if err := a.compact(context.Background()); err != nil {
		t.Fatalf("best-effort compaction returned %v", err)
	}
	if len(a.History()) != len(seed) {
		t.Fatalf("history length = %d, want %d", len(a.History()), len(seed))
	}
	if !a.UsageUnknown() {
		t.Fatal("failed summarization must mark usage unknown")
	}
}

func TestCompactBudgetAcceptsPercentage(t *testing.T) {
	a := New(&fakeCompleter{}, "m", "", nil, nil)
	a.SetCompactBudget(75, 1000)
	if a.compactPct != 0.75 || a.compactWindow != 1000 {
		t.Fatalf("pct = %v window = %d", a.compactPct, a.compactWindow)
	}
}

type toolSequenceCompleter struct {
	toolCalls int
	summaries int
	maxTokens int
}

func (c *toolSequenceCompleter) Chat(_ context.Context, _ string, messages []provider.Message, _ []provider.Tool) (*provider.ChatResponse, error) {
	tokens := estimateMessagesTokens(messages)
	if tokens > c.maxTokens {
		c.maxTokens = tokens
	}
	if len(messages) > 0 && strings.HasPrefix(messages[0].Content, "Summarize the conversation below") {
		c.summaries++
		response := text("summary: preserve task goal and completed tool results")
		return &response, nil
	}
	c.toolCalls++
	if c.toolCalls <= 32 {
		response := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role:      provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: fmt.Sprintf("tool-%d", c.toolCalls), Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
		}}}}
		return &response, nil
	}
	response := text("done")
	return &response, nil
}

func TestCompactTokenBudgetDuringToolHeavyTurn(t *testing.T) {
	client := &toolSequenceCompleter{}
	toolImpl := &fakeTool{out: strings.Repeat("result detail ", 35)}
	a := New(client, "unknown-model", "", tool.NewRegistry(toolImpl), approval.Auto{})
	a.SetMaxSteps(40)
	a.SetCompactBudget(0.5, 800)
	if reply, err := a.Run(context.Background(), "complete the multi-step task"); err != nil || reply != "done" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if client.summaries == 0 {
		t.Fatal("the live tool transcript was not compacted before the next provider request")
	}
	if client.maxTokens > 400 {
		t.Fatalf("provider request reached %d estimated tokens; want it below the 400-token threshold", client.maxTokens)
	}
	toolResults := 0
	for _, message := range a.NewMessages() {
		if message.Role == provider.RoleTool {
			toolResults++
		}
	}
	if toolResults != 32 {
		t.Fatalf("new message history retained %d tool results, want all 32", toolResults)
	}
}
