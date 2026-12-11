package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/parallel"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/tool"
	_ "modernc.org/sqlite"
)

type fakeCompleter struct {
	responses   []provider.ChatResponse
	err         error
	calls       int
	invocations int
	onCall      func()
	lastTools   []provider.Tool
	lastMsgs    []provider.Message
}

type compactionEvalCompleter struct {
	calls       int
	compactions int
	input       int
	output      int
}

func (c *compactionEvalCompleter) Chat(_ context.Context, _ string, messages []provider.Message, _ []provider.Tool) (*provider.ChatResponse, error) {
	c.calls++
	input := 0
	for _, message := range messages {
		input += 1 + len(strings.Fields(message.Content)) + len(message.ToolCalls)*3
	}
	c.input += input
	c.output += 2
	content := "done"
	if len(messages) > 0 && strings.HasPrefix(messages[0].Content, "Summarize the conversation below") {
		c.compactions++
		content = "preserve the known facts"
	}
	response := provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: content}}},
		Usage:   provider.Usage{PromptTokens: input, CompletionTokens: 2, TotalTokens: input + 2},
	}
	return &response, nil
}

type factRecallCompleter struct{ preserve bool }

func (c factRecallCompleter) Chat(_ context.Context, _ string, messages []provider.Message, _ []provider.Tool) (*provider.ChatResponse, error) {
	content := "done"
	if len(messages) > 0 && strings.HasPrefix(messages[0].Content, "Summarize the conversation below") {
		if c.preserve {
			content = "DECISION: retain operation key op-42"
		} else {
			content = "summary without the old decision"
		}
	}
	response := provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: content}}},
		Usage:   provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7},
	}
	return &response, nil
}

func TestCompactionFactRecallOracleDetectsLoss(t *testing.T) {
	seed := []provider.Message{{Role: provider.RoleUser, Content: "DECISION: retain operation key op-42"}}
	for i := 0; i < 20; i++ {
		seed = append(seed,
			provider.Message{Role: provider.RoleUser, Content: fmt.Sprintf("follow-up %d", i)},
			provider.Message{Role: provider.RoleAssistant, Content: fmt.Sprintf("acknowledged %d", i)},
		)
	}
	evaluate := func(compact int, preserve bool) bool {
		agent := New(factRecallCompleter{preserve: preserve}, "fixed", "", nil, nil)
		agent.SetHistory(seed)
		if compact > 0 {
			agent.SetCompact(compact)
		}
		if got, err := agent.Run(context.Background(), "continue"); err != nil || got != "done" {
			t.Fatalf("compact=%d preserve=%t reply=%q err=%v", compact, preserve, got, err)
		}
		for _, message := range agent.History() {
			if strings.Contains(message.Content, "operation key op-42") {
				return true
			}
		}
		return false
	}
	plain := evaluate(0, false)
	compactPreserved := evaluate(15, true)
	compactLost := evaluate(15, false)
	if !plain || !compactPreserved || compactLost {
		t.Fatalf("fact recall oracle plain=%t compact_preserved=%t compact_lost=%t", plain, compactPreserved, compactLost)
	}
}

func TestCompactionEvaluationUsesKnownProxyMetrics(t *testing.T) {
	seed := make([]provider.Message, 0, 36)
	for i := 0; i < 18; i++ {
		seed = append(seed,
			provider.Message{Role: provider.RoleUser, Content: fmt.Sprintf("fact %d %s", i, strings.Repeat("detail ", 12))},
			provider.Message{Role: provider.RoleAssistant, Content: fmt.Sprintf("recorded fact %d %s", i, strings.Repeat("evidence ", 10))},
		)
	}
	runEval := func(compact int) (input, output, calls, summaries int, unknown bool) {
		completer := &compactionEvalCompleter{}
		agent := New(completer, "fixed", "", nil, nil)
		agent.SetHistory(seed)
		if compact > 0 {
			agent.SetCompact(compact)
		}
		for i := 0; i < 12; i++ {
			got, err := agent.Run(context.Background(), fmt.Sprintf("continue task %d", i))
			if err != nil || got != "done" {
				t.Fatalf("compact=%d run=%d reply=%q err=%v", compact, i, got, err)
			}
		}
		return completer.input, completer.output, completer.calls, completer.compactions, agent.UsageUnknown()
	}
	plainIn, plainOut, plainCalls, plainSummaries, plainUnknown := runEval(0)
	compactIn, compactOut, compactCalls, compactSummaries, compactUnknown := runEval(24)
	if plainUnknown || compactUnknown || plainCalls != 12 || compactCalls <= 12 || plainSummaries != 0 || compactSummaries == 0 {
		t.Fatalf("measurement invariants plain=(in:%d out:%d calls:%d summaries:%d unknown:%t) compact=(in:%d out:%d calls:%d summaries:%d unknown:%t)", plainIn, plainOut, plainCalls, plainSummaries, plainUnknown, compactIn, compactOut, compactCalls, compactSummaries, compactUnknown)
	}
	t.Logf("compaction_eval proxy_tokens plain=%d compact=%d delta=%d proxy_cost plain=%d compact=%d calls=%d/%d summaries=%d quality=done/ done", plainIn+plainOut, compactIn+compactOut, compactIn+compactOut-(plainIn+plainOut), plainIn+plainOut, compactIn+compactOut, plainCalls, compactCalls, compactSummaries)
}

func (f *fakeCompleter) Chat(_ context.Context, _ string, messages []provider.Message, tools []provider.Tool) (*provider.ChatResponse, error) {
	f.lastMsgs = messages
	f.lastTools = tools
	f.invocations++
	if f.onCall != nil {
		f.onCall()
	}
	if f.err != nil {
		return nil, f.err
	}
	r := f.responses[f.calls]
	f.calls++
	return &r, nil
}

func text(s string) provider.ChatResponse {
	return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: s}}}}
}

func TestRunReturnsReplyAndRecordsHistory(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("pong")}}
	a := New(fake, "m", "be terse", nil, nil)
	got, err := a.Run(context.Background(), "ping")
	if err != nil {
		t.Fatal(err)
	}
	if got != "pong" {
		t.Fatalf("reply = %q", got)
	}
	if len(fake.lastMsgs) != 2 || fake.lastMsgs[0].Role != provider.RoleSystem || fake.lastMsgs[1].Content != "ping" {
		t.Fatalf("messages = %+v", fake.lastMsgs)
	}
	if h := a.History(); len(h) != 2 || h[1].Content != "pong" {
		t.Fatalf("history = %+v", h)
	}
}

func TestRunAutoContinuesUntilDoneWithinOneLedgerRun(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("not done"), text("done")}}
	a := New(fake, "m", "", nil, nil)
	doneChecks := 0
	a.SetAutoContinue(2, "continue the task", func(context.Context) bool {
		doneChecks++
		return doneChecks == 2
	})
	got, err := a.Run(context.Background(), "start")
	if err != nil || got != "done" {
		t.Fatalf("reply=%q err=%v", got, err)
	}
	if fake.calls != 2 || a.Turns() != 2 || a.StopReason() != "done" {
		t.Fatalf("calls=%d turns=%d stop=%q", fake.calls, a.Turns(), a.StopReason())
	}
	if len(a.NewMessages()) != 4 || a.NewMessages()[2].Content != IdleNudgePrompt {
		t.Fatalf("new messages = %+v", a.NewMessages())
	}
}

func TestRunAutoContinueStopsAtMaxTurns(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("one"), text("two")}}
	a := New(fake, "m", "", nil, nil)
	a.SetAutoContinue(2, "continue", func(context.Context) bool { return false })
	got, err := a.Run(context.Background(), "start")
	if !errors.Is(err, ErrGoalIncomplete) || got != "two" || fake.calls != 2 || a.StopReason() != "max-turns" {
		t.Fatalf("reply=%q err=%v calls=%d stop=%q", got, err, fake.calls, a.StopReason())
	}
}

func TestRunRejectsEmptyPrompt(t *testing.T) {
	if _, err := New(&fakeCompleter{}, "m", "", nil, nil).Run(context.Background(), ""); err == nil {
		t.Fatal("expected an error for empty prompt")
	}
}

func TestRunPropagatesProviderError(t *testing.T) {
	sentinel := errors.New("boom")
	if _, err := New(&fakeCompleter{err: sentinel}, "m", "", nil, nil).Run(context.Background(), "hi"); !errors.Is(err, sentinel) {
		t.Fatalf("err = %v", err)
	}
}

type fakeTool struct {
	ran bool
	out string
}

