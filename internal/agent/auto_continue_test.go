package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

// TestIdleAutoContinueSkipsCompletionMarker covers (a): a reply that declares
// completion is never nudged.
func TestIdleAutoContinueSkipsCompletionMarker(t *testing.T) {
	for _, reply := range []string{"DONE: all tests pass", "完了しました", "done."} {
		t.Run(reply, func(t *testing.T) {
			fake := &fakeCompleter{responses: []provider.ChatResponse{text(reply)}}
			a := New(fake, "m", "", nil, nil)
			a.SetAutoContinueNudge(true, 3)
			got, err := a.Run(context.Background(), "finish")
			if err != nil || got != reply {
				t.Fatalf("reply=%q err=%v", got, err)
			}
			if fake.calls != 1 {
				t.Fatalf("provider calls = %d, want 1", fake.calls)
			}
			if events := a.NudgeEvents(); len(events) != 0 {
				t.Fatalf("nudge events = %+v, want none", events)
			}
			if a.StopReason() != "done" {
				t.Fatalf("stop reason = %q, want done", a.StopReason())
			}
		})
	}
}

// TestIdleAutoContinueNudgesOnce covers (b): a text-only stop without a
// completion marker injects exactly one nudge prompt, then stops when the
// model declares completion.
func TestIdleAutoContinueNudgesOnce(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("still working"), text("DONE")}}
	a := New(fake, "m", "", nil, nil)
	a.SetAutoContinueNudge(true, 3)
	got, err := a.Run(context.Background(), "finish the task")
	if err != nil || got != "DONE" {
		t.Fatalf("reply=%q err=%v", got, err)
	}
	if fake.calls != 2 {
		t.Fatalf("provider calls = %d, want 2", fake.calls)
	}
	events := a.NudgeEvents()
	if len(events) != 1 || events[0].Action != NudgeInjected || events[0].Count != 1 || events[0].Max != 3 {
		t.Fatalf("nudge events = %+v", events)
	}
	msgs := a.NewMessages()
	if len(msgs) != 4 || msgs[2].Role != provider.RoleUser || msgs[2].Content != IdleNudgePrompt {
		t.Fatalf("new messages = %+v", msgs)
	}
}

// TestIdleAutoContinueStopsAtLimit covers (c): the nudge budget is bounded and
// the stop is reported through the stop reason and an event.
func TestIdleAutoContinueStopsAtLimit(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("one"), text("two"), text("three"), text("four")}}
	a := New(fake, "m", "", nil, nil)
	a.SetAutoContinueNudge(true, 3)
	got, err := a.Run(context.Background(), "keep going")
	if err != nil || got != "four" {
		t.Fatalf("reply=%q err=%v", got, err)
	}
	if fake.calls != 4 {
		t.Fatalf("provider calls = %d, want 4 (initial + 3 nudged turns)", fake.calls)
	}
	events := a.NudgeEvents()
	if len(events) != 4 {
		t.Fatalf("nudge events = %+v", events)
	}
	for i := 0; i < 3; i++ {
		if events[i].Action != NudgeInjected || events[i].Count != i+1 {
			t.Fatalf("event[%d] = %+v", i, events[i])
		}
	}
	if last := events[3]; last.Action != NudgeStopped || last.Count != 3 || last.Max != 3 {
		t.Fatalf("stop event = %+v", last)
	}
	if !a.NudgeLimitReached() || a.StopReason() != StopNudgeLimit {
		t.Fatalf("limit=%t stop=%q", a.NudgeLimitReached(), a.StopReason())
	}
}

// TestIdleAutoContinueSkipsErrors covers (d): a failed run is never nudged.
func TestIdleAutoContinueSkipsErrors(t *testing.T) {
	sentinel := errors.New("provider down")
	fake := &fakeCompleter{err: sentinel}
	a := New(fake, "m", "", nil, nil)
	a.SetAutoContinueNudge(true, 3)
	if _, err := a.Run(context.Background(), "go"); !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want provider error", err)
	}
	if fake.calls != 0 {
		t.Fatalf("provider calls = %d, want 0", fake.calls)
	}
	if events := a.NudgeEvents(); len(events) != 0 {
		t.Fatalf("nudge events = %+v, want none", events)
	}
}

// TestIdleAutoContinueDefaultsOff covers (e): without explicit enablement the
// loop returns on the first text-only turn.
func TestIdleAutoContinueDefaultsOff(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("still working")}}
	a := New(fake, "m", "", nil, nil)
	got, err := a.Run(context.Background(), "go")
	if err != nil || got != "still working" {
		t.Fatalf("reply=%q err=%v", got, err)
	}
	if fake.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", fake.calls)
	}
	if events := a.NudgeEvents(); len(events) != 0 || a.NudgeLimitReached() {
		t.Fatalf("nudge events = %+v limit=%t", events, a.NudgeLimitReached())
	}
}

// TestIdleAutoContinueSkipsQuestion covers the question-wait case: asking the
// user is a deliberate stop, not an idle one.
func TestIdleAutoContinueSkipsQuestion(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("Which file should I edit?")}}
	a := New(fake, "m", "", nil, nil)
	a.SetAutoContinueNudge(true, 3)
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 || len(a.NudgeEvents()) != 0 {
		t.Fatalf("calls=%d events=%+v", fake.calls, a.NudgeEvents())
	}
}

