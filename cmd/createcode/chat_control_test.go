package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/cliui"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/rewind"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestParseRewindArgs(t *testing.T) {
	cases := []struct {
		args    []string
		mode    string
		hasMode bool
		seq     int
		hasSeq  bool
	}{
		{nil, rewind.ModeBoth, false, 0, false},
		{[]string{"conversation"}, rewind.ModeConversation, true, 0, false},
		{[]string{"3"}, rewind.ModeBoth, false, 3, true},
		{[]string{"code", "7"}, rewind.ModeCode, true, 7, true},
		{[]string{"7", "both"}, rewind.ModeBoth, true, 7, true},
	}
	for _, tc := range cases {
		got, err := parseRewindArgs(tc.args)
		if err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if got.Mode != tc.mode || got.HasMode != tc.hasMode || got.Seq != tc.seq || got.HasSeq != tc.hasSeq {
			t.Fatalf("%v = %+v, want mode=%s seq=%d", tc.args, got, tc.mode, tc.seq)
		}
	}
	for _, bad := range [][]string{{"nope"}, {"-1"}, {"code", "both"}, {"1", "2"}, {"both", "1", "2"}} {
		if _, err := parseRewindArgs(bad); err == nil {
			t.Fatalf("%v: expected an error", bad)
		}
	}
}

func TestParseForkArgs(t *testing.T) {
	seq, err := parseForkArgs(nil)
	if err != nil || seq != nil {
		t.Fatalf("whole fork = %v %v", seq, err)
	}
	seq, err = parseForkArgs([]string{"4"})
	if err != nil || seq == nil || *seq != 4 {
		t.Fatalf("cut fork = %v %v", seq, err)
	}
	for _, bad := range [][]string{{"-2"}, {"x"}, {"1", "2"}} {
		if _, err := parseForkArgs(bad); err == nil {
			t.Fatalf("%v: expected an error", bad)
		}
	}
}

func TestParseTimeout(t *testing.T) {
	d, set, err := parseTimeout("")
	if err != nil || set || d != 0 {
		t.Fatalf("empty = %v %v %v", d, set, err)
	}
	for _, off := range []string{"off", "OFF", "0"} {
		d, set, err = parseTimeout(off)
		if err != nil || !set || d != 0 {
			t.Fatalf("%q = %v %v %v", off, d, set, err)
		}
	}
	d, set, err = parseTimeout("90s")
	if err != nil || !set || d != 90*time.Second {
		t.Fatalf("90s = %v %v %v", d, set, err)
	}
	for _, bad := range []string{"soon", "25h"} {
		if _, _, err := parseTimeout(bad); err == nil {
			t.Fatalf("%q: expected an error", bad)
		}
	}
}

func TestChatTimeoutFromEnv(t *testing.T) {
	t.Setenv("CREATECODE_RUN_TIMEOUT", "")
	if d := chatTimeoutFromEnv(); d != 0 {
		t.Fatalf("empty env = %v", d)
	}
	t.Setenv("CREATECODE_RUN_TIMEOUT", "10m")
	if d := chatTimeoutFromEnv(); d != 10*time.Minute {
		t.Fatalf("10m = %v", d)
	}
	t.Setenv("CREATECODE_RUN_TIMEOUT", "bogus")
	if d := chatTimeoutFromEnv(); d != 0 {
		t.Fatalf("invalid env = %v", d)
	}
	t.Setenv("CREATECODE_RUN_TIMEOUT", "48h")
	if d := chatTimeoutFromEnv(); d != maxChatTimeout {
		t.Fatalf("48h = %v, want clamped", d)
	}
}

func TestRetryTargetDecision(t *testing.T) {
	user := func(seq int, text string) session.StoredMessage {
		return session.StoredMessage{Seq: seq, Message: provider.Message{Role: provider.RoleUser, Content: text}}
	}
	assistant := func(seq int) session.StoredMessage {
		return session.StoredMessage{Seq: seq, Message: provider.Message{Role: provider.RoleAssistant, Content: "ok"}}
	}
	if seq, prompt, ok := retryTarget([]session.StoredMessage{user(0, "first"), assistant(1)}); ok {
		t.Fatalf("answered turn retried as %d %q", seq, prompt)
	}
	seq, prompt, ok := retryTarget([]session.StoredMessage{user(0, "first"), assistant(1), user(2, "second")})
	if !ok || seq != 2 || prompt != "second" {
		t.Fatalf("unfinished turn = %d %q %v", seq, prompt, ok)
	}
	seq, _, ok = retryTarget([]session.StoredMessage{user(0, "first"), assistant(1), user(2, "second"), session.StoredMessage{Seq: 3, Message: provider.Message{Role: provider.RoleTool, Content: "x"}}})
	if !ok || seq != 2 {
		t.Fatalf("interrupted tool turn = %d %v", seq, ok)
	}
	if _, _, ok := retryTarget(nil); ok {
		t.Fatal("empty session must not retry")
	}
}

func testChatUI(t *testing.T, st *session.Store, sessionID string) (*chatUI, *os.File) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "chat-out-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { out.Close() })
	term := cliui.New(os.Stdin, out, out)
	return &chatUI{
		ctx:       context.Background(),
		st:        st,
		cfg:       config.Config{Model: "m"},
		term:      term,
		out:       io.Discard,
		sessionID: sessionID,
		mode:      "build",
		model:     "m",
		plain:     true,
		build: func(model, mode, sessionID string, history []provider.Message) (*agent.Agent, error) {
			return agent.New(nil, model, "", nil, nil), nil
		},
	}, out
}

