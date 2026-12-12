package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestTemporarySessionWorkspaceAssociationRequiresOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "association", "request", t.TempDir(), "private", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	const ownerProject = "/projects/owner-repository"
	const foreignProject = "/projects/foreign-repository"
	for _, project := range []struct{ path, name string }{
		{ownerProject, "owner"},
		{foreignProject, "foreign"},
	} {
		if err := s.st.UpsertProject(t.Context(), project.path, project.name); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	path := "/api/v1/sessions/" + sess.ID + "/workspace-association"
	request := func(method, token, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		responseBody, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, responseBody
	}

	if code, body := request(http.MethodPut, "owner-token", `{"projectPath":"`+ownerProject+`"}`); code != http.StatusOK || !strings.Contains(string(body), ownerProject) {
		t.Fatalf("owner association = %d %s; want 200 with selected project", code, body)
	}
	for _, tc := range []struct {
		method string
		body   string
	}{
		{http.MethodGet, ""},
		{http.MethodPut, `{"projectPath":"` + foreignProject + `"}`},
		{http.MethodDelete, ""},
	} {
		code, body := request(tc.method, "other-token", tc.body)
		if code != http.StatusNotFound || strings.Contains(string(body), ownerProject) {
			t.Errorf("foreign %s association = %d %s; want 404 without private project path", tc.method, code, body)
		}
		association, set, err := s.st.GetProjectAssociation(t.Context(), sess.ID)
		if err != nil || !set || association != ownerProject {
			t.Errorf("foreign %s changed association: path=%q set=%t err=%v", tc.method, association, set, err)
		}
	}
	if code, body := request(http.MethodGet, "owner-token", ""); code != http.StatusOK || !strings.Contains(string(body), ownerProject) {
		t.Fatalf("owner association read = %d %s; want original association", code, body)
	}
}