func (f *fakeTool) Name() string                { return "echo" }
func (f *fakeTool) Description() string         { return "echo back" }
func (f *fakeTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (f *fakeTool) RequiresApproval() bool      { return false }
func (f *fakeTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	f.ran = true
	return tool.Result{Output: f.out}, nil
}

func TestRunExecutesToolCallsThenAnswers(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "call-1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	ft := &fakeTool{out: "tool-output"}
	a := New(fake, "m", "", tool.NewRegistry(ft), approval.Auto{})

	got, err := a.Run(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if got != "done" {
		t.Fatalf("reply = %q", got)
	}
	if !ft.ran {
		t.Fatal("tool was not executed")
	}
	if len(fake.lastTools) != 1 || fake.lastTools[0].Function.Name != "echo" {
		t.Fatalf("tool specs = %+v", fake.lastTools)
	}
	found := false
	for _, m := range fake.lastMsgs {
		if m.Role == provider.RoleTool && m.Content == "tool-output" && m.ToolCallID == "call-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tool result was not fed back: %+v", fake.lastMsgs)
	}
}

func TestRunSanitizesToolResultBeforeMessage(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "call-sanitize", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	ft := &fakeTool{out: "ok\x00\x1b[31mvalue"}
	a := New(fake, "m", "", tool.NewRegistry(ft), approval.Auto{})

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	var result string
	for _, m := range fake.lastMsgs {
		if m.Role == provider.RoleTool && m.ToolCallID == "call-sanitize" {
			result = m.Content
		}
	}
	if strings.ContainsRune(result, 0) || strings.ContainsRune(result, 0x1b) {
		t.Fatalf("raw control bytes reached the message: %q", result)
	}
	if !strings.Contains(result, "okvalue") || !strings.Contains(result, "[sanitized: ") {
		t.Fatalf("unexpected sanitized tool result: %q", result)
	}
	if ft.out != "ok\x00\x1b[31mvalue" {
		t.Fatal("the raw tool output was mutated")
	}
}

func TestRunUsesOwnedIntentAndOutcomeWithStore(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := ledger.AdmitRun(context.Background(), "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		ToolCalls: []provider.ToolCall{{ID: "call-owned", Type: "function", Function: provider.FunctionCall{Name: "write", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	writer := &trackedTool{}
	a := New(fake, "m", "", tool.NewRegistry(writer), approval.Auto{})
	a.SetLedger(ledger, "ses_1")
	a.SetAdoptRunID(runID)
	if got, err := a.Run(context.Background(), "go"); err != nil || got != "done" {
		t.Fatalf("run = %q err=%v", got, err)
	}
	if !writer.ran {
		t.Fatal("tracked tool was not executed")
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runID, 10)
	if err != nil || len(intents) != 1 || intents[0].Outcome != "success" {
		t.Fatalf("owned intent = %+v err=%v", intents, err)
	}
	r, err := ledger.GetRun(context.Background(), runID)
	if err != nil || r.Status != run.StatusCompleted || r.Response != "done" {
		t.Fatalf("owned run = %+v err=%v", r, err)
	}
}

type trackedTool struct{ ran bool }

func (t *trackedTool) Name() string                { return "write" }
func (t *trackedTool) Description() string         { return "write" }
func (t *trackedTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t *trackedTool) RequiresApproval() bool      { return true }
func (t *trackedTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	t.ran = true
	return tool.Result{Output: "ok"}, nil
}

type pendingApprovalApprover struct{ started chan struct{} }

func (a pendingApprovalApprover) Approve(ctx context.Context, _ string, _ json.RawMessage) (bool, error) {
	close(a.started)
	<-ctx.Done()
	return false, ctx.Err()
}

func TestCancelWhileApprovalPendingRecordsCancelledRunWithoutUnknownOutcome(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "approval-cancel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := ledger.AdmitRun(context.Background(), "ses_approval_cancel", "write once", "build", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	call := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		ToolCalls: []provider.ToolCall{{ID: "approval-cancel", Type: "function", Function: provider.FunctionCall{Name: "write", Arguments: "{}"}}},
	}}}}
	writer := &trackedTool{}
	started := make(chan struct{})
	a := New(&fakeCompleter{responses: []provider.ChatResponse{call}}, "m", "", tool.NewRegistry(writer), pendingApprovalApprover{started: started})
	a.SetLedger(ledger, "ses_approval_cancel")
	a.SetAdoptRunID(runID)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, runErr := a.Run(ctx, "write once")
		result <- runErr
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not enter the pending approval")
	}
	cancel()
	select {
	case runErr := <-result:
		if !errors.Is(runErr, context.Canceled) {
			t.Fatalf("Run error = %v, want context.Canceled", runErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after cancelling the pending approval")
	}
	if writer.ran {
		t.Fatal("tool ran after its pending approval was cancelled")
	}
	record, err := ledger.GetRun(context.Background(), runID)
	if err != nil || record.Status != run.StatusCancelled {
		t.Fatalf("Run = %+v err=%v, want cancelled", record, err)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runID, 10)
	if err != nil || len(intents) != 1 || intents[0].Outcome != "error" {
		t.Fatalf("tool intents = %+v err=%v, want one known non-executed intent", intents, err)
	}
}

type uncertainTool struct{ ran bool }

func (t *uncertainTool) Name() string                { return "remote" }
func (t *uncertainTool) Description() string         { return "remote side effect" }
func (t *uncertainTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t *uncertainTool) RequiresApproval() bool      { return true }
func (t *uncertainTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	t.ran = true
	return tool.Result{}, fmt.Errorf("%w: connection closed after request", tool.ErrOutcomeUnknown)
}

func TestRunMarksUnknownWhenToolTransportOutcomeIsUnknown(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := ledger.AdmitRun(context.Background(), "ses_unknown", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	call := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		ToolCalls: []provider.ToolCall{{ID: "remote-1", Type: "function", Function: provider.FunctionCall{Name: "remote", Arguments: "{}"}}},
	}}}}
	remote := &uncertainTool{}
	a := New(&fakeCompleter{responses: []provider.ChatResponse{call}}, "m", "", tool.NewRegistry(remote), approval.Auto{})
	a.SetLedger(ledger, "ses_unknown")
	a.SetAdoptRunID(runID)
	if _, err := a.Run(context.Background(), "send once"); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("run error = %v, want ErrOutcomeUnknown", err)
	}
	if !remote.ran {
		t.Fatal("remote tool was not executed")
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runID, 10)
	if err != nil || len(intents) != 1 || intents[0].Outcome != run.StatusInterrupted {
		t.Fatalf("unknown intent = %+v err=%v", intents, err)
	}
	record, err := ledger.GetRun(context.Background(), runID)
	if err != nil || record.Status != run.StatusInterrupted {
		t.Fatalf("unknown run = %+v err=%v", record, err)
	}
}

type unapprovedSideEffectTool struct{ ran bool }

func (t *unapprovedSideEffectTool) Name() string        { return "external" }
func (t *unapprovedSideEffectTool) Description() string { return "external side effect" }
func (t *unapprovedSideEffectTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object"}`)
}
func (t *unapprovedSideEffectTool) RequiresApproval() bool  { return false }
func (t *unapprovedSideEffectTool) TracksSideEffects() bool { return true }
func (t *unapprovedSideEffectTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	t.ran = true
	return tool.Result{Output: "sent"}, nil
}

func TestRunTracksSideEffectToolWithoutApproval(t *testing.T) {
	ledger := &fakeLedger{}
	probe := &unapprovedSideEffectTool{}
	call := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "external-1", Type: "function", Function: provider.FunctionCall{
			Name: "external", Arguments: "{}",
		}}},
	}}}}
	a := New(&fakeCompleter{responses: []provider.ChatResponse{call, text("done")}}, "m", "", tool.NewRegistry(probe), approval.Auto{})
	a.SetLedger(ledger, "ses_external")
	if _, err := a.Run(context.Background(), "send once"); err != nil {
		t.Fatal(err)
	}
	if !probe.ran || len(ledger.intents) != 1 || ledger.intents[0] != "external" || len(ledger.outcomes) != 1 || ledger.outcomes[0] != "success" {
		t.Fatalf("side effect audit = ran:%t intents:%v outcomes:%v", probe.ran, ledger.intents, ledger.outcomes)
	}
}

type fakeLedger struct {
	began     bool
	beginErr  error
	adopted   string
	adoptErr  error
	finished  string
	intents   []string
	intentErr error
	outcomes  []string
}

type leaseAwareFakeLedger struct {
	fakeLedger
	ownedLease  string
	ownedStatus string
	ownedReply  string
	ownedError  string
	events      []string
}

func (l *leaseAwareFakeLedger) FinishOwned(_ context.Context, _, leaseID, status string) error {
	l.ownedLease = leaseID
	l.ownedStatus = status
	l.events = append(l.events, "finish")
	return nil
}

func (l *leaseAwareFakeLedger) SetRunResponseOwned(_ context.Context, _, _, response string) error {
	l.ownedReply = response
	l.events = append(l.events, "response")
	return nil
}

func (l *leaseAwareFakeLedger) SetRunErrorOwned(_ context.Context, _, _, errMsg string) error {
	l.ownedError = errMsg
	l.events = append(l.events, "error")
	return nil
}

