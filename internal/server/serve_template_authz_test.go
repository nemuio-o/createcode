package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTemplateWorkspaceAuthorization(t *testing.T) {
	t.Setenv("CREATECODE_TEMPLATES", t.TempDir())
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "template", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	ordinary := t.TempDir()
	for root, name := range map[string]string{sess.CWD: "private-template-marker", ordinary: "ordinary-template-marker"} {
		dir := filepath.Join(root, ".createcode", "templates")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(name+"-body"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	request := func(t *testing.T, endpoint, subject, session, cwd, detailName string) (int, string) {
		t.Helper()
		path := "/api/v1/templates"
		if endpoint == "detail" {
			path += "/" + detailName
		}
		req, err := http.NewRequest(http.MethodGet, ts.URL+path+"?cwd="+url.QueryEscape(cwd)+"&sessionID="+url.QueryEscape(session), nil)
		if err != nil {
			t.Fatal(err)
		}
		if subject != "" {
			req.Header.Set("Authorization", "Bearer "+subject+"-token")
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(body)
	}

	for _, endpoint := range []string{"list", "detail"} {
		t.Run(endpoint, func(t *testing.T) {
			for _, tc := range []struct {
				name, subject, session, cwd string
				want                        int
			}{
				{"owner", "owner", sess.ID, sess.CWD, 200},
				{"foreign", "other", sess.ID, sess.CWD, 403},
				{"missing-session", "owner", "", sess.CWD, 409},
				{"wrong-session", "owner", "wrong", sess.CWD, 409},
				{"foreign-missing-session", "other", "", sess.CWD, 409},
				{"unauthenticated", "", sess.ID, sess.CWD, 401},
				{"ordinary", "other", "", ordinary, 200},
			} {
				t.Run(tc.name, func(t *testing.T) {
					marker := "ordinary-template-marker"
					if tc.cwd == sess.CWD {
						marker = "private-template-marker"
					}
					status, body := request(t, endpoint, tc.subject, tc.session, tc.cwd, marker)
					if status != tc.want {
						t.Errorf("status=%d want=%d body=%s", status, tc.want, body)
					}
					if tc.want == 200 {
						if !strings.Contains(body, marker) {
							t.Errorf("response missing expected fixture marker: %s", body)
						}
					}
					if tc.want >= 400 && (strings.Contains(body, "private-template-marker") || strings.Contains(body, sess.CWD)) {
						t.Error("denial disclosed private fixture data")
					}
				})
			}
		})
	}

	// A missing cwd falls back to the process directory, which is still the
	// session-owned private workspace, so the same ownership rules apply to
	// both listing and reading one template.
	t.Chdir(sess.CWD)
	for _, endpoint := range []string{"list", "detail"} {
		t.Run("fallback-"+endpoint, func(t *testing.T) {
			for _, tc := range []struct {
				name, subject, session string
				want                   int
			}{
				{"owner", "owner", sess.ID, 200},
				{"foreign", "other", sess.ID, 403},
				{"missing-session", "owner", "", 409},
				{"wrong-session", "owner", "wrong", 409},
				{"unauthenticated", "", sess.ID, 401},
			} {
				t.Run(tc.name, func(t *testing.T) {
					status, body := request(t, endpoint, tc.subject, tc.session, "", "private-template-marker")
					if status != tc.want {
						t.Errorf("status=%d want=%d body=%s", status, tc.want, body)
					}
					if tc.want == 200 && !strings.Contains(body, "private-template-marker") {
						t.Errorf("response missing expected fixture marker: %s", body)
					}
					if tc.want >= 400 && (strings.Contains(body, "private-template-marker") || strings.Contains(body, sess.CWD)) {
						t.Error("denial disclosed private fixture data")
					}
				})
			}
		})
	}
}