type blockingCompleter struct{}

func (blockingCompleter) Chat(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool) (*provider.ChatResponse, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestSendTimesOutAndKeepsSessionUsable(t *testing.T) {
	st, err := session.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.CreateProjectSession(context.Background(), "timeout", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	c, out := testChatUI(t, st, id)
	c.ag = agent.New(blockingCompleter{}, "m", "", nil, nil)
	c.timeout = 100 * time.Millisecond

	done := make(chan error, 1)
	go func() { done <- c.send("hello") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("send returned %v, want a handled timeout", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("send did not return after the turn timed out")
	}
	body, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "timed out after 100ms") || !strings.Contains(string(body), "/retry runs it again") {
		t.Fatalf("output = %q", string(body))
	}
	if c.busy {
		t.Fatal("busy must be cleared after a timeout")
	}
}

// flakyCompleter blocks until the turn deadline on its first call, then answers.
type flakyCompleter struct {
	calls   *int
	prompts *[]string
}

func (f flakyCompleter) Chat(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool) (*provider.ChatResponse, error) {
	*f.calls++
	for _, m := range messages {
		if m.Role == provider.RoleUser {
			*f.prompts = append(*f.prompts, m.Content)
		}
	}
	if *f.calls == 1 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	var resp provider.ChatResponse
	resp.Choices = []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "done"}, FinishReason: "stop"}}
	return &resp, nil
}

func TestRetryResendsTheTimedOutPrompt(t *testing.T) {
	st, err := session.Open(filepath.Join(t.TempDir(), "retry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.CreateProjectSession(context.Background(), "retry", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	c, out := testChatUI(t, st, id)
	calls, prompts := 0, []string{}
	c.ag = agent.New(flakyCompleter{calls: &calls, prompts: &prompts}, "m", "", nil, nil)
	c.timeout = 100 * time.Millisecond

	if err := c.send("fix the build"); err != nil {
		t.Fatalf("timed-out send: %v", err)
	}
	if stored, _ := st.Messages(context.Background(), id); len(stored) != 0 {
		t.Fatalf("a failed turn must not be stored, got %d messages", len(stored))
	}
	if err := c.retryLast(); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if calls != 2 {
		t.Fatalf("model calls = %d, want 2", calls)
	}
	if last := prompts[len(prompts)-1]; last != "fix the build" {
		t.Fatalf("retried prompt = %q", last)
	}
	stored, err := st.Messages(context.Background(), id)
	if err != nil || len(stored) != 2 {
		t.Fatalf("after retry want the prompt and reply stored once, got %d (%v)", len(stored), err)
	}
	if c.retryPrompt != "" {
		t.Fatal("a successful retry clears the pending prompt")
	}
	if err := c.retryLast(); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(out.Name())
	if !strings.Contains(string(body), "nothing to retry") {
		t.Fatalf("second retry should report nothing to retry, output = %q", string(body))
	}
}

func TestTurnIndicatorIsPausedBeforeQuestions(t *testing.T) {
	stopped := 0
	clear := setTurnIndicator(func() { stopped++ })
	pauseTurnIndicator()
	clear()
	pauseTurnIndicator()
	if stopped != 1 {
		t.Fatalf("indicator stops = %d, want 1 (only while registered)", stopped)
	}
}

func TestForkSessionSwitchesChat(t *testing.T) {
	st, err := session.Open(filepath.Join(t.TempDir(), "fork-chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	source, err := st.CreateProjectSession(ctx, "source", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, source, []provider.Message{
		{Role: provider.RoleUser, Content: "one"},
		{Role: provider.RoleAssistant, Content: "two"},
	}); err != nil {
		t.Fatal(err)
	}
	c, out := testChatUI(t, st, source)
	if err := c.forkSession(""); err != nil {
		t.Fatal(err)
	}
	if c.sessionID == source {
		t.Fatal("fork did not switch the chat to the new session")
	}
	sess, err := st.GetSession(ctx, c.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Title != "source (fork)" {
		t.Fatalf("title = %q", sess.Title)
	}
	body, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "forked →") {
		t.Fatalf("output = %q", string(body))
	}
}

type recordingApprover struct{ reasons []string }

func (r *recordingApprover) Approve(context.Context, string, json.RawMessage) (bool, error) {
	r.reasons = append(r.reasons, "")
	return true, nil
}

func (r *recordingApprover) ApproveWithReason(_ context.Context, _ string, _ json.RawMessage, reason string) (bool, error) {
	r.reasons = append(r.reasons, reason)
	return true, nil
}

func TestApprovalPromptEndsTheStreamedLineFirst(t *testing.T) {
	var out strings.Builder
	stream := newStreamWriter(&out)
	stream.Write("I'll run the tests")
	clear := setTurnIndicator(func() { stream.finish() })
	defer clear()
	next := &recordingApprover{}
	approver := indicatorPausingApprover{next: next}
	if _, err := approver.ApproveWithReason(context.Background(), "run_command", nil, "risky"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "  I'll run the tests\n" {
		t.Fatalf("stream output = %q, want the line ended before the prompt", out.String())
	}
	if _, err := approver.Approve(context.Background(), "run_command", nil); err != nil {
		t.Fatal(err)
	}
	if len(next.reasons) != 2 || next.reasons[0] != "risky" || next.reasons[1] != "" {
		t.Fatalf("delegated reasons = %q", next.reasons)
	}
}