// TestIdleAutoContinueToolProgressResetsConsecutiveCount ensures a tool call
// between text stops starts a fresh nudge run instead of exhausting the limit.
func TestIdleAutoContinueToolProgressResetsConsecutiveCount(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{
		toolCall, text("step one"), toolCall, text("step two"), text("DONE"),
	}}
	a := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "x"}), nil)
	a.SetAutoContinueNudge(true, 1)
	if got, err := a.Run(context.Background(), "go"); err != nil || got != "DONE" {
		t.Fatalf("reply=%q err=%v", got, err)
	}
	events := a.NudgeEvents()
	if len(events) != 2 || events[0].Count != 1 || events[1].Count != 1 {
		t.Fatalf("nudge events = %+v", events)
	}
	if a.NudgeLimitReached() {
		t.Fatal("limit must not be reached when tool calls reset the run")
	}
	if !strings.HasPrefix(fake.lastMsgs[len(fake.lastMsgs)-1].Content, HarnessPrefix) {
		t.Fatalf("last nudge message = %+v", fake.lastMsgs)
	}
}

func nudgeContents(msgs []provider.Message) []string {
	var out []string
	for _, m := range msgs {
		if m.Role == provider.RoleUser && strings.HasPrefix(m.Content, HarnessPrefix) {
			out = append(out, m.Content)
		}
	}
	return out
}

func TestContinuationNudgeIncludesGoalAndRemainingStep(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("working"), text("DONE")}}
	a := New(fake, "m", "", nil, nil)
	a.SetGoal("ship the fix")
	a.SetNextStep(func() string { return "write the regression test" })
	a.SetAutoContinueNudge(true, 3)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	nudges := nudgeContents(a.NewMessages())
	if len(nudges) != 1 {
		t.Fatalf("nudges = %+v, want 1", nudges)
	}
	want := HarnessPrefix + " Continue working toward the current goal.\nGoal: ship the fix\nRemaining steps: write the regression test"
	if nudges[0] != want {
		t.Fatalf("nudge = %q, want %q", nudges[0], want)
	}
}

func TestContinuationNudgeWithoutGoalIsGoalLess(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("working"), text("DONE")}}
	a := New(fake, "m", "", nil, nil)
	a.SetNextStep(func() string { return "ignored without a goal" })
	a.SetAutoContinueNudge(true, 3)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	nudges := nudgeContents(a.NewMessages())
	if len(nudges) != 1 || nudges[0] != IdleNudgePrompt {
		t.Fatalf("nudges = %+v, want the goal-less harness prompt", nudges)
	}
}

func TestContinuationNudgeTruncatesGoalTo500Runes(t *testing.T) {
	goal := strings.Repeat("\u3042", 600)
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("working"), text("DONE")}}
	a := New(fake, "m", "", nil, nil)
	a.SetGoal(goal)
	a.SetAutoContinueNudge(true, 3)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	nudges := nudgeContents(a.NewMessages())
	if len(nudges) != 1 {
		t.Fatalf("nudges = %+v", nudges)
	}
	const prefix = HarnessPrefix + " Continue working toward the current goal.\nGoal: "
	got := strings.TrimPrefix(nudges[0], prefix)
	if len([]rune(got)) != 500 || got != strings.Repeat("\u3042", 500) {
		t.Fatalf("goal runes = %d, want 500", len([]rune(got)))
	}
}

func TestContinuationNudgeOmitsUnknownRemainingStep(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("working"), text("DONE")}}
	a := New(fake, "m", "", nil, nil)
	a.SetGoal("ship it")
	a.SetNextStep(func() string { return "  " })
	a.SetAutoContinueNudge(true, 3)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	nudges := nudgeContents(a.NewMessages())
	if len(nudges) != 1 || strings.Contains(nudges[0], "Remaining steps:") {
		t.Fatalf("nudges = %+v, want no remaining-steps line", nudges)
	}
}

func TestConsecutiveNudgesAreNotIdentical(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("one"), text("two"), text("DONE")}}
	a := New(fake, "m", "", nil, nil)
	a.SetGoal("ship it")
	a.SetAutoContinueNudge(true, 3)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	nudges := nudgeContents(a.NewMessages())
	if len(nudges) != 2 {
		t.Fatalf("nudges = %+v, want 2", nudges)
	}
	if nudges[0] == nudges[1] {
		t.Fatalf("consecutive nudges are identical: %q", nudges[0])
	}
	if !strings.Contains(nudges[1], "Progress since the previous nudge:") {
		t.Fatalf("second nudge has no progress line: %q", nudges[1])
	}
}

func TestConsecutiveNudgeSummarizesLatestToolResult(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{
		toolCall, text("step one"), toolCall, text("step two"), text("DONE"),
	}}
	a := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "wrote internal/agent/agent.go"}), nil)
	a.SetGoal("ship it")
	a.SetAutoContinueNudge(true, 2)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	nudges := nudgeContents(a.NewMessages())
	if len(nudges) != 2 {
		t.Fatalf("nudges = %+v, want 2", nudges)
	}
	if !strings.Contains(nudges[1], "Progress since the previous nudge: wrote internal/agent/agent.go") {
		t.Fatalf("second nudge does not summarize the latest tool result: %q", nudges[1])
	}
}

func TestGoalAutoContinueUsesHarnessContext(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("not done"), text("done")}}
	a := New(fake, "m", "", nil, nil)
	checks := 0
	a.SetGoal("ship the feature")
	a.SetNextStep(func() string { return "run go test ./..." })
	a.SetAutoContinue(2, "legacy text must not be injected", func(context.Context) bool {
		checks++
		return checks == 2
	})
	if got, err := a.Run(context.Background(), "go"); err != nil || got != "done" {
		t.Fatalf("reply=%q err=%v", got, err)
	}
	msgs := a.NewMessages()
	if len(msgs) != 4 {
		t.Fatalf("messages = %+v", msgs)
	}
	want := HarnessPrefix + " Continue working toward the current goal.\nGoal: ship the feature\nRemaining steps: run go test ./..."
	if msgs[2].Role != provider.RoleUser || msgs[2].Content != want {
		t.Fatalf("continuation = %q, want %q", msgs[2].Content, want)
	}
}
