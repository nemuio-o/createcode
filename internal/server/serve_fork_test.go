package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestSessionForkCopiesSessionAndMessages(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	workspace := t.TempDir()
	sessionID, err := s.st.CreateProjectSession(ctx, "alpha", workspace, "model")
	if err != nil {
		t.Fatal(err)
	}
	messages := []provider.Message{
		{Role: provider.RoleUser, Content: "one"},
		{Role: provider.RoleAssistant, Content: "two"},
		{Role: provider.RoleUser, Content: "three"},
		{Role: provider.RoleAssistant, Content: "four"},
	}
	if err := s.st.AppendMessages(ctx, sessionID, messages); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	fork := func(body string) (int, string) {
		t.Helper()
		resp, err := postIdem(t, ts.URL+"/api/v1/sessions/"+sessionID+"/fork", body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out.ID
	}

	status, newID := fork("")
	if status != http.StatusCreated || newID == "" {
		t.Fatalf("fork = %d %q, want 201 with an id", status, newID)
	}
	copied, err := s.st.GetSession(ctx, newID)
	if err != nil {
		t.Fatal(err)
	}
	if copied.Title != "alpha (fork)" || copied.CWD != workspace {
		t.Fatalf("forked session = %+v", copied)
	}
	got, err := s.st.Messages(ctx, newID)
	if err != nil || len(got) != len(messages) {
		t.Fatalf("forked messages = %d, err = %v, want %d", len(got), err, len(messages))
	}

	status, cutID := fork(`{"message":1}`)
	if status != http.StatusCreated || cutID == "" {
		t.Fatalf("cut fork = %d %q, want 201", status, cutID)
	}
	cut, err := s.st.Messages(ctx, cutID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cut) != 2 || cut[0].Message.Content != "one" || cut[1].Message.Content != "two" {
		t.Fatalf("cut messages = %+v, want the first two", cut)
	}

	if status, _ := fork(`{"message":-1}`); status != http.StatusBadRequest {
		t.Fatalf("negative seq = %d, want 400", status)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/sessions/missing/fork", "{}")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing session = %d, want 404", resp.StatusCode)
	}
}

func TestSessionForkRequiresIdempotencyAndRejectsActiveRun(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateProjectSession(ctx, "busy", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sessions/"+sessionID+"/fork", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing idempotency key = %d, want 400", resp.StatusCode)
	}

	s.live.Add("run-active", sessionID, func() {})
	defer s.live.Remove("run-active")
	if status, _ := func() (int, string) {
		r, err := postIdem(t, ts.URL+"/api/v1/sessions/"+sessionID+"/fork", "{}")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		return r.StatusCode, ""
	}(); status != http.StatusConflict {
		t.Fatalf("active run fork = %d, want 409", status)
	}
}