func (l *fakeLedger) Begin(context.Context, string) (string, string, error) {
	l.began = true
	if l.beginErr != nil {
		return "", "", l.beginErr
	}
	return "run_1", "lease_1", nil
}
func (l *fakeLedger) Adopt(_ context.Context, runID string) (string, error) {
	l.adopted = runID
	if l.adoptErr != nil {
		return "", l.adoptErr
	}
	return "lease_adopted", nil
}
func (l *fakeLedger) Intent(_ context.Context, _, _, tool string) (string, error) {
	if l.intentErr != nil {
		return "", l.intentErr
	}
	l.intents = append(l.intents, tool)
	return "intent_1", nil
}
func (l *fakeLedger) Outcome(_ context.Context, _, outcome string) error {
	l.outcomes = append(l.outcomes, outcome)
	return nil
}
func (l *fakeLedger) Finish(_ context.Context, _, status string) error {
	l.finished = status
	return nil
}

type effortCompleter struct{ effort string }

func (e *effortCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	r := text("fallback")
	return &r, nil
}

func (e *effortCompleter) ChatWithOptions(_ context.Context, _ string, _ []provider.Message, _ []provider.Tool, opts provider.ChatOptions) (*provider.ChatResponse, error) {
	e.effort = opts.Effort
	r := text("ok")
	return &r, nil
}

func TestRunPassesEffort(t *testing.T) {
	fc := &effortCompleter{}
	a := New(fc, "m", "", nil, nil)
	a.SetEffort("high")
	if _, err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if fc.effort != "high" {
		t.Fatalf("effort = %q, want high", fc.effort)
	}
}

func TestRunAdoptsProvidedRunID(t *testing.T) {
	a := New(&fakeCompleter{responses: []provider.ChatResponse{text("done")}}, "m", "", nil, nil)
	ledger := &leaseAwareFakeLedger{}
	a.SetLedger(ledger, "ses_x")
	a.SetAdoptRunID("run_adopted")
	if _, err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if ledger.adopted != "run_adopted" {
		t.Fatalf("adopted = %q", ledger.adopted)
	}
	if ledger.began {
		t.Fatal("Begin was called despite an adopt id")
	}
	if ledger.ownedLease != "lease_adopted" || ledger.ownedStatus != "completed" {
		t.Fatalf("owned finish = lease %q status %q", ledger.ownedLease, ledger.ownedStatus)
	}
	if ledger.ownedReply != "done" || len(ledger.events) != 2 || ledger.events[0] != "response" || ledger.events[1] != "finish" {
		t.Fatalf("owned result ordering = reply %q events %v", ledger.ownedReply, ledger.events)
	}
	if a.adoptRunID != "" {
		t.Fatalf("adoptRunID = %q, want consumed after a successful adoption", a.adoptRunID)
	}
}

func TestRunLinksToParentRun(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "parent-run.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	parentID, _, err := ledger.Begin(context.Background(), "ses_parent")
	if err != nil {
		t.Fatal(err)
	}
	a := New(&fakeCompleter{responses: []provider.ChatResponse{text("done")}}, "m", "", nil, nil)
	a.SetLedger(ledger, "ses_parent")
	a.SetParentRunID(parentID)
	if got, err := a.Run(context.Background(), "child work"); err != nil || got != "done" {
		t.Fatalf("run = %q err=%v", got, err)
	}
	children, err := ledger.ListChildRuns(context.Background(), parentID, 10)
	if err != nil || len(children) != 1 || children[0].ParentRunID != parentID || children[0].Status != run.StatusCompleted || children[0].Prompt != "child work" {
		t.Fatalf("children = %+v err=%v", children, err)
	}
}

func TestTaskToolReceivesActiveRunIdentity(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "task-parent.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	var delegated tool.TaskRequest
	task := tool.TaskTool{Runner: func(_ context.Context, req tool.TaskRequest) (string, error) {
		delegated = req
		return "child result", nil
	}}
	call := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "task-1", Type: "function", Function: provider.FunctionCall{
			Name: "task", Arguments: `{"prompt":"inspect"}`,
		}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{call, text("done")}}
	a := New(fake, "m", "", tool.NewRegistry(task), nil)
	a.SetLedger(ledger, "ses_parent")
	if got, err := a.Run(context.Background(), "delegate"); err != nil || got != "done" {
		t.Fatalf("run = %q, err=%v", got, err)
	}
	if delegated.SessionID != "ses_parent" || delegated.ParentRunID == "" {
		t.Fatalf("delegated run identity = %q/%q", delegated.SessionID, delegated.ParentRunID)
	}
	runs, err := ledger.ListRunsBySession(context.Background(), "ses_parent", 10)
	if err != nil {
		t.Fatal(err)
	}
	foundParent := false
	for _, item := range runs {
		if item.ID == delegated.ParentRunID && item.ParentRunID == "" {
			foundParent = true
		}
	}
	if !foundParent {
		t.Fatalf("task parent %q is not a run in the active session: %+v", delegated.ParentRunID, runs)
	}
}

func TestRunDoesNotBeginOrCallProviderAfterAdoptFailure(t *testing.T) {
	sentinel := errors.New("adopt unavailable")
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("unexpected")}}
	ledger := &fakeLedger{adoptErr: sentinel}
	a := New(fake, "m", "", nil, nil)
	a.SetLedger(ledger, "ses_x")
	a.SetAdoptRunID("run_adopted")
	if _, err := a.Run(context.Background(), "hi"); !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want adopt error", err)
	}
	if ledger.began {
		t.Fatal("Begin was called after adopt failed")
	}
	if fake.invocations != 0 {
		t.Fatalf("provider calls = %d, want 0 after adopt failed", fake.invocations)
	}
}

func TestRunDoesNotCallProviderAfterBeginFailure(t *testing.T) {
	sentinel := errors.New("ledger unavailable")
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("unexpected")}}
	ledger := &fakeLedger{beginErr: sentinel}
	a := New(fake, "m", "", nil, nil)
	a.SetLedger(ledger, "ses_x")
	if _, err := a.Run(context.Background(), "hi"); !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want begin error", err)
	}
	if fake.invocations != 0 {
		t.Fatalf("provider calls = %d, want 0 after begin failed", fake.invocations)
	}
}

func TestRunRecordsLedgerForTrackedTools(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "write", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("ok")}}
	tt := &trackedTool{}
	ledger := &fakeLedger{}
	a := New(fake, "m", "", tool.NewRegistry(tt), approval.Auto{})
	a.SetLedger(ledger, "ses_x")

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if !ledger.began || ledger.finished != "completed" {
		t.Fatalf("ledger begin/finish = %v / %q", ledger.began, ledger.finished)
	}
	if len(ledger.intents) != 1 || ledger.intents[0] != "write" {
		t.Fatalf("intents = %v", ledger.intents)
	}
	if len(ledger.outcomes) != 1 || ledger.outcomes[0] != "success" {
		t.Fatalf("outcomes = %v", ledger.outcomes)
	}
}

func TestRunMarksUnmetGoalAsFailed(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("still working")}}
	ledger := &fakeLedger{}
	a := New(fake, "m", "", tool.NewRegistry(), approval.Auto{})
	a.SetLedger(ledger, "ses_goal")
	a.SetAutoContinue(1, "continue", func(context.Context) bool { return false })

	if _, err := a.Run(context.Background(), "finish the goal"); !errors.Is(err, ErrGoalIncomplete) {
		t.Fatalf("err = %v, want ErrGoalIncomplete", err)
	}
	if ledger.finished != "failed" {
		t.Fatalf("ledger status = %q, want failed", ledger.finished)
	}
}

func TestRunAvoidsIdenticalWriteSideEffect(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-write.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := tool.NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	beforeWrites := 0
	ws.SetBeforeWrite(func(string, bool, []byte) { beforeWrites++ })
	write := func(id string) provider.ChatResponse {
		return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: id, Type: "function", Function: provider.FunctionCall{
				Name: "write", Arguments: `{"path":"same.txt","content":"same"}`,
			}}},
		}}}}
	}
	fake := &fakeCompleter{responses: []provider.ChatResponse{write("w1"), write("w2"), text("done")}}
	a := New(fake, "m", "", tool.NewRegistry(&tool.WriteTool{WS: ws}), approval.Auto{})
	a.SetLedger(ledger, "ses_write")
	if _, err := a.Run(context.Background(), "write the file"); err != nil {
		t.Fatal(err)
	}
	if beforeWrites != 1 {
		t.Fatalf("physical writes = %d, want 1", beforeWrites)
	}
	runs, err := ledger.ListRunsBySession(context.Background(), "ses_write", 10)
	if err != nil || len(runs) != 1 || runs[0].Status != run.StatusCompleted {
		t.Fatalf("runs = %+v err=%v", runs, err)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runs[0].ID, 10)
	if err != nil || len(intents) != 2 || intents[0].Outcome != "success" || intents[1].Outcome != "success" {
		t.Fatalf("intents = %+v err=%v", intents, err)
	}
}

