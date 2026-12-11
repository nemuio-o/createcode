package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateKeyAudit(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit", "keys.log")
	t.Setenv("CREATECODE_KEY_AUDIT", path)
	t.Setenv("CREATECODE_API_KEYS", "")
	return path
}

func readAudit(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	return string(data)
}

func TestChatRotatesOnUnauthorizedAndAudits(t *testing.T) {
	audit := isolateKeyAudit(t)
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		seen = append(seen, auth)
		if auth == "Bearer sk-first-1111" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "ok"}}},
		})
	}))
	defer srv.Close()

	client := NewWithKeys(srv.URL, []string{"sk-first-1111", "sk-second-2222"})
	resp, err := client.Chat(context.Background(), "m", nil, nil)
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if resp.Choices[0].Message.Content != "ok" {
		t.Fatalf("content = %q", resp.Choices[0].Message.Content)
	}
	if len(seen) != 2 || seen[0] != "Bearer sk-first-1111" || seen[1] != "Bearer sk-second-2222" {
		t.Fatalf("auth headers = %v", seen)
	}
	log := readAudit(t, audit)
	if !strings.Contains(log, "provider=api_key index=1 reason=401") {
		t.Fatalf("audit = %q", log)
	}
	if strings.Contains(log, "sk-first-1111") || strings.Contains(log, "sk-second-2222") {
		t.Fatalf("audit leaked a key: %q", log)
	}
}

func TestChatExhaustsEveryKeyOnce(t *testing.T) {
	audit := isolateKeyAudit(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	client := NewWithKeys(srv.URL, []string{"sk-a1", "sk-a2", "sk-a3"})
	_, err := client.Chat(context.Background(), "m", nil, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3 (bounded rotation)", calls)
	}
	msg := err.Error()
	if !strings.Contains(msg, "429") || !strings.Contains(msg, "tried 3 keys") {
		t.Fatalf("error = %q", msg)
	}
	log := readAudit(t, audit)
	if strings.Count(log, "reason=429") != 2 {
		t.Fatalf("audit = %q", log)
	}
	for _, key := range []string{"sk-a1", "sk-a2", "sk-a3"} {
		if strings.Contains(log, key) {
			t.Fatalf("audit leaked a key: %q", log)
		}
	}
}

func TestAnthropicRotatesOnUnauthorized(t *testing.T) {
	audit := isolateKeyAudit(t)
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-api-key")
		seen = append(seen, key)
		if key == "sk-a1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
	}))
	defer srv.Close()

	client := NewAnthropicWithKeys(srv.URL, []string{"sk-a1", "sk-a2"})
	if _, err := client.Chat(context.Background(), "claude-test", nil, nil); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if len(seen) != 2 || seen[0] != "sk-a1" || seen[1] != "sk-a2" {
		t.Fatalf("keys = %v", seen)
	}
	log := readAudit(t, audit)
	if !strings.Contains(log, "provider=anthropic index=1 reason=401") {
		t.Fatalf("audit = %q", log)
	}
}

func TestGeminiRotatesOnRateLimit(t *testing.T) {
	audit := isolateKeyAudit(t)
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("key")
		seen = append(seen, key)
		if key == "sk-g1" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer srv.Close()

	client := NewGeminiWithKeys(srv.URL, []string{"sk-g1", "sk-g2"})
	if _, err := client.Chat(context.Background(), "gemini-test", nil, nil); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if len(seen) != 2 || seen[0] != "sk-g1" || seen[1] != "sk-g2" {
		t.Fatalf("keys = %v", seen)
	}
	log := readAudit(t, audit)
	if !strings.Contains(log, "provider=gemini index=1 reason=429") {
		t.Fatalf("audit = %q", log)
	}
}

func TestChatStreamRotatesOnRateLimit(t *testing.T) {
	audit := isolateKeyAudit(t)
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		seen = append(seen, auth)
		if auth == "Bearer sk-s1" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	client := NewWithKeys(srv.URL, []string{"sk-s1", "sk-s2"})
	var got strings.Builder
	if err := client.ChatStream(context.Background(), "m", nil, nil, ChatOptions{}, func(d ChatDelta) {
		got.WriteString(d.Content)
	}); err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	if got.String() != "ok" {
		t.Fatalf("content = %q", got.String())
	}
	if len(seen) != 2 || seen[0] != "Bearer sk-s1" || seen[1] != "Bearer sk-s2" {
		t.Fatalf("auth headers = %v", seen)
	}
	log := readAudit(t, audit)
	if !strings.Contains(log, "provider=api_key index=1 reason=429") {
		t.Fatalf("audit = %q", log)
	}
}
