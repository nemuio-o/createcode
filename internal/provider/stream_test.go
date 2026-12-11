package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChatWithOptionsSendsEffort(t *testing.T) {
	var got map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer ts.Close()
	c := New(ts.URL, "key")
	resp, err := c.ChatWithOptions(context.Background(), "m", []Message{{Role: RoleUser, Content: "x"}}, nil, ChatOptions{Effort: "high"})
	if err != nil || len(resp.Choices) == 0 {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
	if got["reasoning_effort"] != "high" {
		t.Fatalf("reasoning_effort = %v, want high", got["reasoning_effort"])
	}
	// Empty effort is omitted (reset the map: Unmarshal merges into it).
	got = map[string]any{}
	_, _ = c.ChatWithOptions(context.Background(), "m", nil, nil, ChatOptions{})
	if _, ok := got["reasoning_effort"]; ok {
		t.Fatalf("empty effort should be omitted, got %v", got["reasoning_effort"])
	}
}

func TestChatStreamParsesSSE(t *testing.T) {
	sse := "data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\n\n" +
		"data: [DONE]\n\n"
	var gotEffort map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotEffort)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer ts.Close()

	c := New(ts.URL, "")
	var sb strings.Builder
	var usage *Usage
	err := c.ChatStream(context.Background(), "m", nil, nil, ChatOptions{Effort: "low", IncludeUsage: true}, func(d ChatDelta) {
		sb.WriteString(d.Content)
		if d.Usage != nil {
			usage = d.Usage
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if sb.String() != "Hello" {
		t.Fatalf("content = %q, want Hello", sb.String())
	}
	if usage == nil || usage.TotalTokens != 5 {
		t.Fatalf("usage = %+v", usage)
	}
	if gotEffort["reasoning_effort"] != "low" || gotEffort["stream"] != true {
		t.Fatalf("request = %v", gotEffort)
	}
	so, _ := gotEffort["stream_options"].(map[string]any)
	if so == nil || so["include_usage"] != true {
		t.Fatalf("stream_options = %v", gotEffort["stream_options"])
	}
}

func TestChatStreamParsesFinishReason(t *testing.T) {
	sse := "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"},\"finish_reason\":\"length\"}]}\n\n" +
		"data: [DONE]\n\n"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer ts.Close()

	var sb strings.Builder
	var finish string
	err := New(ts.URL, "").ChatStream(context.Background(), "m", nil, nil, ChatOptions{}, func(d ChatDelta) {
		sb.WriteString(d.Content)
		if d.FinishReason != "" {
			finish = d.FinishReason
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if sb.String() != "partial" {
		t.Fatalf("content = %q, want partial", sb.String())
	}
	if finish != "length" {
		t.Fatalf("finish reason = %q, want length", finish)
	}
}

func TestChatStreamCancelReturnsContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	}))
	defer ts.Close()
	err := New(ts.URL, "").ChatStream(ctx, "m", nil, nil, ChatOptions{}, func(d ChatDelta) {
		if d.Content != "" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestChatStreamHTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer ts.Close()
	err := New(ts.URL, "").ChatStream(context.Background(), "m", nil, nil, ChatOptions{}, func(ChatDelta) {})
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v, want 500", err)
	}
}

func TestChatStreamResponseAccumulatesContent(t *testing.T) {
	sse := "data: {\"id\":\"resp_1\",\"model\":\"m\",\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"lo\"},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\n\n" +
		"data: [DONE]\n\n"
	var got map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer ts.Close()

	var deltas []string
	resp, err := New(ts.URL, "").ChatStreamResponse(context.Background(), "m", nil, nil, ChatOptions{}, func(text string) {
		deltas = append(deltas, text)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("choices = %+v", resp.Choices)
	}
	choice := resp.Choices[0]
	if choice.Message.Content != "Hello" || choice.Message.Role != RoleAssistant {
		t.Fatalf("message = %+v, want Hello", choice.Message)
	}
	if choice.FinishReason != "stop" {
		t.Fatalf("finish reason = %q, want stop", choice.FinishReason)
	}
	if resp.Usage.TotalTokens != 5 || resp.ID != "resp_1" || resp.Model != "m" {
		t.Fatalf("response = %+v", resp)
	}
	if strings.Join(deltas, "") != "Hello" || len(deltas) != 2 {
		t.Fatalf("deltas = %v, want two text fragments", deltas)
	}
	so, _ := got["stream_options"].(map[string]any)
	if so == nil || so["include_usage"] != true {
		t.Fatalf("stream_options = %v, include_usage must be set", got["stream_options"])
	}
}

func TestChatStreamResponseAssemblesToolCalls(t *testing.T) {
	sse := "data: {\"choices\":[{\"delta\":{\"content\":\"checking\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":1,\"id\":\"call_b\",\"type\":\"function\",\"function\":{\"name\":\"second\",\"arguments\":\"{\\\"b\\\":\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_a\",\"type\":\"function\",\"function\":{\"name\":\"first\",\"arguments\":\"{\\\"a\\\":\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":1,\"function\":{\"arguments\":\"2}\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"1}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer ts.Close()

	resp, err := New(ts.URL, "").ChatStreamResponse(context.Background(), "m", nil, nil, ChatOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("choices = %+v", resp.Choices)
	}
	msg := resp.Choices[0].Message
	if msg.Content != "checking" || resp.Choices[0].FinishReason != "tool_calls" {
		t.Fatalf("message = %+v finish = %q", msg, resp.Choices[0].FinishReason)
	}
	if len(msg.ToolCalls) != 2 {
		t.Fatalf("tool calls = %+v, want 2", msg.ToolCalls)
	}
	if msg.ToolCalls[0].ID != "call_a" || msg.ToolCalls[0].Function.Name != "first" || msg.ToolCalls[0].Function.Arguments != `{"a":1}` {
		t.Fatalf("first call = %+v", msg.ToolCalls[0])
	}
	if msg.ToolCalls[1].ID != "call_b" || msg.ToolCalls[1].Function.Name != "second" || msg.ToolCalls[1].Function.Arguments != `{"b":2}` {
		t.Fatalf("second call = %+v", msg.ToolCalls[1])
	}
	if msg.ToolCalls[0].Type != "function" {
		t.Fatalf("tool call type = %q", msg.ToolCalls[0].Type)
	}
}

func TestChatStreamResponseHTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer ts.Close()
	resp, err := New(ts.URL, "").ChatStreamResponse(context.Background(), "m", nil, nil, ChatOptions{}, nil)
	if resp != nil || err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("resp = %+v err = %v, want 500", resp, err)
	}
}

func TestChatStreamResponseCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	}))
	defer ts.Close()
	_, err := New(ts.URL, "").ChatStreamResponse(ctx, "m", nil, nil, ChatOptions{}, func(text string) {
		if text != "" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestChatStreamResponseWithoutChoicesFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c := New(srv.URL, "k")
	if _, err := c.ChatStreamResponse(context.Background(), "m", []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{}, nil); err == nil || !strings.Contains(err.Error(), "no choices") {
		t.Fatalf("want the same no-choices error as ChatWithOptions, got %v", err)
	}
}
func TestChatStreamResponseDoesNotRepeatAResentToolName(t *testing.T) {
	sse := "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_a\",\"type\":\"function\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"name\":\"read_file\",\"arguments\":\"\\\"a.go\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer ts.Close()

	resp, err := New(ts.URL, "").ChatStreamResponse(context.Background(), "m", nil, nil, ChatOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := resp.Choices[0].Message.ToolCalls
	if len(calls) != 1 || calls[0].Function.Name != "read_file" || calls[0].Function.Arguments != `{"path":"a.go"}` {
		t.Fatalf("tool calls = %+v", calls)
	}
}