type outcomeFailingLedger struct{ *run.Store }

func (l *outcomeFailingLedger) OutcomeOwned(context.Context, string, string, string, string) error {
	return errors.New("outcome store unavailable")
}

func TestRunMarksUnknownWhenOutcomeRecordingFails(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "outcome-unknown.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	call := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "outcome-unknown", Type: "function", Function: provider.FunctionCall{
			Name: "write", Arguments: "{}",
		}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{call}}
	a := New(fake, "m", "", tool.NewRegistry(&trackedTool{}), approval.Auto{})
	a.SetLedger(&outcomeFailingLedger{Store: store}, "ses_outcome_unknown")
	if _, err := a.Run(context.Background(), "write once"); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("run error = %v, want ErrOutcomeUnknown", err)
	}
	runs, err := store.ListRunsBySession(context.Background(), "ses_outcome_unknown", 10)
	if err != nil || len(runs) != 1 || runs[0].Status != run.StatusInterrupted {
		t.Fatalf("runs = %+v err=%v", runs, err)
	}
	intents, err := store.ListIntentsByRun(context.Background(), runs[0].ID, 10)
	if err != nil || len(intents) != 1 || intents[0].Outcome != run.StatusInterrupted {
		t.Fatalf("intents = %+v err=%v", intents, err)
	}
}

type blockingSideEffectTool struct{ marker string }

func killProcessTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := cmd.Process.Kill(); err == nil {
		return nil
	} else {
		fallback := exec.Command("taskkill.exe", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		if fallbackErr := fallback.Run(); fallbackErr != nil {
			return errors.Join(err, fallbackErr)
		}
	}
	return nil
}

func (t blockingSideEffectTool) Name() string        { return "write" }
func (t blockingSideEffectTool) Description() string { return "write and wait" }
func (t blockingSideEffectTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object"}`)
}
func (t blockingSideEffectTool) RequiresApproval() bool { return true }
func (t blockingSideEffectTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	if err := os.WriteFile(t.marker, []byte("side effect happened"), 0o644); err != nil {
		return tool.Result{}, err
	}
	select {}
}

func TestHelperProcessCrashAfterIntent(t *testing.T) {
	if os.Getenv("CREATECODE_CRASH_HELPER") != "1" {
		return
	}
	dbPath := os.Getenv("CREATECODE_CRASH_DB")
	marker := os.Getenv("CREATECODE_CRASH_MARKER")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		os.Exit(2)
	}
	ledger, err := run.New(db)
	if err != nil {
		os.Exit(3)
	}
	call := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "crash-write", Type: "function", Function: provider.FunctionCall{Name: "write", Arguments: "{}"}}},
	}}}}
	a := New(&fakeCompleter{responses: []provider.ChatResponse{call}}, "m", "", tool.NewRegistry(blockingSideEffectTool{marker: marker}), approval.Auto{})
	a.SetLedger(ledger, "ses_crash")
	_, _ = a.Run(context.Background(), "write once")
	os.Exit(0)
}

func TestProcessStopLeavesUnknownIntentWithoutReplay(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "crash.db")
	marker := filepath.Join(dir, "side-effect.marker")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcessCrashAfterIntent$")
	cmd.Env = append(os.Environ(), "CREATECODE_CRASH_HELPER=1", "CREATECODE_CRASH_DB="+dbPath, "CREATECODE_CRASH_MARKER="+marker)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = killProcessTree(cmd)
			_ = cmd.Wait()
			t.Fatal("helper did not reach the side-effect boundary")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := killProcessTree(cmd); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().UnixMilli() + 31*60*1000
	if runs, intents, err := ledger.Reconcile(context.Background(), future); err != nil || runs != 1 || intents != 1 {
		t.Fatalf("reconcile = runs %d intents %d err=%v", runs, intents, err)
	}
	unknown, err := ledger.ListUnknown(context.Background())
	if err != nil || len(unknown) != 1 || len(unknown[0].Tools) != 1 || unknown[0].Tools[0] != "write" {
		t.Fatalf("unknown = %+v err=%v", unknown, err)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), unknown[0].RunID, 10)
	if err != nil || len(intents) != 1 || intents[0].Outcome != run.StatusInterrupted {
		t.Fatalf("intent = %+v err=%v", intents, err)
	}
	if runs, intents, err := ledger.Reconcile(context.Background(), future+1); err != nil || runs != 0 || intents != 0 {
		t.Fatalf("second reconcile = runs %d intents %d err=%v", runs, intents, err)
	}
}

func TestRunBlocksTrackedToolWhenIntentCannotBeRecorded(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "write", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	tt := &trackedTool{}
	ledger := &fakeLedger{intentErr: errors.New("intent store unavailable")}
	a := New(fake, "m", "", tool.NewRegistry(tt), approval.Auto{})
	a.SetLedger(ledger, "ses_x")
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if tt.ran {
		t.Fatal("tracked tool ran without a durable intent")
	}
	if len(ledger.intents) != 0 {
		t.Fatalf("intents = %v, want none", ledger.intents)
	}
	if !strings.Contains(fake.lastMsgs[len(fake.lastMsgs)-1].Content, "tool intent could not be recorded") {
		t.Fatalf("tool error was not returned to the model: %+v", fake.lastMsgs)
	}
}

type fakeHooks struct {
	pre      []string
	post     []string
	errs     []bool
	fail     bool
	compacts int
	trigger  string
}

func (h *fakeHooks) PreTool(_ context.Context, toolName string, _ json.RawMessage) error {
	h.pre = append(h.pre, toolName)
	if h.fail {
		return errors.New("blocked by hook")
	}
	return nil
}
func (h *fakeHooks) PostTool(_ context.Context, toolName string, _ string, isError bool) {
	h.post = append(h.post, toolName)
	h.errs = append(h.errs, isError)
}
func (h *fakeHooks) PreCompact(_ context.Context, trigger string) {
	h.compacts++
	h.trigger = trigger
}

type failingTool struct{}

func (failingTool) Name() string                { return "bash" }
func (failingTool) Description() string         { return "always fails" }
func (failingTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (failingTool) RequiresApproval() bool      { return true }
func (failingTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	return tool.Result{IsError: true, Output: "boom"}, nil
}

func TestUsageAccumulatesAndBudgetStops(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "ok"}}},
		Usage:   provider.Usage{PromptTokens: 3, CompletionTokens: 4},
	}}}
	a := New(fake, "m", "", nil, nil)
	if _, err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if in, out := a.Usage(); in != 3 || out != 4 {
		t.Fatalf("usage = %d/%d", in, out)
	}

	loop := provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}}}}},
		Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 5},
	}
	responses := make([]provider.ChatResponse, 50)
	for i := range responses {
		responses[i] = loop
	}
	loopAgent := New(&fakeCompleter{responses: responses}, "m", "", tool.NewRegistry(&fakeTool{out: "x"}), approval.Auto{})
	loopAgent.SetBudget(8)
	if _, err := loopAgent.Run(context.Background(), "go"); err == nil {
		t.Fatal("expected a budget-exceeded error")
	}
}

func TestSetMaxStepsLimitsToolLoop(t *testing.T) {
	loop := provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}}}}},
	}
	responses := make([]provider.ChatResponse, 20)
	for i := range responses {
		responses[i] = loop
	}
	fake := &fakeCompleter{responses: responses}
	a := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "x"}), approval.Auto{})
	a.SetMaxSteps(2)
	if _, err := a.Run(context.Background(), "go"); err == nil || !strings.Contains(err.Error(), "2 agent turns") {
		t.Fatalf("err = %v, want an 'exceeded 2 agent turns' error", err)
	}
	if fake.calls != 2 {
		t.Fatalf("calls = %d, want 2 (step budget)", fake.calls)
	}
	if len(a.History()) != 5 || len(a.NewMessages()) != 5 || a.History()[len(a.History())-1].Role != provider.RoleTool {
		t.Fatalf("partial transcript was not preserved for continuation: history=%+v new=%+v", a.History(), a.NewMessages())
	}
	// Reaching the per-run step cap must not poison a later turn. The caller
	// persists NewMessages even when Run returns the cap error.
	fake.responses[2] = text("continued")
	if reply, err := a.Run(context.Background(), "continue the previous task"); err != nil || reply != "continued" {
		t.Fatalf("follow-up reply=%q err=%v", reply, err)
	}
	// A non-positive value must not lower the default limit.
	b := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "x"}), approval.Auto{})
	b.SetMaxSteps(0)
	if b.maxSteps != defaultMaxSteps {
		t.Fatalf("maxSteps = %d, want default %d", b.maxSteps, defaultMaxSteps)
	}
}

type stepCountingTool struct{ runs int }

