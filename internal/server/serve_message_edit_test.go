package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestMessageEditEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleAssistant, Content: "summary v1"}}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// GET returns the message with an ETag.
	gresp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/messages/0")
	if err != nil {
		t.Fatal(err)
	}
	etag := gresp.Header.Get("ETag")
	gresp.Body.Close()
	if etag == "" {
		t.Fatal("GET message did not return an ETag")
	}

	patch := func(seq, ifMatch, body string) *http.Response {
		req, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/sessions/"+id+"/messages/"+seq, strings.NewReader(body))
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if r := patch("0", "", `{"content":"summary v2"}`); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("no If-Match = %d, want 428", r.StatusCode)
	}
	if r := patch("0", `"stale"`, `{"content":"summary v2"}`); r.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match = %d, want 412", r.StatusCode)
	}
	if r := patch("0", etag, `{"content":"summary v2"}`); r.StatusCode != http.StatusOK {
		t.Fatalf("patch = %d, want 200", r.StatusCode)
	}
	if r := patch("9", etag, `{"content":"x"}`); r.StatusCode != http.StatusNotFound {
		t.Fatalf("missing seq = %d, want 404", r.StatusCode)
	}
	msgs, err := s.st.Messages(ctx, id)
	if err != nil || len(msgs) != 1 || msgs[0].Message.Content != "summary v2" {
		t.Fatalf("messages = %+v, err = %v", msgs, err)
	}

	putRead, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/messages/0")
	if err != nil {
		t.Fatal(err)
	}
	putETag := putRead.Header.Get("ETag")
	putRead.Body.Close()
	putReq, err := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/sessions/"+id+"/messages/0", strings.NewReader(`{"content":"summary v3"}`))
	if err != nil {
		t.Fatal(err)
	}
	putReq.Header.Set("If-Match", putETag)
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	putResp.Body.Close()
	msgs, err = s.st.Messages(ctx, id)
	if putResp.StatusCode != http.StatusOK || err != nil || msgs[0].Message.Content != "summary v3" {
		t.Fatalf("PUT message = %d messages=%+v err=%v", putResp.StatusCode, msgs, err)
	}

	// Append messages via the API.
	resp, err := postIdem(t, ts.URL+"/api/v1/sessions/"+id+"/messages", `{"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"yo"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("append = %d, want 201", resp.StatusCode)
	}
	if msgs, _ := s.st.Messages(ctx, id); len(msgs) != 3 {
		t.Fatalf("messages after append = %d, want 3", len(msgs))
	}
}

func TestSessionMessagesRemainVisibleAfterStoreCloseAndReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "messages.db")
	s := newTestServerAt(t, dbPath, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "persisted conversation", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	want := []provider.Message{
		{Role: provider.RoleUser, Content: "user turn survives close and reopen"},
		{Role: provider.RoleAssistant, Content: "assistant turn survives close and reopen"},
	}
	if err := s.st.AppendMessages(ctx, id, want); err != nil {
		t.Fatal(err)
	}
	if err := s.st.Close(); err != nil {
		t.Fatal(err)
	}

	// Open a fresh store and server over the same SQLite file, then read through
	// the desktop-facing API rather than querying the original store.
	s = newTestServerAt(t, dbPath, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/messages")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list persisted messages status = %d", resp.StatusCode)
	}
	var got struct {
		Items []session.StoredMessage `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != len(want) {
		t.Fatalf("persisted messages = %+v, want %d turns", got.Items, len(want))
	}
	for i, message := range want {
		stored := got.Items[i]
		if stored.Seq != i || stored.Message.Role != message.Role || stored.Message.Content != message.Content {
			t.Fatalf("persisted message %d = %+v, want role=%q content=%q", i, stored, message.Role, message.Content)
		}
	}
}