func TestTemporarySessionRevertCannotEscapeAssignedWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "revert boundary", "request", t.TempDir(), "private", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sess.CWD, 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(sess.CWD, "a.txt")
	if err := os.WriteFile(inside, []byte("inside-current"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideRoot := t.TempDir()
	outside := filepath.Join(outsideRoot, "a.txt")
	if err := os.WriteFile(outside, []byte("outside-current"), 0o600); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(t.Context(), sess.ID, "a.txt", true, []byte("before-run")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	request := func(token, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sessions/"+sess.ID+"/revert", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		responseBody, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, responseBody
	}
	readRevision := func() string {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/sessions/"+sess.ID+"/checkpoints", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer owner-token")
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("checkpoint preview = %d %s", resp.StatusCode, body)
		}
		var preview struct {
			Revision string `json:"revision"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&preview); err != nil || preview.Revision == "" {
			t.Fatalf("checkpoint preview revision = %q, err=%v", preview.Revision, err)
		}
		return preview.Revision
	}

	code, body := request("other-token", `{"cwd":`+jsonString(outsideRoot)+`}`)
	gotOutside, readErr := os.ReadFile(outside)
	gotInside, insideErr := os.ReadFile(inside)
	if code != http.StatusNotFound || readErr != nil || string(gotOutside) != "outside-current" || insideErr != nil || string(gotInside) != "inside-current" {
		t.Fatalf("foreign revert = %d %s; outside=%q err=%v inside=%q err=%v; want 404 with neither file changed", code, body, gotOutside, readErr, gotInside, insideErr)
	}

	code, body = request("owner-token", `{"cwd":`+jsonString(outsideRoot)+`}`)
	gotOutside, readErr = os.ReadFile(outside)
	gotInside, insideErr = os.ReadFile(inside)
	if code != http.StatusConflict || readErr != nil || string(gotOutside) != "outside-current" || insideErr != nil || string(gotInside) != "inside-current" {
		t.Fatalf("outside revert = %d %s; outside=%q err=%v inside=%q err=%v; want 409 with neither file changed", code, body, gotOutside, readErr, gotInside, insideErr)
	}

	code, body = request("owner-token", `{"expectedRevision":"`+readRevision()+`"}`)
	gotInside, insideErr = os.ReadFile(inside)
	if code != http.StatusOK || insideErr != nil || string(gotInside) != "before-run" {
		t.Fatalf("default-root revert = %d %s; inside=%q err=%v; want owner workspace restored", code, body, gotInside, insideErr)
	}
}

func TestTemporarySessionChangesAndCheckpointsRequireOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "checkpoint privacy", "request", t.TempDir(), "private", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sess.CWD, 0o700); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	const privatePath = "private-source-marker.go"
	if err := cp.Save(t.Context(), sess.ID, privatePath, true, []byte("synthetic checkpoint")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	for _, endpoint := range []string{"changes", "checkpoints"} {
		path := "/api/v1/sessions/" + sess.ID + "/" + endpoint
		request := func(token string) (int, []byte) {
			t.Helper()
			req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			return resp.StatusCode, body
		}
		ownerStatus, ownerBody := request("owner-token")
		if ownerStatus != http.StatusOK || !strings.Contains(string(ownerBody), privatePath) {
			t.Errorf("owner %s = %d %s; want private checkpoint path", endpoint, ownerStatus, ownerBody)
		}
		foreignStatus, foreignBody := request("other-token")
		if foreignStatus != http.StatusNotFound || strings.Contains(string(foreignBody), privatePath) {
			t.Errorf("foreign %s = %d %s; want 404 without private path", endpoint, foreignStatus, foreignBody)
		}
	}
}

func TestTemporarySessionDiffCommentRoutesRequireOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "comment privacy", "request", t.TempDir(), "private", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	commentID, err := s.st.AddDiffComment(t.Context(), session.DiffComment{
		SessionID: sess.ID,
		File:      "private-source-marker.go",
		Line:      7,
		Body:      "private-review-comment-marker",
		Author:    "owner",
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	path := "/api/v1/sessions/" + sess.ID + "/comments/" + strconv.FormatInt(commentID, 10)
	request := func(method, requestPath, token, key, etag, body string) (int, string, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+requestPath, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if etag != "" {
			req.Header.Set("If-Match", etag)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		responseBody, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.Header.Get("ETag"), responseBody
	}
	ownerStatus, etag, ownerBody := request(http.MethodGet, path, "owner-token", "", "", "")
	if ownerStatus != http.StatusOK || etag == "" || !strings.Contains(string(ownerBody), "private-review-comment-marker") {
		t.Fatalf("owner comment read = %d etag=%q body=%s", ownerStatus, etag, ownerBody)
	}
	var runsBefore int
	if err := s.st.DB().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM run WHERE session_id=?`, sess.ID).Scan(&runsBefore); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method string
		key    string
		body   string
	}{
		{http.MethodGet, "", ""},
		{http.MethodPatch, "foreign-comment-patch", `{"resolved":true}`},
		{http.MethodDelete, "", ""},
		{http.MethodPost, "foreign-comment-response", `{}`},
	} {
		requestPath := path
		if tc.method == http.MethodPost {
			requestPath += "/respond"
			status, _, responseBody := request(tc.method, requestPath, "other-token", tc.key, etag, tc.body)
			if status != http.StatusNotFound || strings.Contains(string(responseBody), "private-review-comment-marker") {
				t.Errorf("foreign comment respond = %d %s; want 404 without private contents", status, responseBody)
			}
			continue
		}
		status, _, responseBody := request(tc.method, requestPath, "other-token", tc.key, etag, tc.body)
		if status != http.StatusNotFound || strings.Contains(string(responseBody), "private-review-comment-marker") {
			t.Errorf("foreign comment %s = %d %s; want 404 without private contents", tc.method, status, responseBody)
		}
	}
	var runsAfter int
	if err := s.st.DB().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM run WHERE session_id=?`, sess.ID).Scan(&runsAfter); err != nil {
		t.Fatal(err)
	}
	if runsAfter != runsBefore {
		t.Fatalf("foreign comment response created a Run: before=%d after=%d", runsBefore, runsAfter)
	}
	ownerStatus, _, _ = request(http.MethodPatch, path, "owner-token", "owner-comment-patch", etag, `{"resolved":true}`)
	if ownerStatus != http.StatusOK {
		t.Fatalf("owner comment patch = %d; want 200", ownerStatus)
	}
}
