package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/testenv"
)

type taskStubTool struct{ name string }

func (s taskStubTool) Name() string                { return s.name }
func (s taskStubTool) Description() string         { return "stub" }
func (s taskStubTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (s taskStubTool) RequiresApproval() bool      { return false }
func (s taskStubTool) Run(context.Context, json.RawMessage) (Result, error) {
	return Result{}, nil
}

func isolateAgentHome(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	testenv.DisableGoTelemetry(t)
}

func taskHistory(n int) []provider.Message {
	msgs := make([]provider.Message, n)
	for i := range msgs {
		role := provider.RoleUser
		if i%2 == 1 {
			role = provider.RoleAssistant
		}
		msgs[i] = provider.Message{Role: role, Content: fmt.Sprintf("m%d", i)}
	}
	return msgs
}

func TestTaskToolDefaultContextNone(t *testing.T) {
	historyCalls := 0
	var got TaskRequest
	tk := TaskTool{
		Runner: func(_ context.Context, req TaskRequest) (string, error) {
			got = req
			return "done", nil
		},
		ParentHistory: func() []provider.Message {
			historyCalls++
			return taskHistory(5)
		},
	}
	res, err := tk.Run(context.Background(), json.RawMessage(`{"prompt":"work"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "done" {
		t.Fatalf("Output = %q", res.Output)
	}
	if got.Context != ContextNone || got.History != nil || historyCalls != 0 {
		t.Fatalf("default request = %+v, historyCalls = %d", got, historyCalls)
	}
}

func TestTaskToolCarriesParentRunIdentity(t *testing.T) {
	var got TaskRequest
	tk := TaskTool{Runner: func(_ context.Context, req TaskRequest) (string, error) {
		got = req
		return "done", nil
	}}
	ctx := WithParentRun(context.Background(), "ses_parent", "run_parent")
	if _, err := tk.Run(ctx, json.RawMessage(`{"prompt":"work"}`)); err != nil {
		t.Fatal(err)
	}
	if got.SessionID != "ses_parent" || got.ParentRunID != "run_parent" {
		t.Fatalf("parent identity = %q/%q", got.SessionID, got.ParentRunID)
	}
}

func TestTaskToolResolvesPersona(t *testing.T) {
	isolateAgentHome(t)
	ws := mustWS(t)
	var got TaskRequest
	tk := TaskTool{
		WS: ws,
		Runner: func(_ context.Context, req TaskRequest) (string, error) {
			got = req
			return "", nil
		},
	}
	if _, err := tk.Run(context.Background(), json.RawMessage(`{"prompt":"work","agent":"reviewer"}`)); err != nil {
		t.Fatal(err)
	}
	if got.Persona == nil || got.Persona.Name != "reviewer" || got.Persona.System == "" {
		t.Fatalf("persona = %+v", got.Persona)
	}
}

func TestTaskToolUnknownPersona(t *testing.T) {
	isolateAgentHome(t)
	ws := mustWS(t)
	called := false
	tk := TaskTool{
		WS: ws,
		Runner: func(context.Context, TaskRequest) (string, error) {
			called = true
			return "", nil
		},
	}
	if _, err := tk.Run(context.Background(), json.RawMessage(`{"prompt":"work","agent":"nope"}`)); err == nil {
		t.Fatal("expected an unknown persona error")
	} else if !strings.Contains(err.Error(), "unknown persona") {
		t.Fatalf("err = %v", err)
	}
	if called {
		t.Fatal("runner must not run for an unknown persona")
	}
}

func TestTaskToolContextModesLimitAndCopy(t *testing.T) {
	parent := taskHistory(25)
	parent[5].ToolCalls = []provider.ToolCall{{ID: "1", Function: provider.FunctionCall{Name: "read"}}}
	parent[6].ToolCalls = []provider.ToolCall{{ID: "2", Function: provider.FunctionCall{Name: "grep"}}}
	for _, mode := range []string{ContextReference, ContextFork} {
		var got TaskRequest
		tk := TaskTool{
			Runner: func(_ context.Context, req TaskRequest) (string, error) {
				got = req
				return "", nil
			},
			ParentHistory: func() []provider.Message { return parent },
		}
		raw, _ := json.Marshal(map[string]string{"prompt": "work", "agent": "reviewer", "context": mode})
		if _, err := tk.Run(context.Background(), raw); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if got.Agent != "reviewer" || got.Context != mode {
			t.Fatalf("%s: request = %+v", mode, got)
		}
		if len(got.History) != DefaultContextMessages {
			t.Fatalf("%s: history len = %d", mode, len(got.History))
		}
		if got.History[0].Content != "m5" || got.History[len(got.History)-1].Content != "m24" {
			t.Fatalf("%s: history window = %q..%q", mode, got.History[0].Content, got.History[len(got.History)-1].Content)
		}
		got.History[0].Content = "changed"
		got.History[0].ToolCalls[0].Function.Name = "changed"
		if parent[5].Content != "m5" || parent[5].ToolCalls[0].Function.Name != "read" {
			t.Fatalf("%s: parent history was mutated", mode)
		}
	}
}

func TestTaskToolContextMessagesCap(t *testing.T) {
	var got TaskRequest
	tk := TaskTool{
		Runner: func(_ context.Context, req TaskRequest) (string, error) {
			got = req
			return "", nil
		},
		ParentHistory:   func() []provider.Message { return taskHistory(10) },
		ContextMessages: 3,
	}
	if _, err := tk.Run(context.Background(), json.RawMessage(`{"prompt":"work","context":"fork"}`)); err != nil {
		t.Fatal(err)
	}
	if len(got.History) != 3 || got.History[0].Content != "m7" {
		t.Fatalf("history = %+v", got.History)
	}
}

func TestTaskToolRejectsUnknownContext(t *testing.T) {
	tk := TaskTool{Runner: func(context.Context, TaskRequest) (string, error) { return "", nil }}
	if _, err := tk.Run(context.Background(), json.RawMessage(`{"prompt":"work","context":"everything"}`)); err == nil {
		t.Fatal("expected an error for an unknown context mode")
	}
}

func TestRegistryOnly(t *testing.T) {
	reg := NewRegistry(taskStubTool{name: "read"}, taskStubTool{name: "write"}, taskStubTool{name: "grep"})
	got := reg.Only([]string{"read", "grep", "missing", "read"})
	names := got.Names()
	if len(names) != 2 || names[0] != "grep" || names[1] != "read" {
		t.Fatalf("Only = %v", names)
	}
	if _, ok := reg.Get("write"); !ok {
		t.Fatal("Only mutated the source registry")
	}
}
