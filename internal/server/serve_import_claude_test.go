package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestImportClaudeCodeTranscript(t *testing.T) {
	home := isolateHomeDir(t)
	root := filepath.Join(home, ".claude", "projects", "project-one")
	transcript := filepath.Join(root, "abc-123.jsonl")
	lines := []map[string]any{
		{"type": "user", "cwd": home, "timestamp": "2026-01-01T00:00:00Z", "message": map[string]any{"role": "user", "content": "Please build the parser."}},
		{"type": "assistant", "timestamp": "2026-01-01T00:00:05Z", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "Done."}}}},
	}
	var body []byte
	for _, line := range lines {
		data, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		body = append(body, data...)
		body = append(body, '\n')
	}
	writeServeFile(t, transcript, string(body))

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/sessions/import/claude-code", `{"path":`+quoteJSON(transcript)+`}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.ID == "" {
		t.Fatal("import returned no id")
	}
	sess, err := s.st.GetSession(t.Context(), out.ID)
	if err != nil || sess == nil {
		t.Fatalf("imported session = %v, err = %v", sess, err)
	}
	messages, err := s.st.Messages(t.Context(), out.ID)
	if err != nil || len(messages) != 2 {
		t.Fatalf("imported messages = %d, err = %v", len(messages), err)
	}
}

func TestImportClaudeCodeValidation(t *testing.T) {
	home := isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(body string) int {
		t.Helper()
		resp, err := postIdem(t, ts.URL+"/api/v1/sessions/import/claude-code", body)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	outside := filepath.Join(t.TempDir(), "x.jsonl")
	writeServeFile(t, outside, "{}\n")
	if code := post(`{"path":` + quoteJSON(outside) + `}`); code != http.StatusBadRequest {
		t.Fatalf("outside home = %d, want 400", code)
	}
	inside := filepath.Join(home, ".claude", "projects", "p", "a.jsonl")
	if code := post(`{"path":` + quoteJSON(inside+"..") + `}`); code != http.StatusBadRequest {
		t.Fatalf("bad extension = %d, want 400", code)
	}

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sessions/import/claude-code", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing idempotency key = %d, want 400", resp.StatusCode)
	}
}
