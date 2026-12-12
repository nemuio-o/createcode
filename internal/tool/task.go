package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nemuio-o/createcode/internal/agentdef"
	"github.com/nemuio-o/createcode/internal/provider"
)

const DefaultContextMessages = 20

const (
	ContextNone      = "none"
	ContextReference = "reference"
	ContextFork      = "fork"
)

type TaskRequest struct {
	Prompt      string
	Agent       string
	Persona     *agentdef.Def
	Context     string
	History     []provider.Message
	SessionID   string
	ParentRunID string
}

type taskParentKey struct{}

func WithParentRun(ctx context.Context, sessionID, parentRunID string) context.Context {
	return context.WithValue(ctx, taskParentKey{}, TaskRequest{SessionID: sessionID, ParentRunID: parentRunID})
}

func taskParentFromContext(ctx context.Context) (sessionID, parentRunID string) {
	parent, _ := ctx.Value(taskParentKey{}).(TaskRequest)
	return parent.SessionID, parent.ParentRunID
}

type TaskTool struct {
	WS     *Workspace
	Runner func(ctx context.Context, req TaskRequest) (string, error)

	ParentHistory func() []provider.Message

	ContextMessages int
}

func (TaskTool) Name() string { return "task" }
func (TaskTool) Description() string {
	return "Delegate a self-contained sub-task to a fresh sub-agent and return its final answer. Use agent to pick a persona and context to share the parent conversation (none, reference or fork)."
}
func (TaskTool) RequiresApproval() bool { return false }
func (TaskTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"prompt":{"type":"string"},"agent":{"type":"string","description":"persona name resolved from project, then user, then builtin definitions"},"context":{"type":"string","enum":["none","reference","fork"],"default":"none","description":"none: task only; reference: read-only parent history prefix; fork: copy parent history into an independent sub-agent"}},"required":["prompt"]}`)
}

func (t TaskTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Prompt  string `json:"prompt"`
		Agent   string `json:"agent"`
		Context string `json:"context"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	if t.Runner == nil {
		return Result{}, fmt.Errorf("sub-agent runner is not configured")
	}
	mode := strings.TrimSpace(a.Context)
	if mode == "" {
		mode = ContextNone
	}
	switch mode {
	case ContextNone, ContextReference, ContextFork:
	default:
		return Result{}, fmt.Errorf("task: context must be %q, %q or %q", ContextNone, ContextReference, ContextFork)
	}
	sessionID, parentRunID := taskParentFromContext(ctx)
	req := TaskRequest{
		Prompt: a.Prompt, Agent: strings.TrimSpace(a.Agent), Context: mode,
		SessionID: sessionID, ParentRunID: parentRunID,
	}
	if req.Agent != "" {
		root := ""
		if t.WS != nil {
			root = t.WS.Root
		}
		def, err := agentdef.Resolve(root, req.Agent)
		if err != nil {
			return Result{}, err
		}
		req.Persona = &def
	}
	if mode != ContextNone && t.ParentHistory != nil {
		req.History = copyMessages(lastMessages(t.ParentHistory(), t.contextMessages()))
	}
	out, err := t.Runner(ctx, req)
	if err != nil {
		return Result{}, err
	}
	return Result{Title: "task", Output: out}, nil
}

func (t TaskTool) contextMessages() int {
	if t.ContextMessages <= 0 {
		return DefaultContextMessages
	}
	return t.ContextMessages
}

func lastMessages(msgs []provider.Message, n int) []provider.Message {
	if len(msgs) <= n {
		return msgs
	}
	return msgs[len(msgs)-n:]
}

func copyMessages(msgs []provider.Message) []provider.Message {
	out := make([]provider.Message, len(msgs))
	copy(out, msgs)
	for i := range out {
		out[i].Parts = append([]provider.ContentPart(nil), msgs[i].Parts...)
		out[i].ToolCalls = append([]provider.ToolCall(nil), msgs[i].ToolCalls...)
	}
	return out
}
