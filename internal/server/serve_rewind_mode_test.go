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

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/rewind"
)

func TestRewindModeValidationAndCodeMode(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	id, err := s.st.CreateSession(ctx, "rewind", root, "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "one"},
		{Role: provider.RoleAssistant, Content: "two"},
		{Role: provider.RoleUser, Content: "three"},
	}); err != nil {
		t.Fatal(err)
	}
	plan, err := s.st.PlanRewind(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SaveAt(ctx, id, "a.txt", true, []byte("old"), time.UnixMilli(plan.MessageAt)); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	post := func(body string) (*http.Response, rewind.Result) {
		t.Helper()
		resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/rewind", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		var res rewind.Result
		if resp.StatusCode == http.StatusOK {
			if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
				t.Fatal(err)
			}
		}
		resp.Body.Close()
		return resp, res
	}

	for _, body := range []string{
		`{"message":1,"mode":"bogus"}`,
		`{"message":1,"noFiles":true,"mode":"code"}`,
		`{"message":1,"noFiles":true,"mode":"both"}`,
	} {
		if resp, _ := post(body); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400", body, resp.StatusCode)
		}
	}

	resp, res := post(`{"message":1,"mode":"code"}`)
	if resp.StatusCode != http.StatusOK || !res.CodeOnly || res.Mode != "code" || res.RemovedMessages != 0 || res.FilesRestored != 1 {
		t.Fatalf("code mode = %d %+v", resp.StatusCode, res)
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Fatalf("file = %q, want old", got)
	}
	msgs, err := s.st.Messages(ctx, id)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("messages after code mode = %d, err = %v, want 3", len(msgs), err)
	}

	resp, res = post(`{"message":1,"mode":"conversation"}`)
	if resp.StatusCode != http.StatusOK || !res.ConversationOnly || res.Mode != "conversation" || res.RemovedMessages != 1 {
		t.Fatalf("conversation mode = %d %+v", resp.StatusCode, res)
	}
	msgs, err = s.st.Messages(ctx, id)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages after conversation mode = %d, err = %v, want 2", len(msgs), err)
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Fatalf("file = %q, want unchanged old", got)
	}
}
