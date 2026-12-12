package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestHandoverReadWriteAndGuard(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "config")
	writeServeFile(t, configPath, `handover.files = ["HANDOFF.md", "docs/NOTES.md"]`+"\n")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func() map[string]any {
		t.Helper()
		resp, err := http.Get(ts.URL + "/api/v1/handover?cwd=" + urlQuery(root))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET status = %d", resp.StatusCode)
		}
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if items, _ := get()["items"].([]any); len(items) != 2 {
		t.Fatalf("items = %v, want two configured files", get()["items"])
	}

	put := func(body string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/handover?cwd="+urlQuery(root), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := put(`{"path":"HANDOFF.md","content":"# Handover\nContinue.\n"}`); code != http.StatusOK {
		t.Fatalf("valid write = %d, want 200", code)
	}
	data, err := os.ReadFile(filepath.Join(root, "HANDOFF.md"))
	if err != nil || !strings.Contains(string(data), "Continue.") {
		t.Fatalf("handover file = %q, err = %v", data, err)
	}
	if code := put(`{"path":"other.md","content":"x"}`); code != http.StatusBadRequest {
		t.Fatalf("unlisted file = %d, want 400", code)
	}
	if code := put(`{"path":"HANDOFF.md","content":"api_key = sk-1234567890abcdefghij"}`); code != http.StatusBadRequest {
		t.Fatalf("secret write = %d, want 400", code)
	}
	after, _ := os.ReadFile(filepath.Join(root, "HANDOFF.md"))
	if strings.Contains(string(after), "sk-1234567890abcdefghij") {
		t.Fatal("secret was written to the handover file")
	}
}

func TestSessionHandoverDraft(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	id, err := s.st.CreateProjectSession(ctx, "parser rewrite", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "Rewrite the parser.\nKeep tests passing."},
		{Role: provider.RoleAssistant, Content: "Working on it."},
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/handover")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Markdown string `json:"markdown"`
		Title    string `json:"title"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Title != "parser rewrite" || !strings.Contains(out.Markdown, "# Handover: parser rewrite") || !strings.Contains(out.Markdown, "Rewrite the parser.") {
		t.Fatalf("draft = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(root, "HANDOFF.md")); !os.IsNotExist(err) {
		t.Fatal("generating a draft must not write a handover file")
	}
}