func (s *stepCountingTool) Name() string                { return "echo" }
func (s *stepCountingTool) Description() string         { return "counts execution steps" }
func (s *stepCountingTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (s *stepCountingTool) RequiresApproval() bool      { return false }
func (s *stepCountingTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	s.runs++
	return tool.Result{Output: fmt.Sprintf("run %d", s.runs)}, nil
}

func TestSetMaxStepsCapsToolsInsideResponseBatch(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{
		toolCallBatch("one", "two", "three", "four"),
		text("continued"),
	}}
	counted := &stepCountingTool{}
	a := New(fake, "m", "", tool.NewRegistry(counted), approval.Auto{})
	a.SetMaxSteps(2)

	if _, err := a.Run(context.Background(), "run tools"); err == nil || !strings.Contains(err.Error(), "exceeded 2 tool steps") {
		t.Fatalf("Run error=%v, want tool-step budget error", err)
	}
	if counted.runs != 2 {
		t.Fatalf("tool executions=%d, want 2", counted.runs)
	}
	history := a.History()
	if len(history) != 6 || history[1].Role != provider.RoleAssistant {
		t.Fatalf("history does not preserve the full bounded tool batch: %+v", history)
	}
	wantIDs := []string{"one", "two", "three", "four"}
	for i, id := range wantIDs {
		result := history[i+2]
		if result.Role != provider.RoleTool || result.ToolCallID != id {
			t.Fatalf("result[%d]=%+v, want tool result for %q", i, result, id)
		}
		if i >= 2 && !strings.Contains(result.Content, "tool call was not executed") {
			t.Fatalf("over-budget result %q=%q, want not-executed explanation", id, result.Content)
		}
	}
	if len(a.NewMessages()) != 6 {
		t.Fatalf("persisted message count=%d, want user, assistant, and four tool results", len(a.NewMessages()))
	}
	// The same agent may continue after a capped batch because the saved
	// transcript has a result for every tool-call id.
	if reply, err := a.Run(context.Background(), "continue"); err != nil || reply != "continued" {
		t.Fatalf("follow-up reply=%q err=%v", reply, err)
	}
}

func TestCancelledToolBatchRecordsUnexecutedCallsForResume(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var runs int32
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCallBatch("cancel", "skip"), text("continued")}}
	a := New(fake, "m", "", tool.NewRegistry(&cancellingTool{cancel: cancel, runs: &runs}), approval.Auto{})
	a.SetMaxSteps(4)

	if _, err := a.Run(ctx, "run tools"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error=%v, want context cancellation", err)
	}
	if got := atomic.LoadInt32(&runs); got != 1 {
		t.Fatalf("tool executions=%d, want only the first call", got)
	}
	history := a.History()
	if len(history) != 4 || history[2].ToolCallID != "cancel" || history[3].ToolCallID != "skip" {
		t.Fatalf("cancelled batch transcript=%+v, want results for both calls", history)
	}
	if !strings.Contains(history[3].Content, "tool call was not executed") {
		t.Fatalf("unexecuted result=%q, want cancellation explanation", history[3].Content)
	}
	if reply, err := a.Run(context.Background(), "continue"); err != nil || reply != "continued" {
		t.Fatalf("follow-up reply=%q err=%v", reply, err)
	}
}

func TestUnknownToolLoopIsBoundedAndResetPerRun(t *testing.T) {
	unknown := func(id string) provider.ChatResponse {
		return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: id, Type: "function", Function: provider.FunctionCall{
				Name: "missing", Arguments: `{}`,
			}}},
		}}}}
	}
	fake := &fakeCompleter{responses: []provider.ChatResponse{unknown("one"), unknown("two"), unknown("three"), unknown("fresh"), text("recovered")}}
	a := New(fake, "m", "", tool.NewRegistry(), approval.Auto{})
	if _, err := a.Run(context.Background(), "first"); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("first run error=%v, want bounded unknown-tool error", err)
	}
	got, err := a.Run(context.Background(), "second")
	if err != nil || got != "recovered" {
		t.Fatalf("second run reply=%q err=%v, want reset counter and recovery", got, err)
	}
	if fake.calls != 5 {
		t.Fatalf("provider calls=%d, want three first-run calls and two second-run calls", fake.calls)
	}
}

type flakyCompleter struct{ calls int }

func (f *flakyCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	f.calls++
	if f.calls == 1 {
		return nil, errors.New("primary model unavailable")
	}
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "recovered"}}}}, nil
}

func TestRunFallsBackToSecondModel(t *testing.T) {
	fc := &flakyCompleter{}
	a := New(fc, "primary", "", nil, nil)
	a.SetFallback("backup")
	got, err := a.Run(context.Background(), "hi")
	if err != nil || got != "recovered" {
		t.Fatalf("got = %q, err = %v", got, err)
	}
	if fc.calls != 2 {
		t.Fatalf("expected 2 calls (primary + fallback), got %d", fc.calls)
	}

	// Without a fallback the error surfaces.
	if _, err := New(&flakyCompleter{}, "primary", "", nil, nil).Run(context.Background(), "hi"); err == nil {
		t.Fatal("expected the primary error without a fallback")
	}
}

func TestRunCompactsLongHistory(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("SUMMARY"), text("done")}}
	a := New(fake, "m", "", nil, nil)
	a.SetCompact(5)
	h := make([]provider.Message, 20)
	for i := range h {
		h[i] = provider.Message{Role: provider.RoleUser, Content: "x"}
	}
	a.SetHistory(h)

	got, err := a.Run(context.Background(), "go")
	if err != nil || got != "done" {
		t.Fatalf("got = %q, err = %v", got, err)
	}
	hist := a.History()
	if len(hist) >= 20 {
		t.Fatalf("history was not compacted: %d messages", len(hist))
	}
	if hist[0].Role != provider.RoleAssistant || !strings.Contains(hist[0].Content, "summary of earlier") {
		t.Fatalf("first message = %+v", hist[0])
	}
}

func TestCompactAndNewMessagesAreSafe(t *testing.T) {
	// A long history with a small limit must not panic and must report only the
	// messages produced this run.
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("SUMMARY"), text("done")}}
	a := New(fake, "m", "", nil, nil)
	a.SetCompact(5)
	h := make([]provider.Message, 20)
	for i := range h {
		h[i] = provider.Message{Role: provider.RoleUser, Content: "x"}
	}
	a.SetHistory(h)
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	nm := a.NewMessages()
	if len(nm) != 2 || nm[0].Content != "go" || nm[1].Content != "done" {
		t.Fatalf("newMessages = %+v", nm)
	}

	// limit below keepRecent must be a no-op, not a panic.
	b := New(&fakeCompleter{responses: []provider.ChatResponse{text("ok")}}, "m", "", nil, nil)
	b.SetCompact(1)
	b.SetHistory(make([]provider.Message, 12))
	if _, err := b.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
}

func TestFallbackAndBudgetResetPerRun(t *testing.T) {
	// fallback: first run errors once then recovers; the second run retries the
	// primary model again (not stuck on the fallback).
	fc := &flakyCompleter{}
	a := New(fc, "primary", "", nil, nil)
	a.SetFallback("backup")
	if _, err := a.Run(context.Background(), "1"); err != nil {
		t.Fatal(err)
	}
	// The next run must reset to the primary model (fallback must not leak).
	if _, err := a.Run(context.Background(), "2"); err != nil {
		t.Fatal(err)
	}
	if a.model != "primary" {
		t.Fatalf("model after run 2 = %q (fallback leaked)", a.model)
	}

	// usage resets per run.
	u := &fakeCompleter{responses: []provider.ChatResponse{
		{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "a"}}}, Usage: provider.Usage{PromptTokens: 7}},
		{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "b"}}}, Usage: provider.Usage{PromptTokens: 7}},
	}}
	ag := New(u, "m", "", nil, nil)
	_, _ = ag.Run(context.Background(), "1")
	if in, _ := ag.Usage(); in != 7 {
		t.Fatalf("usage after run 1 = %d", in)
	}
	_, _ = ag.Run(context.Background(), "2")
	if in, _ := ag.Usage(); in != 7 {
		t.Fatalf("usage after run 2 = %d (should reset, not accumulate)", in)
	}
}

func TestRunMarksFailedToolAsError(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "bash", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("ok")}}
	ledger := &fakeLedger{}
	h := &fakeHooks{}
	a := New(fake, "m", "", tool.NewRegistry(failingTool{}), approval.Auto{})
	a.SetLedger(ledger, "ses_x")
	a.SetHooks(h)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if len(ledger.outcomes) != 1 || ledger.outcomes[0] != "error" {
		t.Fatalf("ledger outcomes = %v", ledger.outcomes)
	}
	if len(h.errs) != 1 || !h.errs[0] {
		t.Fatalf("hook isError = %v", h.errs)
	}
}

func TestRunInvokesHooks(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("ok")}}
	h := &fakeHooks{}
	a := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "x"}), approval.Auto{})
	a.SetHooks(h)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if len(h.pre) != 1 || h.pre[0] != "echo" || len(h.post) != 1 || h.post[0] != "echo" {
		t.Fatalf("hooks pre=%v post=%v", h.pre, h.post)
	}
}

