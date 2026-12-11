package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestScopeEnforcement(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	if err := s.st.SeedAPIToken(context.Background(), "reader", "read", hashToken("read-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	do := func(method, path, token, body string) *http.Response {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// read scope: GET allowed.
	if r := do(http.MethodGet, "/api/v1/sessions", "read-token", ""); r.StatusCode != http.StatusOK {
		t.Fatalf("read GET = %d, want 200", r.StatusCode)
	}
	// write scope missing: POST forbidden with insufficient_scope.
	r := do(http.MethodPost, "/api/v1/prompt", "read-token", `{"prompt":"p"}`)
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("read POST = %d, want 403", r.StatusCode)
	}
	var p map[string]any
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil || p["code"] != "insufficient_scope" {
		t.Fatalf("problem = %+v, err = %v", p, err)
	}
	// admin token (the configured one) may write.
	if r := do(http.MethodPost, "/api/v1/cancel", "root-token", `{"runID":"nope"}`); r.StatusCode == http.StatusForbidden {
		t.Fatalf("admin POST got 403")
	}
	// unknown token: 401.
	if r := do(http.MethodGet, "/api/v1/sessions", "nope", ""); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unknown token = %d, want 401", r.StatusCode)
	}
}

// TestAdminOnlyEndpointsRequireAdmin proves every host-level or arbitrary-cwd
// endpoint rejects a write-only token with 403 insufficient_scope, so a write
// token cannot reach the host filesystem or an arbitrary workspace.
func TestAdminOnlyEndpointsRequireAdmin(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	if err := s.st.SeedAPIToken(context.Background(), "writer", "read write", hashToken("write-token")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_SCREENSHOT_CMD", "echo {url}")
	t.Setenv("CREATECODE_VOICE_CMD", "echo {text}")
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	do := func(method, path, body string) int {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer write-token")
		req.Header.Set("Idempotency-Key", "k"+method+path)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	cases := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/terminal", `{"command":"echo hi"}`},
		{http.MethodPost, "/api/v1/screenshot", `{"url":"http://localhost"}`},
		{http.MethodPost, "/api/v1/voice", `{"text":"hi"}`},
		{http.MethodPost, "/api/v1/sessions/ses_x/verify", `{"command":"echo hi"}`},
		{http.MethodPost, "/api/v1/isolate", `{"command":"echo hi"}`},
		{http.MethodPost, "/api/v1/restore", `{"path":"x","dest":"y"}`},
		{http.MethodPost, "/api/v1/memory", `{"content":"x"}`},
		{http.MethodGet, "/api/v1/memory", ""},
		{http.MethodPost, "/api/v1/attachments", `{"paths":["a"]}`},
		{http.MethodPost, "/api/v1/parallel", `{"tasks":[{"id":"a","prompt":"p"}]}`},
		{http.MethodPost, "/api/v1/backup", `{}`},
		{http.MethodPost, "/api/v1/backup/verify", `{"dest":"copy.db"}`},
		{http.MethodPost, "/api/v1/backup/verify-upload", `not-json`},
		{http.MethodPost, "/api/v1/trash/purge", `{"confirm":true}`},
		{http.MethodPost, "/api/v1/workflows", `{}`},
		{http.MethodDelete, "/api/v1/workflows/w", ""},
	}
	for _, tc := range cases {
		if code := do(tc.method, tc.path, tc.body); code != http.StatusForbidden {
			t.Fatalf("%s %s with a write token = %d, want 403", tc.method, tc.path, code)
		}
	}
}
