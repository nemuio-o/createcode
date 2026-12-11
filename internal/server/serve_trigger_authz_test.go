package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/trigger"
)

func TestTriggerReadWorkspaceAuthorization(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "trigger", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.st.CreateTemporarySession(t.Context(), "trigger-other", "request", t.TempDir(), "test", "model", "other")
	if err != nil {
		t.Fatal(err)
	}
	ordinary := t.TempDir()
	for root, marker := range map[string]string{sess.CWD: "private-trigger-marker", ordinary: "ordinary-trigger-marker"} {
		if err := trigger.Save(root, trigger.Config{Triggers: []trigger.Trigger{{Name: marker, Glob: "**/*.fixture", Prompt: marker + "-prompt"}}}); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	for _, tc := range []struct {
		name, subject, session string
		process, requested     string
		marker                 string
		want                   int
	}{
		// With a session the handler is bound to the session's own workspace: a
		// cwd that confirms it succeeds, and a cwd pointing anywhere else is now
		// rejected with 409 "workspace session mismatch" instead of being ignored.
		{"owner", "owner", sess.ID, sess.CWD, sess.CWD, "private-trigger-marker", 200},
		{"owner-redirect", "owner", sess.ID, sess.CWD, ordinary, "", 409},
		// A foreign subject is still forbidden on another owner's temporary
		// workspace when the cwd matches, and its redirect attempt is a 409.
		{"foreign", "other", sess.ID, sess.CWD, sess.CWD, "", 403},
		{"foreign-redirect", "other", sess.ID, sess.CWD, ordinary, "", 409},
		// Without a session only the process workspace is readable; any supplied
		// cwd is rejected with 400 "session required" and never acts as a selector.
		{"missing-session", "owner", "", sess.CWD, ordinary, "", 400},
		{"wrong-session", "owner", "wrong", sess.CWD, sess.CWD, "", 404},
		{"other-session", "other", other.ID, sess.CWD, sess.CWD, "", 409},
		{"foreign-missing-session", "other", "", sess.CWD, ordinary, "", 400},
		{"unauthenticated", "", sess.ID, sess.CWD, sess.CWD, "", 401},
		// Omitting the cwd confirms the session workspace, preserving the owner
		// success path and the foreign 403.
		{"fallback-owner", "owner", sess.ID, sess.CWD, "", "private-trigger-marker", 200},
		{"fallback-foreign", "other", sess.ID, sess.CWD, "", "", 403},
		// A no-session read uses the process cwd, so the plain process-workspace
		// read succeeds while a redirecting cwd is rejected.
		{"ordinary", "other", "", ordinary, "", "ordinary-trigger-marker", 200},
		{"ordinary-redirect", "other", "", ordinary, sess.CWD, "", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(tc.process)
			req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/triggers?cwd="+url.QueryEscape(tc.requested)+"&sessionID="+url.QueryEscape(tc.session), nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.subject != "" {
				req.Header.Set("Authorization", "Bearer "+tc.subject+"-token")
			}
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.want {
				t.Errorf("status=%d want=%d body=%s", resp.StatusCode, tc.want, body)
			}
			if tc.want == 200 && !strings.Contains(string(body), tc.marker+"-prompt") {
				t.Errorf("missing fixture: %s", body)
			}
			// A request must never surface the fixtures of any workspace other than
			// the one it is allowed to read.
			for _, marker := range []string{"private-trigger-marker", "ordinary-trigger-marker"} {
				if marker != tc.marker && strings.Contains(string(body), marker) {
					t.Errorf("response disclosed %q fixture: %s", marker, body)
				}
			}
			if tc.want >= 400 && strings.Contains(string(body), sess.CWD) {
				t.Error("denial disclosed the private workspace path")
			}
		})
	}
}