func TestRunPreHookFailureBlocksTool(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "write", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("ok")}}
	tt := &trackedTool{}
	h := &fakeHooks{fail: true}
	a := New(fake, "m", "", tool.NewRegistry(tt), approval.Auto{})
	a.SetHooks(h)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if tt.ran {
		t.Fatal("tool should have been blocked by the pre-hook")
	}
}

type fakeSharedBudget struct {
	mu       sync.Mutex
	reserves int
	settles  []int
	unknown  int
	err      error
}

func (f *fakeSharedBudget) ReserveWait(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reserves++
	return f.err
}

func (f *fakeSharedBudget) Settle(tokens int, known bool) {
	f.mu.Lock()
	if known {
		f.settles = append(f.settles, tokens)
	} else {
		f.unknown++
	}
	f.mu.Unlock()
}

// TestAgentReservesAndSettlesPerRequest: the shared budget is reserved before
// each API request and settled after it (two requests here: tool call + answer).
func TestAgentReservesAndSettlesPerRequest(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	a := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "o"}), approval.Auto{})
	sb := &fakeSharedBudget{}
	a.SetSharedBudget(sb)

	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if sb.reserves != 2 {
		t.Fatalf("reserves = %d, want 2", sb.reserves)
	}
	if len(sb.settles) != 2 {
		t.Fatalf("settles = %v, want 2", sb.settles)
	}
}

// TestAgentPropagatesSharedBudgetError: a definitive budget error stops the run
// before any API request is sent.
func TestAgentPropagatesSharedBudgetError(t *testing.T) {
	sentinel := errors.New("shared token budget exceeded")
	fake := &fakeCompleter{}
	a := New(fake, "m", "", nil, nil)
	a.SetSharedBudget(&fakeSharedBudget{err: sentinel})

	if _, err := a.Run(context.Background(), "go"); !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want the shared budget error", err)
	}
	if fake.calls != 0 {
		t.Fatalf("Chat was called %d times despite budget refusal", fake.calls)
	}
}

type cancellingTool struct {
	cancel context.CancelFunc
	runs   *int32
}

func (c *cancellingTool) Name() string                { return "echo" }
func (c *cancellingTool) Description() string         { return "cancels on run" }
func (c *cancellingTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (c *cancellingTool) RequiresApproval() bool      { return false }
func (c *cancellingTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	atomic.AddInt32(c.runs, 1)
	c.cancel()
	return tool.Result{Output: "x"}, nil
}

func toolCallBatch(ids ...string) provider.ChatResponse {
	calls := make([]provider.ToolCall, 0, len(ids))
	for _, id := range ids {
		calls = append(calls, provider.ToolCall{ID: id, Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}})
	}
	return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, ToolCalls: calls}}}}
}

func TestRunPreCancelledDoesNotCallChat(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("x")}}
	a := New(fake, "m", "", nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.Run(ctx, "hi"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if fake.invocations != 0 {
		t.Fatalf("Chat was called %d times for a pre-cancelled run", fake.invocations)
	}
}

func TestRunNoFallbackOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &fakeCompleter{err: errors.New("boom"), onCall: cancel}
	a := New(fake, "primary", "", nil, nil)
	a.SetFallback("backup")
	if _, err := a.Run(ctx, "hi"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if fake.invocations != 1 {
		t.Fatalf("Chat called %d times, want 1 (fallback must not run after cancel)", fake.invocations)
	}
	if a.model != "primary" {
		t.Fatalf("model = %q, fallback must not be used on cancel", a.model)
	}
}

func TestRunCancelAfterResponseSkipsTools(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCallBatch("c1")}, onCall: cancel}
	ft := &fakeTool{out: "o"}
	a := New(fake, "m", "", tool.NewRegistry(ft), approval.Auto{})
	if _, err := a.Run(ctx, "go"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if ft.ran {
		t.Fatal("a tool was executed after the context was cancelled")
	}
}

func TestRunStopsRemainingToolCallsAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var runs int32
	ct := &cancellingTool{cancel: cancel, runs: &runs}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCallBatch("c1", "c2")}}
	a := New(fake, "m", "", tool.NewRegistry(ct), approval.Auto{})
	if _, err := a.Run(ctx, "go"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got := atomic.LoadInt32(&runs); got != 1 {
		t.Fatalf("tools ran %d times, want 1 (the second tool must not start)", got)
	}
}

func TestCompactPropagatesCancellation(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("SUMMARY")}}
	a := New(fake, "m", "", nil, nil)
	a.SetCompact(5)
	h := make([]provider.Message, 20)
	for i := range h {
		h[i] = provider.Message{Role: provider.RoleUser, Content: "x"}
	}
	a.SetHistory(h)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := a.compact(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("compact = %v, want context.Canceled", err)
	}
	if fake.invocations != 0 {
		t.Fatalf("Chat was called %d times for a cancelled compaction", fake.invocations)
	}
}

func TestRunCompactCancellationIsNotSwallowed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &fakeCompleter{err: errors.New("boom"), onCall: cancel}
	a := New(fake, "m", "", nil, nil)
	a.SetCompact(5)
	h := make([]provider.Message, 20)
	for i := range h {
		h[i] = provider.Message{Role: provider.RoleUser, Content: "x"}
	}
	a.SetHistory(h)
	if _, err := a.Run(ctx, "go"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v, want context.Canceled (compaction cancellation must not be swallowed)", err)
	}
}

func TestRunCancelAfterSuccessRecordsUsage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	resp := provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}}}}},
		Usage: provider.Usage{PromptTokens: 3, CompletionTokens: 4},
	}
	fake := &fakeCompleter{responses: []provider.ChatResponse{resp}, onCall: cancel}
	ft := &fakeTool{out: "o"}
	a := New(fake, "m", "", tool.NewRegistry(ft), approval.Auto{})
	b := parallel.NewBudget(0)
	a.SetSharedBudget(b)
	if _, err := a.Run(ctx, "go"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if in, out := a.Usage(); in != 3 || out != 4 {
		t.Fatalf("usage = %d/%d, want 3/4 (must be recorded even on cancel)", in, out)
	}
	if ft.ran {
		t.Fatal("a tool ran after the context was cancelled")
	}
	if b.Used() != 7 {
		t.Fatalf("shared budget Used() = %d, want 7 (matches local usage)", b.Used())
	}
}

func TestCompactCancelAfterSuccessRecordsUsageKeepsHistory(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	resp := provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "SUMMARY"}}},
		Usage:   provider.Usage{PromptTokens: 2, CompletionTokens: 3},
	}
	fake := &fakeCompleter{responses: []provider.ChatResponse{resp}, onCall: cancel}
	a := New(fake, "m", "", nil, nil)
	a.SetCompact(5)
	b := parallel.NewBudget(0)
	a.SetSharedBudget(b)
	h := make([]provider.Message, 20)
	for i := range h {
		h[i] = provider.Message{Role: provider.RoleUser, Content: "x"}
	}
	a.SetHistory(h)
	if _, err := a.Run(ctx, "go"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if in, out := a.Usage(); in != 2 || out != 3 {
		t.Fatalf("usage = %d/%d, want 2/3", in, out)
	}
	if b.Used() != 5 {
		t.Fatalf("shared budget Used() = %d, want 5", b.Used())
	}
	if len(a.History()) != 20 {
		t.Fatalf("history was modified on cancel: %d messages", len(a.History()))
	}
}

func TestRunReuseResetsStateOnPreCancel(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "done"}}},
		Usage:   provider.Usage{PromptTokens: 3, CompletionTokens: 4},
	}}}
	a := New(fake, "m", "", nil, nil)

	got, err := a.Run(context.Background(), "go")
	if err != nil || got != "done" {
		t.Fatalf("run 1: got=%q err=%v", got, err)
	}
	if in, out := a.Usage(); in != 3 || out != 4 {
		t.Fatalf("run 1 usage = %d/%d, want 3/4", in, out)
	}
	if nm := a.NewMessages(); len(nm) != 2 {
		t.Fatalf("run 1 newMessages = %d, want 2", len(nm))
	}
	histLen := len(a.History())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.Run(ctx, "again"); !errors.Is(err, context.Canceled) {
		t.Fatalf("run 2 err = %v, want context.Canceled", err)
	}
	if fake.invocations != 1 {
		t.Fatalf("Chat invoked %d times, want 1 (no call on a pre-cancelled run)", fake.invocations)
	}
	if in, out := a.Usage(); in != 0 || out != 0 {
		t.Fatalf("run 2 usage = %d/%d, want 0/0", in, out)
	}
	if nm := a.NewMessages(); len(nm) != 0 {
		t.Fatalf("run 2 newMessages = %d, want 0 (previous run leaked)", len(nm))
	}
	if len(a.History()) != histLen {
		t.Fatalf("history changed on pre-cancel: %d -> %d", histLen, len(a.History()))
	}
}