func TestMessageEditValidation(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "hi"},
		{Role: provider.RoleTool, Content: "tool output", ToolCallID: "c1"},
		{Role: provider.RoleAssistant, Content: "calling", ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function"}}},
	}
	if err := s.st.AppendMessages(ctx, id, msgs); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	patch := func(seq, body string) int {
		gresp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/messages/" + seq)
		if err != nil {
			t.Fatal(err)
		}
		etag := gresp.Header.Get("ETag")
		gresp.Body.Close()
		req, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/sessions/"+id+"/messages/"+seq, strings.NewReader(body))
		req.Header.Set("If-Match", etag)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := patch("0", `{"content":"   "}`); code != http.StatusBadRequest {
		t.Fatalf("blank content = %d, want 400", code)
	}
	if code := patch("1", `{"content":"edited"}`); code != http.StatusBadRequest {
		t.Fatalf("tool message edit = %d, want 400", code)
	}
	if code := patch("2", `{"content":"edited"}`); code != http.StatusBadRequest {
		t.Fatalf("tool-call message edit = %d, want 400", code)
	}
	if code := patch("0", `{"content":"edited"}`); code != http.StatusOK {
		t.Fatalf("user message edit = %d, want 200", code)
	}
}

func TestTemporaryWorkspaceMessageEditRequiresOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "message edit", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	const original = "private-message-before-edit"
	if err := s.st.AppendMessages(t.Context(), sess.ID, []provider.Message{{Role: provider.RoleUser, Content: original}}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	path := ts.URL + "/api/v1/sessions/" + sess.ID + "/messages/0"
	request := func(method, token, ifMatch, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	ownerRead := request(http.MethodGet, "owner-token", "", "")
	ownerBody, err := io.ReadAll(ownerRead.Body)
	ownerRead.Body.Close()
	if err != nil || ownerRead.StatusCode != http.StatusOK || ownerRead.Header.Get("ETag") == "" || !strings.Contains(string(ownerBody), original) {
		t.Fatalf("owner message read = %d, etagPresent=%t, containsOriginal=%t, err=%v", ownerRead.StatusCode, ownerRead.Header.Get("ETag") != "", strings.Contains(string(ownerBody), original), err)
	}
	etag := ownerRead.Header.Get("ETag")

	foreignRead := request(http.MethodGet, "other-token", "", "")
	foreignReadBody, err := io.ReadAll(foreignRead.Body)
	foreignRead.Body.Close()
	if err != nil || foreignRead.StatusCode != http.StatusNotFound || strings.Contains(string(foreignReadBody), original) {
		t.Fatalf("foreign message read = %d, containsPrivate=%t, err=%v; want 404 without contents", foreignRead.StatusCode, strings.Contains(string(foreignReadBody), original), err)
	}

	foreignEdit := request(http.MethodPatch, "other-token", etag, `{"content":"foreign-message-overwrite"}`)
	foreignEditBody, err := io.ReadAll(foreignEdit.Body)
	foreignEdit.Body.Close()
	if err != nil || foreignEdit.StatusCode != http.StatusNotFound || strings.Contains(string(foreignEditBody), original) {
		t.Fatalf("foreign message edit = %d, containsPrivate=%t, err=%v; want 404 without contents", foreignEdit.StatusCode, strings.Contains(string(foreignEditBody), original), err)
	}
	messages, err := s.st.Messages(t.Context(), sess.ID)
	if err != nil || len(messages) != 1 || messages[0].Message.Content != original {
		t.Fatalf("foreign edit changed stored message: messages=%+v err=%v", messages, err)
	}

	ownerEdit := request(http.MethodPatch, "owner-token", etag, `{"content":"owner-message-update"}`)
	ownerEdit.Body.Close()
	messages, err = s.st.Messages(t.Context(), sess.ID)
	if err != nil || ownerEdit.StatusCode != http.StatusOK || len(messages) != 1 || messages[0].Message.Content != "owner-message-update" {
		t.Fatalf("owner message edit = %d, messages=%+v, err=%v; want authorized update", ownerEdit.StatusCode, messages, err)
	}
}
