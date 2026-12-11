package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/trigger"
)

func TestTriggerMutationWorkspaceAuthorization(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := s.st.CreateTemporarySession(t.Context(), "trigger-owner", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.st.CreateTemporarySession(t.Context(), "trigger-other", "request", t.TempDir(), "test", "model", "other")
	if err != nil {
		t.Fatal(err)
	}
	ordinary := t.TempDir()
	handler := s.handler() // No server workers or trigger watchers are started.
	read := func(root string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, ".createcode", "triggers.json"))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		for _, tc := range []struct {
			name, subject, session string
			process, requested     string
			want                   int
		}{
			// Mutations bind to the session's own workspace: a confirming cwd is
			// written, and a redirecting cwd is now a 409 that writes nothing.
			{"owner", "owner", owner.ID, owner.CWD, owner.CWD, 200},
			{"owner-redirect", "owner", owner.ID, owner.CWD, ordinary, 409},
			{"foreign", "other", owner.ID, owner.CWD, owner.CWD, 403},
			{"foreign-redirect", "other", owner.ID, owner.CWD, ordinary, 409},
			// Without a session a supplied cwd is rejected with 400 "session
			// required"; only the process workspace stays writable.
			{"missing-session", "owner", "", owner.CWD, ordinary, 400},
			{"wrong-session", "owner", "nonexistent", owner.CWD, owner.CWD, 404},
			{"other-session", "other", other.ID, other.CWD, owner.CWD, 409},
			{"foreign-missing-session", "other", "", owner.CWD, ordinary, 400},
			{"unauthenticated", "", owner.ID, owner.CWD, owner.CWD, 401},
			{"invalid-token", "invalid", owner.ID, owner.CWD, owner.CWD, 401},
			// Omitting the cwd confirms the session workspace and keeps the owner
			// success path and the foreign 403 intact.
			{"fallback-owner", "owner", owner.ID, owner.CWD, "", 200},
			{"fallback-foreign", "other", owner.ID, owner.CWD, "", 403},
			{"ordinary", "other", "", ordinary, "", 200},
		} {
			t.Run(method+"/"+tc.name, func(t *testing.T) {
				roots := []string{owner.CWD, other.CWD, ordinary}
				for _, root := range roots {
					if err := trigger.Save(root, trigger.Config{Triggers: []trigger.Trigger{{Name: "target", Glob: "**/*.fixture", Prompt: "inert-original"}, {Name: "keep", Glob: "**/*.fixture", Prompt: "inert-keep"}}}); err != nil {
						t.Fatal(err)
					}
				}
				before := make(map[string][]byte)
				for _, root := range roots {
					before[root] = read(root)
				}
				t.Chdir(tc.process)
				path := "/api/v1/triggers"
				if method == http.MethodDelete {
					path += "/target"
				}
				path += "?cwd=" + url.QueryEscape(tc.requested) + "&sessionID=" + url.QueryEscape(tc.session)
				req := httptest.NewRequest(method, path, strings.NewReader(`{"triggers":[{"name":"replacement","glob":"**/*.fixture","prompt":"inert-replacement"}]}`))
				if tc.subject != "" {
					req.Header.Set("Authorization", "Bearer "+tc.subject+"-token")
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != tc.want {
					t.Errorf("status=%d want=%d body=%s", rec.Code, tc.want, rec.Body.String())
				}
				for _, root := range roots {
					after := read(root)
					if tc.want != 200 || root != tc.process {
						if !bytes.Equal(before[root], after) {
							t.Errorf("configuration changed in protected or non-target fixture %q", root)
						}
						continue
					}
					var cfg trigger.Config
					if err := json.Unmarshal(after, &cfg); err != nil {
						t.Fatal(err)
					}
					if method == http.MethodDelete {
						if len(cfg.Triggers) != 1 || cfg.Triggers[0].Name != "keep" {
							t.Errorf("unexpected delete result: %s", after)
						}
					} else if len(cfg.Triggers) != 1 || cfg.Triggers[0].Name != "replacement" {
						t.Errorf("unexpected replacement: %s", after)
					}
				}
			})
		}
	}
}