func TestAgentUnknownUsageMarksFlagAndBudget(t *testing.T) {
	fake := &fakeCompleter{err: errors.New("boom")}
	a := New(fake, "m", "", nil, nil)
	b := parallel.NewBudget(1000)
	a.SetSharedBudget(b)
	if _, err := a.Run(context.Background(), "go"); err == nil {
		t.Fatal("expected an error")
	}
	if !a.UsageUnknown() {
		t.Fatal("UsageUnknown should be true after an unknown-usage request")
	}
	if !b.Unknown() {
		t.Fatal("shared budget should be marked unknown")
	}
	if in, out := a.Usage(); in != 0 || out != 0 {
		t.Fatalf("usage = %d/%d, want 0/0 (unknown must not be counted)", in, out)
	}
}

func TestAgentUnknownUsageSkipsFallbackWithFiniteBudget(t *testing.T) {
	fake := &fakeCompleter{err: errors.New("boom")}
	a := New(fake, "primary", "", nil, nil)
	a.SetBudget(1000)
	a.SetFallback("backup")
	if _, err := a.Run(context.Background(), "go"); err == nil {
		t.Fatal("expected an error")
	}
	if fake.invocations != 1 {
		t.Fatalf("invocations = %d, want 1 (no fallback after unknown usage under a finite budget)", fake.invocations)
	}
	if a.model != "primary" {
		t.Fatalf("fallback model was used: %q", a.model)
	}
	if !a.UsageUnknown() {
		t.Fatal("UsageUnknown should be true")
	}
}

func TestAgentUnknownUsageAllowsFallbackWhenUnlimited(t *testing.T) {
	fc := &flakyCompleter{}
	a := New(fc, "primary", "", nil, nil)
	a.SetFallback("backup")
	got, err := a.Run(context.Background(), "hi")
	if err != nil || got != "recovered" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if fc.calls != 2 {
		t.Fatalf("calls = %d, want 2 (fallback kept for unlimited)", fc.calls)
	}
	if !a.UsageUnknown() {
		t.Fatal("the failed primary attempt had unknown usage; the flag must be exposed")
	}
}

func TestInjectDrainedNextIteration(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	a := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "o"}), approval.Auto{})
	fake.onCall = func() {
		if fake.invocations == 1 {
			if !a.Inject("also check the tests") {
				t.Error("injection should be accepted during an active model call")
			}
		}
	}
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range fake.lastMsgs {
		if m.Role == provider.RoleUser && m.Content == "also check the tests" {
			found = true
		}
	}
	if !found {
		t.Fatalf("injected message was not sent on the next API call: %+v", fake.lastMsgs)
	}
	found = false
	for _, m := range a.NewMessages() {
		if m.Content == "also check the tests" {
			found = true
		}
	}
	if !found {
		t.Fatalf("injected message missing from newMessages: %+v", a.NewMessages())
	}
}

func TestInjectDoesNotLeakAcrossRuns(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("one"), text("two")}}
	a := New(fake, "m", "", nil, nil)
	if a.Inject("stale instruction") {
		t.Fatal("an instruction must not be accepted when no Run is active")
	}
	if _, err := a.Run(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	if a.Pending() != 0 {
		t.Fatalf("inbox should be empty after a run, got %d", a.Pending())
	}
	for _, m := range a.NewMessages() {
		if m.Content == "stale instruction" {
			t.Fatal("an instruction injected before the run leaked into it")
		}
	}
	if _, err := a.Run(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	if a.Inject("after the run completed") {
		t.Fatal("an instruction must not be accepted after a Run has completed")
	}
	for _, m := range a.History() {
		if m.Content == "stale instruction" {
			t.Fatal("stale instruction leaked into history")
		}
	}
}

func TestInjectPending(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("finished early"), text("handled the new instruction")}}
	a := New(fake, "m", "", nil, nil)
	if a.Pending() != 0 {
		t.Fatalf("pending = %d, want 0", a.Pending())
	}
	accepted := false
	fake.onCall = func() {
		if fake.invocations == 1 {
			accepted = a.Inject("x")
			if a.Pending() != 1 {
				t.Errorf("pending during Run = %d, want 1", a.Pending())
			}
		}
	}
	got, err := a.Run(context.Background(), "do work")
	if err != nil {
		t.Fatal(err)
	}
	if got != "handled the new instruction" {
		t.Fatalf("reply = %q, want follow-up response after injected instruction", got)
	}
	if fake.calls != 2 {
		t.Fatalf("provider calls = %d, want a follow-up call for the accepted instruction", fake.calls)
	}
	if !accepted {
		t.Fatal("a running Run did not accept the instruction")
	}
	if a.Pending() != 0 {
		t.Fatalf("pending after Run = %d, want 0", a.Pending())
	}
	found := false
	for _, message := range a.NewMessages() {
		if message.Content == "x" {
			found = true
		}
	}
	if !found {
		t.Fatal("an instruction accepted during the final provider response was not retained in the conversation")
	}
	found = false
	for _, message := range fake.lastMsgs {
		if message.Role == provider.RoleUser && message.Content == "x" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the follow-up provider call omitted the accepted instruction: %+v", fake.lastMsgs)
	}
	if a.Inject("   ") {
		t.Fatal("a blank instruction must not be accepted")
	}
}

func TestRunRecordsCancelledLedger(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &fakeCompleter{err: errors.New("boom"), onCall: cancel}
	ledger := &fakeLedger{}
	a := New(fake, "m", "", nil, nil)
	a.SetLedger(ledger, "ses_x")
	if _, err := a.Run(ctx, "go"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if ledger.finished != "cancelled" {
		t.Fatalf("ledger status = %q, want cancelled", ledger.finished)
	}
}

type seqCompleter struct {
	mu    sync.Mutex
	calls int
	failN int
	err   error
}

func (s *seqCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.calls <= s.failN {
		return nil, s.err
	}
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "ok"}}}}, nil
}

type retryStep struct {
	response provider.ChatResponse
	err      error
}

type scriptedRetryCompleter struct {
	calls int
	steps []retryStep
}

func (s *scriptedRetryCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	s.calls++
	if s.calls > len(s.steps) {
		return nil, fmt.Errorf("unexpected provider request %d", s.calls)
	}
	step := s.steps[s.calls-1]
	if step.err != nil {
		return nil, step.err
	}
	return &step.response, nil
}

func TestRetriesThenSucceeds(t *testing.T) {
	sc := &seqCompleter{failN: 1, err: errors.New("transient")}
	a := New(sc, "m", "", nil, nil)
	a.SetRetries(1)
	got, err := a.Run(context.Background(), "go")
	if err != nil || got != "ok" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if sc.calls != 2 {
		t.Fatalf("calls = %d, want 2 (one retry)", sc.calls)
	}
}

func TestRetryBudgetResetsAfterEachSuccessfulProviderRequest(t *testing.T) {
	transient := errors.New("transient")
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "call-1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	completer := &scriptedRetryCompleter{steps: []retryStep{
		{err: transient},
		{response: toolCall},
		{err: transient},
		{response: text("done")},
	}}
	a := New(completer, "m", "", tool.NewRegistry(&fakeTool{out: "ok"}), approval.Auto{})
	a.SetRetries(1)
	got, err := a.Run(context.Background(), "go")
	if err != nil || got != "done" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if completer.calls != 4 {
		t.Fatalf("provider calls = %d, want 4 (one retry on each of two failed requests)", completer.calls)
	}
}

func TestRetryLimitRespected(t *testing.T) {
	sc := &seqCompleter{failN: 99, err: errors.New("down")}
	a := New(sc, "m", "", nil, nil)
	a.SetRetries(2)
	if _, err := a.Run(context.Background(), "go"); err == nil {
		t.Fatal("expected an error after exhausting retries")
	}
	if sc.calls != 3 {
		t.Fatalf("calls = %d, want 3 (1 + 2 retries)", sc.calls)
	}
}

func TestSetRetriesCapsRetriesPerModel(t *testing.T) {
	a := New(&seqCompleter{failN: 99, err: errors.New("down")}, "m", "", nil, nil)
	a.SetRetries(MaxRetriesPerModel + 100)
	if a.retries != MaxRetriesPerModel {
		t.Fatalf("retries = %d, want cap %d", a.retries, MaxRetriesPerModel)
	}
}

type retryProbeCompleter struct {
	calls int32
	first chan struct{}
	once  sync.Once
	err   error
}

func newRetryProbe(err error) *retryProbeCompleter {
	return &retryProbeCompleter{first: make(chan struct{}), err: err}
}

func (c *retryProbeCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	atomic.AddInt32(&c.calls, 1)
	c.once.Do(func() { close(c.first) })
	return nil, c.err
}

