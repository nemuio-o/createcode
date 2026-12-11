package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/share"
)

func newShareServer(t *testing.T) (*server, string) {
	t.Helper()
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	s.shares = share.NewStore(t.TempDir())
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "Shared session", t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "API_KEY=supersecretvalue"},
		{Role: provider.RoleAssistant, Content: "done", ToolCalls: []provider.ToolCall{{
			Function: provider.FunctionCall{Name: "read", Arguments: `{"path":"a"}`},
		}}},
	}); err != nil {
		t.Fatal(err)
	}
	return s, id
}

func shareRequest(t *testing.T, method, url, body string, bearer bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer {
		req.Header.Set("Authorization", "Bearer root-token")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestServeShareLifecycle(t *testing.T) {
	s, sessionID := newShareServer(t)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp := shareRequest(t, http.MethodPost, ts.URL+"/api/v1/shares", `{"session_id":"`+sessionID+`","ttl":"1h"}`, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d, want 201", resp.StatusCode)
	}
	var created struct {
		Token     string `json:"token"`
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !share.ValidToken(created.Token) || created.SessionID != sessionID {
		t.Fatalf("created = %+v", created)
	}

	// The public link works without a bearer token.
	resp = shareRequest(t, http.MethodGet, ts.URL+"/share/"+created.Token, "", false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public share = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/markdown") {
		t.Fatalf("content type = %q, want text/markdown", ct)
	}
	md := readBody(t, resp)
	for _, want := range []string{"## Conversation", "### user", "### assistant", "[REDACTED]"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "supersecretvalue") {
		t.Fatalf("markdown leaked a secret:\n%s", md)
	}

	resp = shareRequest(t, http.MethodGet, ts.URL+"/share/"+created.Token+"?format=json", "", false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("json share = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content type = %q, want application/json", ct)
	}
	var snapshot share.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snapshot); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if snapshot.Token != created.Token || len(snapshot.Messages) != 2 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if len(snapshot.Messages[1].Tools) != 1 || snapshot.Messages[1].Tools[0] != "read" {
		t.Fatalf("tool names = %+v", snapshot.Messages[1].Tools)
	}

	resp = shareRequest(t, http.MethodGet, ts.URL+"/api/v1/shares", "", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d, want 200", resp.StatusCode)
	}
	var list struct {
		Items []share.Entry `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(list.Items) != 1 || list.Items[0].Token != created.Token {
		t.Fatalf("list = %+v", list.Items)
	}

	resp = shareRequest(t, http.MethodDelete, ts.URL+"/api/v1/shares/"+created.Token, "", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	resp = shareRequest(t, http.MethodGet, ts.URL+"/share/"+created.Token, "", false)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoked share = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestServeShareExpired(t *testing.T) {
	s, sessionID := newShareServer(t)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp := shareRequest(t, http.MethodPost, ts.URL+"/api/v1/shares", `{"session_id":"`+sessionID+`"}`, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d, want 201", resp.StatusCode)
	}
	var created struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	path := filepath.Join(s.shares.Dir(), created.Token+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot share.Snapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot.ExpiresAt = time.Now().Add(-time.Second).UnixMilli()
	raw, err = json.Marshal(&snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	resp = shareRequest(t, http.MethodGet, ts.URL+"/share/"+created.Token, "", false)
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("expired share = %d, want 410", resp.StatusCode)
	}
	resp.Body.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expired snapshot was not pruned: %v", err)
	}
}

func TestServeShareInvalidTokenAndScopes(t *testing.T) {
	s, sessionID := newShareServer(t)
	ctx := context.Background()
	if err := s.st.SeedAPIToken(ctx, "reader", "read", hashToken("read-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp := shareRequest(t, http.MethodGet, ts.URL+"/share/bad-token", "", false)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("invalid token = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/shares", strings.NewReader(`{"session_id":"`+sessionID+`"}`))
	req.Header.Set("Authorization", "Bearer read-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read token create = %d, want 403", resp.StatusCode)
	}

	resp = shareRequest(t, http.MethodDelete, ts.URL+"/api/v1/shares/bad-token", "", true)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoke invalid = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
