package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

type fakeStreamClient struct {
	responses  []*provider.ChatResponse
	texts      [][]string
	index      int
	streamCall int
	chatCall   int
}

func (f *fakeStreamClient) next() *provider.ChatResponse {
	if f.index >= len(f.responses) {
		return nil
	}
	resp := f.responses[f.index]
	f.index++
	return resp
}

func (f *fakeStreamClient) Chat(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool) (*provider.ChatResponse, error) {
	f.chatCall++
	return f.next(), nil
}

func (f *fakeStreamClient) ChatStreamResponse(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool, opts provider.ChatOptions, onText func(string)) (*provider.ChatResponse, error) {
	f.streamCall++
	resp := f.next()
	if f.index-1 < len(f.texts) && onText != nil {
		for _, text := range f.texts[f.index-1] {
			onText(text)
		}
	}
	return resp, nil
}

func assistantResponse(content string, calls ...provider.ToolCall) *provider.ChatResponse {
	msg := provider.Message{Role: provider.RoleAssistant, Content: content, ToolCalls: calls}
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: msg}}}
}

type echoTool struct {
	runs int
}

func (t *echoTool) Name() string                { return "echo" }
func (t *echoTool) Description() string         { return "echo" }
func (t *echoTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t *echoTool) RequiresApproval() bool      { return false }
func (t *echoTool) Run(ctx context.Context, args json.RawMessage) (tool.Result, error) {
	t.runs++
	return tool.Result{Title: "echo", Output: "ok"}, nil
}

func TestAgentStreamsTextDeltasToHandler(t *testing.T) {
	client := &fakeStreamClient{
		responses: []*provider.ChatResponse{assistantResponse("Hello there")},
		texts:     [][]string{{"Hello ", "there"}},
	}
	ag := New(client, "m", "", nil, nil)
	var got []string
	ag.SetStreamHandler(func(text string) { got = append(got, text) })

	reply, err := ag.Run(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	if reply != "Hello there" {
		t.Fatalf("reply = %q", reply)
	}
	if client.streamCall != 1 || client.chatCall != 0 {
		t.Fatalf("stream = %d chat = %d, want the stream path", client.streamCall, client.chatCall)
	}
	if strings.Join(got, "") != "Hello there" {
		t.Fatalf("handler got %v", got)
	}
}

func TestAgentStreamsTextAndRunsToolCalls(t *testing.T) {
	call := provider.ToolCall{ID: "call_1", Type: "function", Function: provider.FunctionCall{Name: "echo", Arguments: "{}"}}
	client := &fakeStreamClient{
		responses: []*provider.ChatResponse{
			assistantResponse("working", call),
			assistantResponse("done"),
		},
		texts: [][]string{{"working"}, {"done"}},
	}
	echo := &echoTool{}
	ag := New(client, "m", "", tool.NewRegistry(echo), nil)
	var got []string
	ag.SetStreamHandler(func(text string) { got = append(got, text) })

	reply, err := ag.Run(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	if reply != "done" {
		t.Fatalf("reply = %q", reply)
	}
	if echo.runs != 1 {
		t.Fatalf("tool runs = %d, want 1", echo.runs)
	}
	if strings.Join(got, "") != "working\ndone" {
		t.Fatalf("handler got %q, want a newline between text blocks", strings.Join(got, ""))
	}
}

func TestAgentUsesPlainCompleterWithoutHandler(t *testing.T) {
	client := &fakeStreamClient{
		responses: []*provider.ChatResponse{assistantResponse("plain")},
		texts:     [][]string{{"plain"}},
	}
	ag := New(client, "m", "", nil, nil)
	reply, err := ag.Run(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	if reply != "plain" {
		t.Fatalf("reply = %q", reply)
	}
	if client.chatCall != 1 || client.streamCall != 0 {
		t.Fatalf("chat = %d stream = %d, want the plain path", client.chatCall, client.streamCall)
	}
}

func TestAgentStreamHandlerResetsBetweenRuns(t *testing.T) {
	client := &fakeStreamClient{
		responses: []*provider.ChatResponse{
			assistantResponse("one"),
			assistantResponse("two"),
		},
		texts: [][]string{{"one"}, {"two"}},
	}
	ag := New(client, "m", "", nil, nil)
	var got []string
	ag.SetStreamHandler(func(text string) { got = append(got, text) })
	if _, err := ag.Run(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := ag.Run(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "") != "onetwo" {
		t.Fatalf("handler got %q, want no separator between runs", strings.Join(got, ""))
	}
}