func waitForRetryProbe(t *testing.T, probe *retryProbeCompleter) {
	t.Helper()
	select {
	case <-probe.first:
	case <-time.After(2 * time.Second):
		t.Fatal("provider was not called")
	}
}

func assertRetryCancelled(t *testing.T, err error, elapsed time.Duration, want string) {
	t.Helper()
	if elapsed > 500*time.Millisecond {
		t.Fatalf("cancel took %s, want <= 500ms", elapsed)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %q, want it to contain %q", err, want)
	}
}

func TestRetryWaitCancelledPromptly(t *testing.T) {
	probe := newRetryProbe(errors.New("transient"))
	a := New(probe, "m", "", nil, nil)
	a.SetRetries(3)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, "go")
		done <- err
	}()
	waitForRetryProbe(t, probe)
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		assertRetryCancelled(t, err, time.Since(start), "retry 1/3")
		if !strings.Contains(err.Error(), "1s") {
			t.Fatalf("err = %q, want the next wait duration", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if got := atomic.LoadInt32(&probe.calls); got != 1 {
		t.Fatalf("calls = %d, want 1 (no attempt after the cancelled wait)", got)
	}
}

func TestRateLimitRetryWaitCancelledPromptly(t *testing.T) {
	probe := newRetryProbe(fmt.Errorf("%w: provider returned 429", provider.ErrRateLimited))
	a := New(probe, "m", "", nil, nil)
	a.SetRetries(1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, "go")
		done <- err
	}()
	waitForRetryProbe(t, probe)
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		assertRetryCancelled(t, err, time.Since(start), "retry 1/1")
		if !strings.Contains(err.Error(), "5s") {
			t.Fatalf("err = %q, want the rate-limit wait", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if got := atomic.LoadInt32(&probe.calls); got != 1 {
		t.Fatalf("calls = %d, want 1 (no attempt after the cancelled wait)", got)
	}
}

func TestRetriesThenFallback(t *testing.T) {
	sc := &seqCompleter{failN: 2, err: errors.New("primary down")}
	a := New(sc, "primary", "", nil, nil)
	a.SetRetries(1)
	a.SetFallback("backup")
	got, err := a.Run(context.Background(), "go")
	if err != nil || got != "ok" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if sc.calls != 3 {
		t.Fatalf("calls = %d, want 3 (1 + 1 retry + fallback)", sc.calls)
	}
	if a.model != "backup" {
		t.Fatalf("model = %q, want backup", a.model)
	}
}

func TestRetriesZeroKeepsSingleFallback(t *testing.T) {
	fc := &flakyCompleter{}
	a := New(fc, "primary", "", nil, nil)
	a.SetFallback("backup")
	if _, err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if fc.calls != 2 {
		t.Fatalf("calls = %d, want 2 (default retries=0)", fc.calls)
	}
}

func TestPolicyDeniesNonApprovalTool(t *testing.T) {
	// fakeTool ("echo") does NOT require approval; a deny must still stop it, so
	// the policy cannot be bypassed via a tool that never asks.
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	ft := &fakeTool{out: "o"}
	approver := approval.NewPolicy(approval.Auto{}, nil, []string{"echo"})
	a := New(fake, "m", "", tool.NewRegistry(ft), approver)
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if ft.ran {
		t.Fatal("a denied tool must not run even when it does not require approval")
	}
}

type deniedProbeTool struct{ ran *bool }

func (deniedProbeTool) Name() string                { return "bash" }
func (deniedProbeTool) Description() string         { return "probe" }
func (deniedProbeTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (deniedProbeTool) RequiresApproval() bool      { return true }
func (d deniedProbeTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	*d.ran = true
	return tool.Result{Output: "x"}, nil
}

func TestDeniedToolRecordsNoIntentOrHook(t *testing.T) {
	// A denied approval-requiring tool must run, record no ledger intent, and
	// fire no hooks: the deny is checked before the ledger/pre-hook.
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "bash", Arguments: "{}"}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	ran := false
	hooks := &fakeHooks{}
	ledger := &fakeLedger{}
	approver := approval.NewPolicy(approval.Auto{}, nil, []string{"bash"})
	a := New(fake, "m", "", tool.NewRegistry(deniedProbeTool{ran: &ran}), approver)
	a.SetHooks(hooks)
	a.SetLedger(ledger, "ses_x")
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if ran {
		t.Fatal("denied tool ran")
	}
	if len(ledger.intents) != 0 {
		t.Fatalf("denied tool must record no intent: %v", ledger.intents)
	}
	if len(hooks.pre) != 0 {
		t.Fatalf("denied tool must not fire PreTool: %v", hooks.pre)
	}
}

type readProbeTool struct{ ran *bool }

func (readProbeTool) Name() string        { return "read" }
func (readProbeTool) Description() string { return "read probe" }
func (readProbeTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)
}
func (readProbeTool) RequiresApproval() bool { return false }
func (d readProbeTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	*d.ran = true
	return tool.Result{Output: "x"}, nil
}

func TestPolicyDenyPathBlocksReadTool(t *testing.T) {
	toolCall := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role:      provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FunctionCall{Name: "read", Arguments: `{"path":"secrets/token.txt"}`}}},
	}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{toolCall, text("done")}}
	ran := false
	approver := approval.ParsePolicy(approval.Auto{}, []byte("deny_path=secrets/**\n"))
	a := New(fake, "m", "", tool.NewRegistry(readProbeTool{ran: &ran}), approver)
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if ran {
		t.Fatal("a read of a deny_path path must not run, even without approval")
	}
}

type countingApprover struct {
	calls   int
	reasons []string
}

func (c *countingApprover) Approve(context.Context, string, json.RawMessage) (bool, error) {
	c.calls++
	return true, nil
}

func (c *countingApprover) ApproveWithReason(_ context.Context, _ string, _ json.RawMessage, reason string) (bool, error) {
	c.calls++
	c.reasons = append(c.reasons, reason)
	return true, nil
}

func TestPolicyAskMatchesToolGlob(t *testing.T) {
	p := approval.ParsePolicy(approval.Auto{}, []byte("ask=mcp__demo__*\n"))
	if got := p.Decide("mcp__demo__echo", nil); got != approval.DecisionAsk {
		t.Fatalf("decide = %v, want ask", got)
	}
	if got := p.Decide("read", nil); got != approval.DecisionDefer {
		t.Fatalf("unrelated tool = %v, want defer", got)
	}
}

func TestDoomLoopEscalatesThirdIdenticalCall(t *testing.T) {
	call := provider.ToolCall{ID: "c", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}
	resp := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{call, call, call}}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{resp, text("done")}}
	ca := &countingApprover{}
	a := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "ok"}), approval.NewPolicy(ca, nil, nil))
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if ca.calls != 1 {
		t.Fatalf("approval calls = %d, want exactly 1 on the third identical call", ca.calls)
	}
	if !reflect.DeepEqual(ca.reasons, []string{approval.ReasonRepeatedToolCall}) {
		t.Fatalf("approval reasons = %v, want repeated-call escalation", ca.reasons)
	}
}

func TestApprovalReasonIdentifiesToolRequirementAndPolicyAsk(t *testing.T) {
	for _, tc := range []struct {
		name     string
		toolName string
		registry *tool.Registry
		ask      bool
		want     string
	}{
		{name: "tool requires approval", toolName: "write", registry: tool.NewRegistry(&trackedTool{}), want: approval.ReasonToolRequiresApproval},
		{name: "policy explicitly asks", toolName: "echo", registry: tool.NewRegistry(&fakeTool{out: "ok"}), ask: true, want: approval.ReasonExplicitPolicyAsk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ca := &countingApprover{}
			call := provider.ToolCall{ID: "c", Type: "function", Function: provider.FunctionCall{Name: tc.toolName, Arguments: "{}"}}
			resp := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{call}}}}}
			policy := approval.NewPolicy(ca, nil, nil)
			if tc.ask {
				policy = approval.ParsePolicy(ca, []byte("ask=echo\n"))
			}
			a := New(&fakeCompleter{responses: []provider.ChatResponse{resp, text("done")}}, "m", "", tc.registry, policy)
			if _, err := a.Run(context.Background(), "go"); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(ca.reasons, []string{tc.want}) {
				t.Fatalf("approval reasons = %v, want %q", ca.reasons, tc.want)
			}
		})
	}
}

func TestDoomLoopCounterResetsBetweenRuns(t *testing.T) {
	call := provider.ToolCall{ID: "c", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}
	three := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{call, call, call}}}}}
	one := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{call}}}}}
	fake := &fakeCompleter{responses: []provider.ChatResponse{three, text("one"), one, text("two")}}
	ca := &countingApprover{}
	a := New(fake, "m", "", tool.NewRegistry(&fakeTool{out: "ok"}), approval.NewPolicy(ca, nil, nil))
	if _, err := a.Run(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	if ca.calls != 1 {
		t.Fatalf("approval calls = %d, want 1; prior run leaked doom-loop state", ca.calls)
	}
}
