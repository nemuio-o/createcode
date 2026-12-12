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

func TestRewindEndpoint(t *testing.T) {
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

	resp, res := post(`{"message":1,"dryRun":true}`)
	if resp.StatusCode != http.StatusOK || res.RemovedMessages != 1 || len(res.ChangedFiles) != 1 {
		t.Fatalf("dry run = %d %+v", resp.StatusCode, res)
	}
	msgs, err := s.st.Messages(ctx, id)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("dry run messages = %d, err = %v", len(msgs), err)
	}
	if got, _ := os.ReadFile(target); string(got) != "new" {
		t.Fatalf("dry run file = %q", got)
	}

	resp, res = post(`{"message":1}`)
	if resp.StatusCode != http.StatusOK || res.RemovedMessages != 1 || res.FilesRestored != 1 {
		t.Fatalf("rewind = %d %+v", resp.StatusCode, res)
	}
	msgs, err = s.st.Messages(ctx, id)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages = %d, err = %v", len(msgs), err)
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Fatalf("file = %q", got)
	}

	if resp, _ := post(`{"message":9}`); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown message = %d, want 404", resp.StatusCode)
	}
}

func TestRewindEndpointConversationOnly(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "rewind", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "one"}}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/rewind", "application/json", strings.NewReader(`{"message":0,"noFiles":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var res rewind.Result
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !res.ConversationOnly {
		t.Fatalf("rewind = %d %+v", resp.StatusCode, res)
	}
}
