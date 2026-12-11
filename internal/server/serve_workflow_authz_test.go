package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/workflow"
)

func TestWorkflowWorkspaceAuthorization(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "fixture-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write admin", hashToken(subject+"-fixture")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "workflow", "fixture", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	ordinary := t.TempDir()
	for _, root := range []string{sess.CWD, ordinary} {
		if _, err := workflow.Save(root, workflow.Workflow{Name: "private-fixture", Steps: []string{"private-step-marker"}}); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	request := func(path, token, sessionID, cwd, key string, want int) {
		t.Helper()
		method := http.MethodGet
		if strings.HasSuffix(path, "/run") {
			method = http.MethodPost
		}
		req, err := http.NewRequest(method, ts.URL+path+"?sessionID="+url.QueryEscape(sessionID)+"&cwd="+url.QueryEscape(cwd), strings.NewReader(`{"dry_run":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Errorf("%s token=%q session=%q cwd=%q key=%q: status=%d want=%d body=%s", path, token, sessionID, cwd, key, resp.StatusCode, want, data)
		}
		if key != "" && want >= 400 && resp.Header.Get("Idempotent-Replay") == "true" {
			t.Error("denied request replayed a cached response")
		}
		if want >= 400 && (strings.Contains(string(data), "private-fixture") || strings.Contains(string(data), "private-step-marker")) {
			t.Errorf("denial disclosed workflow: %s", data)
		}
		if want == 200 && !strings.Contains(string(data), "private-fixture") {
			t.Errorf("missing workflow: %s", data)
		}
	}

	// Listing and reading one workflow use the explicit cwd and enforce
	// temporary-workspace ownership.
	for _, path := range []string{"/api/v1/workflows", "/api/v1/workflows/private-fixture"} {
		request(path, "owner-fixture", sess.ID, sess.CWD, "", 200)
		request(path, "other-fixture", sess.ID, sess.CWD, "", 403)
		// The server (settings) token may enter another subject's temporary
		// workspace through its owning session; the access is audited.
		request(path, "fixture-admin", sess.ID, sess.CWD, "", 200)
		request(path, "owner-fixture", "", sess.CWD, "", 409)
		request(path, "owner-fixture", "wrong", sess.CWD, "", 409)
		request(path, "", sess.ID, sess.CWD, "", 401)
		request(path, "other-fixture", "", ordinary, "", 200)
	}

	// A missing cwd falls back to the process directory, which is the
	// session-owned private workspace, so listing and reading still enforce the
	// same ownership rules.
	t.Chdir(sess.CWD)
	for _, path := range []string{"/api/v1/workflows", "/api/v1/workflows/private-fixture"} {
		request(path, "owner-fixture", sess.ID, "", "", 200)
		request(path, "other-fixture", sess.ID, "", "", 403)
		request(path, "fixture-admin", sess.ID, "", "", 200)
		request(path, "owner-fixture", "", "", "", 409)
		request(path, "owner-fixture", "wrong", "", "", 409)
		request(path, "", sess.ID, "", "", 401)
	}

	// Workflow runs resolve the workflow from the process directory.
	runPath := "/api/v1/workflows/private-fixture/run"
	request(runPath, "owner-fixture", sess.ID, ordinary, "", 200)
	request(runPath, "other-fixture", sess.ID, ordinary, "", 403)
	request(runPath, "fixture-admin", sess.ID, ordinary, "", 200)
	request(runPath, "owner-fixture", "", ordinary, "", 409)
	request(runPath, "owner-fixture", "wrong", ordinary, "", 409)
	request(runPath, "", sess.ID, ordinary, "", 401)
	request(runPath, "owner-fixture", sess.ID, ordinary, "workflow-replay", 200)
	request(runPath, "owner-fixture", sess.ID, ordinary, "workflow-replay", 200)
	request(runPath, "other-fixture", sess.ID, ordinary, "workflow-replay", 403)
	request(runPath, "owner-fixture", "", ordinary, "workflow-replay", 409)
	request(runPath, "owner-fixture", "wrong", ordinary, "workflow-replay", 409)

	// With an ordinary process directory, no ownership override is needed.
	t.Chdir(ordinary)
	request(runPath, "other-fixture", "", ordinary, "", 200)
}
