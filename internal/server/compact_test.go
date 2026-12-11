package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func compactTestServer(t *testing.T, summary string) *server {
	t.Helper()
	providerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := json.Marshal(map[string]any{
			"id":    "x",
			"model": "test-model",
			"choices": []any{map[string]any{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": summary},
				"finish_reason": "stop",
			}},
		})
		_, _ = w.Write(body)
	}))
	t.Cleanup(providerSrv.Close)
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_BASE_URL", providerSrv.URL)
	t.Setenv("CREATECODE_API_KEY", "test-key")
	t.Setenv("CREATECODE_MODEL", "test-model")
	return newTestServer(t, 2, time.Second)
}

func TestCompactEndpointUsesCompactedHistory(t *testing.T) {
	s := compactTestServer(t, "compact summary")
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "u0"},
		{Role: provider.RoleAssistant, Content: "a1"},
		{Role: provider.RoleUser, Content: "u2"},
		{Role: provider.RoleAssistant, Content: "a3"},
	}
	if err := s.st.AppendMessages(ctx, id, msgs); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/compact", "application/json", strings.NewReader(`{"focus":"decisions"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("compact = %d, want 200", resp.StatusCode)
	}
	var got struct {
		Summary        string `json:"summary"`
		ThroughSeq     int64  `json:"through_seq"`
		DroppedMessage int    `json:"dropped_messages"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Summary != "compact summary" || got.ThroughSeq != 3 || got.DroppedMessage != 4 {
		t.Fatalf("response = %+v", got)
	}

	compacted, c, err := s.st.HistoryAfterCompaction(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if c == nil || c.ThroughSeq != 3 || c.Summary != "compact summary" {
		t.Fatalf("compaction = %+v", c)
	}
	if len(compacted) != 1 || compacted[0].Role != provider.RoleSystem ||
		compacted[0].Content != "Earlier conversation summary:\ncompact summary" {
		t.Fatalf("compacted history = %+v", compacted)
	}
	all, err := s.st.History(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("stored messages = %d, want 4 kept", len(all))
	}
}

func TestCompactErrors(t *testing.T) {
	s := compactTestServer(t, "compact summary")
	ctx := context.Background()
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/sessions/ses_missing/compact", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown session = %d, want 404", resp.StatusCode)
	}

	id, err := s.st.CreateSession(ctx, "t", t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "u0"},
		{Role: provider.RoleAssistant, Content: "a1"},
	}); err != nil {
		t.Fatal(err)
	}
	resp, err = http.Post(ts.URL+"/api/v1/sessions/"+id+"/compact", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("too few messages = %d, want 400", resp.StatusCode)
	}
	if c, err := s.st.LatestCompaction(ctx, id); err != nil || c != nil {
		t.Fatalf("compaction after 400 = %+v, %v", c, err)
	}
}
