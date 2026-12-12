package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTemporarySessionCreationIsDurableIdempotentAndNotAProject(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	handler := s.handler()
	request := func(title string) (map[string]string, int) {
		body := strings.NewReader(`{"title":"` + title + `","model":"model-a","workspaceType":"temporary"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", body)
		req.Header.Set("Idempotency-Key", "first-new-section")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var value map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &value)
		return value, rec.Code
	}
	first, status := request("first task")
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", status, first)
	}
	if first["id"] == "" || first["cwd"] == "" || first["workspaceType"] != "temporary" {
		t.Fatalf("create response = %+v", first)
	}
	if info, err := os.Stat(first["cwd"]); err != nil || !info.IsDir() {
		t.Fatalf("workspace = %q, info=%v, err=%v", first["cwd"], info, err)
	}
	if _, err := s.st.DB().Exec(`DELETE FROM idempotency WHERE key=?`, "first-new-section"); err != nil {
		t.Fatal(err)
	}
	replayed, status := request("first task")
	if status != http.StatusCreated || replayed["id"] != first["id"] || replayed["cwd"] != first["cwd"] {
		t.Fatalf("durable replay = %d %+v, first=%+v", status, replayed, first)
	}
	if _, status = request("changed task"); status != http.StatusUnprocessableEntity {
		t.Fatalf("changed operation status = %d, want 422", status)
	}
	projects, err := s.st.ListProjects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 0 {
		t.Fatalf("temporary workspace polluted Projects: %+v", projects)
	}
}

func TestTemporarySessionIgnoresClientWorkspacePath(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", strings.NewReader(`{"title":"task","model":"m","workspaceType":"temporary","cwd":"C:/user/project"}`))
	req.Header.Set("Idempotency-Key", "temporary-client-path")
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("client-selected temporary workspace status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	sessions, err := s.st.ListSessions(context.Background())
	if err != nil || len(sessions) != 0 {
		t.Fatalf("rejected request created a session: count=%d err=%v", len(sessions), err)
	}
}

func TestTemporaryWorkspaceCannotBeUsedByAnotherSession(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	handler := s.handler()
	create := func(key string) map[string]string {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", strings.NewReader(`{"title":"task","model":"m","workspaceType":"temporary"}`))
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
		}
		var out map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	first, second := create("isolated-a"), create("isolated-b")
	if first["cwd"] == second["cwd"] {
		t.Fatalf("temporary sessions share a workspace: %+v %+v", first, second)
	}
	body, err := json.Marshal(map[string]string{"sessionID": first["id"], "cwd": second["cwd"], "prompt": "test", "mode": "ask"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", bytes.NewReader(body))
	req.Header.Set("Idempotency-Key", "cross-session-prompt")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("cross-session workspace use = %d, want 409: %s", rec.Code, rec.Body.String())
	}
}

func TestSessionWorkspaceAssociationIsManualAndDoesNotMoveWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	originalCWD := filepath.Join(t.TempDir(), "private")
	id, err := s.st.CreateSession(ctx, "temporary", originalCWD, "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.UpsertProject(ctx, "/projects/repo", "repo"); err != nil {
		t.Fatal(err)
	}
	handler := s.handler()
	path := "/api/v1/sessions/" + id + "/workspace-association"
	request := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := request(http.MethodPut, `{"projectPath":"/projects/repo"}`); rec.Code != http.StatusOK {
		t.Fatalf("associate status = %d %s", rec.Code, rec.Body.String())
	}
	association, set, err := s.st.GetProjectAssociation(ctx, id)
	if err != nil || !set || association != "/projects/repo" {
		t.Fatalf("association = %q %v %v", association, set, err)
	}
	sess, err := s.st.GetSession(ctx, id)
	if err != nil || sess.CWD != originalCWD {
		t.Fatalf("session cwd changed unexpectedly: %+v err=%v", sess, err)
	}
	s.live.Add("run-active", id, func() {})
	if rec := request(http.MethodDelete, ""); rec.Code != http.StatusConflict {
		t.Fatalf("clear during run = %d, want 409", rec.Code)
	}
	s.live.Remove("run-active")
	if rec := request(http.MethodDelete, ""); rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSessionETagIfMatch(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	url := ts.URL + "/api/v1/sessions/" + id

	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	etag := resp.Header.Get("ETag")
	resp.Body.Close()
	if etag == "" {
		t.Fatal("GET did not return an ETag")
	}

	patch := func(ifMatch, body string) *http.Response {
		req, _ := http.NewRequest(http.MethodPatch, url, strings.NewReader(body))
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r
	}
	if r := patch("", `{"title":"x"}`); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match = %d, want 428", r.StatusCode)
	}
	if r := patch(`"bad"`, `{"title":"x"}`); r.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("bad If-Match = %d, want 412", r.StatusCode)
	}
	r := patch(etag, `{"title":"x","model":"provider/model"}`)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("good If-Match = %d, want 200", r.StatusCode)
	}
	if newETag := r.Header.Get("ETag"); newETag == "" || newETag == etag {
		t.Fatalf("ETag did not change: old=%s new=%s", etag, newETag)
	}
	sess, err := s.st.GetSession(ctx, id)
	if err != nil || sess.Title != "x" || sess.Model != "provider/model" {
		t.Fatalf("session = %+v, err = %v", sess, err)
	}
}

func TestSessionItemNotFound(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/sessions/ses_missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestSessionDeleteEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id, err := s.st.CreateSession(context.Background(), "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/sessions/"+id, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/sessions/"+id, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", resp.StatusCode)
	}
}
