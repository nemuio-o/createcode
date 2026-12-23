package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

const commandCodeBase = "https://api.commandcode.ai/provider/v1"

type captureTransport struct {
	mu      sync.Mutex
	headers []http.Header
	paths   []string
	reply   func(*http.Request) *http.Response
}

func (t *captureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.mu.Lock()
	t.headers = append(t.headers, r.Header.Clone())
	t.paths = append(t.paths, r.URL.Path)
	t.mu.Unlock()
	if r.Body != nil {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
	}
	return t.reply(r), nil
}

func (t *captureTransport) sessionIDs() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.headers))
	for _, h := range t.headers {
		out = append(out, h.Get(CommandCodeSessionHeader))
	}
	return out
}

func jsonReply(body string) func(*http.Request) *http.Response {
	return func(r *http.Request) *http.Response {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}
	}
}

func sseReply(body string) func(*http.Request) *http.Response {
	return func(r *http.Request) *http.Response {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}
	}
}

const openAIReply = `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`

func TestIsCommandCodeHost(t *testing.T) {
	for _, raw := range []string{commandCodeBase, "https://commandcode.ai/inference/v1", "https://API.CommandCode.ai/provider"} {
		if !isCommandCodeHost(raw) {
			t.Fatalf("isCommandCodeHost(%q) = false", raw)
		}
	}
	for _, raw := range []string{"https://example.com/commandcode.ai", "https://notcommandcode.ai/v1", "https://api.deepseek.com", ""} {
		if isCommandCodeHost(raw) {
			t.Fatalf("isCommandCodeHost(%q) = true", raw)
		}
	}
}

func TestCommandCodeChatSendsSessionHeader(t *testing.T) {
	isolateProviderTestEnv(t)
	transport := &captureTransport{reply: jsonReply(openAIReply)}
	c := NewWithKeys(commandCodeBase, []string{"k"})
	c.HTTP = &http.Client{Transport: transport}

	for i := 0; i < 2; i++ {
		if _, err := c.Chat(context.Background(), "deepseek/deepseek-v4.1-flash", []Message{{Role: RoleUser, Content: "hi"}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	ids := transport.sessionIDs()
	if len(ids) != 2 || ids[0] == "" || ids[0] != ids[1] {
		t.Fatalf("session ids = %q, want one stable id per client", ids)
	}
	if !validSessionID(ids[0]) {
		t.Fatalf("generated id %q is not printable ASCII up to 256 characters", ids[0])
	}
	if got := transport.paths[0]; got != "/provider/v1/chat/completions" {
		t.Fatalf("path = %q", got)
	}

	other := NewWithKeys(commandCodeBase, []string{"k"})
	if other.commandcodeSession == c.commandcodeSession {
		t.Fatal("two clients share a generated session id")
	}
}

func TestCommandCodeSessionComesFromConversation(t *testing.T) {
	isolateProviderTestEnv(t)
	transport := &captureTransport{reply: jsonReply(openAIReply)}
	ctx := WithSessionID(context.Background(), "ses_conversation_1")
	for i := 0; i < 2; i++ {
		// A new client per turn, as the server does, must still reuse the
		// conversation's id.
		c := NewWithKeys(commandCodeBase, []string{"k"})
		c.HTTP = &http.Client{Transport: transport}
		if _, err := c.Chat(ctx, "m", []Message{{Role: RoleUser, Content: "hi"}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range transport.sessionIDs() {
		if id != "ses_conversation_1" {
			t.Fatalf("session ids = %q", transport.sessionIDs())
		}
	}
}

func TestCommandCodeSessionFallsBackForUnusableIDs(t *testing.T) {
	isolateProviderTestEnv(t)
	transport := &captureTransport{reply: jsonReply(openAIReply)}
	c := NewWithKeys(commandCodeBase, []string{"k"})
	c.HTTP = &http.Client{Transport: transport}
	parent := WithSessionID(context.Background(), "ses_parent")
	for _, ctx := range []context.Context{
		WithSessionID(parent, ""),
		WithSessionID(context.Background(), "セッション"),
		WithSessionID(context.Background(), "bad\nid"),
		WithSessionID(context.Background(), strings.Repeat("a", maxSessionIDLength+1)),
	} {
		if _, err := c.Chat(ctx, "m", []Message{{Role: RoleUser, Content: "hi"}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range transport.sessionIDs() {
		if id != c.commandcodeSession {
			t.Fatalf("session ids = %q, want fallback %q", transport.sessionIDs(), c.commandcodeSession)
		}
	}
	if !validSessionID(strings.Repeat("a", maxSessionIDLength)) {
		t.Fatal("a 256-character id must be accepted")
	}
}

func TestCommandCodeStreamSendsSessionHeader(t *testing.T) {
	isolateProviderTestEnv(t)
	transport := &captureTransport{reply: sseReply("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")}
	c := NewWithKeys(commandCodeBase, []string{"k"})
	c.HTTP = &http.Client{Transport: transport}
	ctx := WithSessionID(context.Background(), "ses_stream")
	if _, err := c.ChatStreamResponse(ctx, "m", []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if ids := transport.sessionIDs(); len(ids) != 1 || ids[0] != "ses_stream" {
		t.Fatalf("session ids = %q", ids)
	}
}

func TestCommandCodeAnthropicSendsSessionHeader(t *testing.T) {
	isolateProviderTestEnv(t)
	transport := &captureTransport{reply: jsonReply(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)}
	c := NewAnthropicWithKeys("https://api.commandcode.ai/provider", []string{"k"})
	c.HTTP = &http.Client{Transport: transport}
	ctx := WithSessionID(context.Background(), "ses_claude")
	if _, err := c.Chat(ctx, "claude-sonnet-5-5", []Message{{Role: RoleUser, Content: "hi"}}, nil); err != nil {
		t.Fatal(err)
	}
	if ids := transport.sessionIDs(); len(ids) != 1 || ids[0] != "ses_claude" {
		t.Fatalf("session ids = %q", ids)
	}
	if got := transport.paths[0]; got != "/provider/v1/messages" {
		t.Fatalf("path = %q", got)
	}
}

func TestOtherProvidersDoNotGetCommandCodeHeader(t *testing.T) {
	isolateProviderTestEnv(t)
	ctx := WithSessionID(context.Background(), "ses_private")

	openai := &captureTransport{reply: jsonReply(openAIReply)}
	c := NewWithKeys("https://api.deepseek.com/v1", []string{"k"})
	c.HTTP = &http.Client{Transport: openai}
	if _, err := c.Chat(ctx, "m", []Message{{Role: RoleUser, Content: "hi"}}, nil); err != nil {
		t.Fatal(err)
	}

	anthropic := &captureTransport{reply: jsonReply(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)}
	a := NewAnthropicWithKeys(defaultAnthropicBaseURL, []string{"k"})
	a.HTTP = &http.Client{Transport: anthropic}
	if _, err := a.Chat(ctx, "claude-sonnet-5-5", []Message{{Role: RoleUser, Content: "hi"}}, nil); err != nil {
		t.Fatal(err)
	}

	for _, id := range append(openai.sessionIDs(), anthropic.sessionIDs()...) {
		if id != "" {
			t.Fatalf("non-Command Code provider received %s = %q", CommandCodeSessionHeader, id)
		}
	}
}
