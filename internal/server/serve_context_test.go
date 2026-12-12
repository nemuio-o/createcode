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

func TestSessionContextShapeAndParts(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	writeServeFile(t, filepath.Join(root, "AGENTS.md"), "Follow the project rules.\n")
	writeServeFile(t, filepath.Join(root, ".createcode", "agents", "helper.md"), "---\ndescription: Helper agent\n---\nHelp with tasks.\n")
	id, err := s.st.CreateProjectSession(ctx, "context", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "look at this", Attachments: []string{"notes.txt"}},
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/context")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out contextResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.SessionID != id || out.MessageCount != 1 || out.TotalTokens <= 0 || len(out.Parts) == 0 {
		t.Fatalf("response = %+v", out)
	}
	kinds := map[string]bool{}
	total := 0
	for _, part := range out.Parts {
		kinds[part.Kind] = true
		total += part.Tokens
		if part.Name == "" || part.Tokens < 0 {
			t.Fatalf("bad part: %+v", part)
		}
	}
	for _, want := range []string{"system", "rules", "tools", "attachment"} {
		if !kinds[want] {
			t.Fatalf("missing %q part: %+v", want, out.Parts)
		}
	}
	if total != out.TotalTokens {
		t.Fatalf("total = %d, sum of parts = %d", out.TotalTokens, total)
	}
}

func TestSessionContextIncludesHandoverFileAsRules(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	writeServeFile(t, filepath.Join(root, ".createcode", "config"), "handover.files = HANDOFF.md\n")
	writeServeFile(t, filepath.Join(root, "HANDOFF.md"), "Previous work: parser rewrite.\n\ntoken = sk-1234567890abcdefghij\n")
	id, err := s.st.CreateProjectSession(ctx, "handover-context", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/context")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out contextResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, part := range out.Parts {
		if part.Kind == "rules" && part.Name == "HANDOFF.md" {
			found = true
			if !strings.Contains(part.Text, "Previous work: parser rewrite.") {
				t.Fatalf("handover part missing its text: %q", part.Text)
			}
			if strings.Contains(part.Text, "sk-1234567890abcdefghij") {
				t.Fatalf("handover secret was not masked: %q", part.Text)
			}
		}
	}
	if !found {
		t.Fatalf("handover file missing from context parts: %+v", out.Parts)
	}
}

func TestSessionContextMasksSecrets(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	writeServeFile(t, filepath.Join(root, "AGENTS.md"), "token = sk-1234567890abcdefghij\n")
	id, err := s.st.CreateProjectSession(ctx, "secrets", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/context")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out contextResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	for _, part := range out.Parts {
		if strings.Contains(part.Text, "sk-1234567890abcdefghij") {
			t.Fatalf("secret was not masked in part %q: %s", part.Name, part.Text)
		}
	}
}
