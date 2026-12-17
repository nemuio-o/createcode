package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func isolateProviderTestEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	t.Setenv("CREATECODE_API_KEYS", "")
	return dir
}

func decodeRequestBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Errorf("read body: %v", err)
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Errorf("decode body %q: %v", raw, err)
	}
	return out
}

func TestChatAdaptsReasoningEffortOncePerClient(t *testing.T) {
	isolateProviderTestEnv(t)
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := decodeRequestBody(t, r)
		bodies = append(bodies, body)
		if _, ok := body["reasoning_effort"]; ok {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"reasoning_effort is not supported"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k")
	if _, err := c.ChatWithOptions(context.Background(), "m", []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{Effort: "high"}); err != nil {
		t.Fatalf("first chat: %v", err)
	}
	if len(bodies) != 2 {
		t.Fatalf("calls = %d, want 2", len(bodies))
	}
	if bodies[0]["reasoning_effort"] != "high" {
		t.Fatalf("first request effort = %v", bodies[0]["reasoning_effort"])
	}
	if _, ok := bodies[1]["reasoning_effort"]; ok {
		t.Fatalf("retried request still sent reasoning_effort: %v", bodies[1])
	}
	if _, err := c.ChatWithOptions(context.Background(), "m", []Message{{Role: RoleUser, Content: "again"}}, nil, ChatOptions{Effort: "high"}); err != nil {
		t.Fatalf("second chat: %v", err)
	}
	if len(bodies) != 3 {
		t.Fatalf("calls = %d, want 3 (adaptation remembered)", len(bodies))
	}
	if _, ok := bodies[2]["reasoning_effort"]; ok {
		t.Fatalf("later request sent reasoning_effort: %v", bodies[2])
	}
}

func TestChatDoesNotRepeatTheSameAdaptationRetry(t *testing.T) {
	isolateProviderTestEnv(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = decodeRequestBody(t, r)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"reasoning effort invalid"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "k")
	if _, err := c.ChatWithOptions(context.Background(), "m", nil, nil, ChatOptions{Effort: "low"}); err == nil {
		t.Fatal("expected error")
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2 (one retry only)", calls)
	}
}

func TestStreamAdaptsStreamOptions(t *testing.T) {
	isolateProviderTestEnv(t)
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := decodeRequestBody(t, r)
		bodies = append(bodies, body)
		if _, ok := body["stream_options"]; ok {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":"stream_options is invalid"}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	c := New(srv.URL, "k")
	resp, err := c.ChatStreamResponse(context.Background(), "m", nil, nil, ChatOptions{}, nil)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if resp.Choices[0].Message.Content != "ok" || len(bodies) != 2 {
		t.Fatalf("content=%q calls=%d", resp.Choices[0].Message.Content, len(bodies))
	}
	if _, ok := bodies[1]["stream_options"]; ok {
		t.Fatalf("retried stream still sent stream_options: %v", bodies[1])
	}
}

func TestChatAdaptsReasoningContentAndCapturesReasoning(t *testing.T) {
	isolateProviderTestEnv(t)
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := decodeRequestBody(t, r)
		bodies = append(bodies, body)
		messages, _ := body["messages"].([]any)
		for _, item := range messages {
			message, _ := item.(map[string]any)
			if message["role"] == "assistant" {
				if _, ok := message["reasoning_content"]; !ok {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"reasoning_content is required for assistant messages"}`))
					return
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"answer","reasoning_content":"captured"}}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "k")
	messages := []Message{
		{Role: RoleUser, Content: "q"},
		{Role: RoleAssistant, Content: "a", Reasoning: "earlier"},
	}
	resp, err := c.Chat(context.Background(), "m", messages, nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if len(bodies) != 2 {
		t.Fatalf("calls = %d, want 2", len(bodies))
	}
	if strings.Contains(resp.Choices[0].Message.Content, "captured") {
		t.Fatal("reasoning leaked into content")
	}
	if resp.Choices[0].Message.Reasoning != "captured" {
		t.Fatalf("reasoning = %q", resp.Choices[0].Message.Reasoning)
	}
	retried := bodies[1]["messages"].([]any)[1].(map[string]any)
	if retried["reasoning_content"] != "earlier" {
		t.Fatalf("retried reasoning_content = %v", retried["reasoning_content"])
	}
	next := make([]Message, len(messages))
	copy(next, messages)
	next[1].Reasoning = ""
	if _, err := c.Chat(context.Background(), "m", next, nil); err != nil {
		t.Fatalf("later chat: %v", err)
	}
	last := bodies[len(bodies)-1]["messages"].([]any)[1].(map[string]any)
	value, ok := last["reasoning_content"]
	if !ok || value != "" {
		t.Fatalf("later reasoning_content = %v, present=%v", value, ok)
	}
}

func TestChatWithoutAdaptationNeverSendsReasoningContent(t *testing.T) {
	isolateProviderTestEnv(t)
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = decodeRequestBody(t, r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok","reasoning":"hidden"}}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "k")
	resp, err := c.Chat(context.Background(), "m", []Message{{Role: RoleAssistant, Content: "a", Reasoning: "secret"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Choices[0].Message.Reasoning != "hidden" {
		t.Fatalf("reasoning = %q", resp.Choices[0].Message.Reasoning)
	}
	message := body["messages"].([]any)[0].(map[string]any)
	if _, ok := message["reasoning_content"]; ok {
		t.Fatalf("reasoning_content was sent without adaptation: %v", message)
	}
}

func TestChatStreamCapturesReasoning(t *testing.T) {
	isolateProviderTestEnv(t)
	sse := "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"step \"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"reasoning\":\"two\",\"content\":\"answer\"}}]}\n\n" +
		"data: [DONE]\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sse))
	}))
	defer srv.Close()
	resp, err := New(srv.URL, "k").ChatStreamResponse(context.Background(), "m", nil, nil, ChatOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	message := resp.Choices[0].Message
	if message.Content != "answer" || message.Reasoning != "step two" {
		t.Fatalf("message = %+v", message)
	}
	raw, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "reasoning") || strings.Contains(string(raw), "step two") {
		t.Fatalf("reasoning leaked into persisted JSON: %s", raw)
	}
}

func TestOpenCodeSessionHeaderIsPerClient(t *testing.T) {
	isolateProviderTestEnv(t)
	for _, host := range []string{"https://opencode.ai/inference/openai/v1", "https://api.opencode.ai/v1"} {
		if !isOpenCodeHost(host) {
			t.Fatalf("isOpenCodeHost(%q) = false", host)
		}
	}
	if isOpenCodeHost("https://example.com/opencode.ai") || isOpenCodeHost("https://notopencode.ai/v1") {
		t.Fatal("non-openCode host matched")
	}
	a := NewWithKeys("https://opencode.ai/inference/openai/v1", nil)
	b := NewWithKeys("https://opencode.ai/inference/openai/v1", nil)
	if a.opencodeSession == "" || a.opencodeSession == b.opencodeSession {
		t.Fatalf("sessions = %q / %q", a.opencodeSession, b.opencodeSession)
	}
	req := httptest.NewRequest(http.MethodPost, "https://opencode.ai/chat/completions", nil)
	a.setCompatibilityHeaders(req)
	if got := req.Header.Get("x-opencode-session"); got != a.opencodeSession {
		t.Fatalf("header = %q, want %q", got, a.opencodeSession)
	}
	other := NewWithKeys("https://example.com/v1", nil)
	req = httptest.NewRequest(http.MethodPost, "https://example.com/chat/completions", nil)
	other.setCompatibilityHeaders(req)
	if req.Header.Get("x-opencode-session") != "" {
		t.Fatal("non-openCode client set x-opencode-session")
	}
}
