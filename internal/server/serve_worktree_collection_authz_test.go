package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorktreeCollectionAuthorization(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "collection", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	initRepo := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"init"}, {"-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "fixture"}} {
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
	}
	initRepo(sess.CWD)
	ordinary := t.TempDir()
	initRepo(ordinary)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			// GET uses an explicit cwd when supplied and the process directory otherwise.
			t.Chdir(sess.CWD)
			for i, tc := range []struct {
				name, subject, session string
				want                   int
			}{
				{"unauthenticated", "", sess.ID, http.StatusUnauthorized},
				{"foreign", "other", sess.ID, http.StatusForbidden},
				{"missing-session", "owner", "", http.StatusConflict},
				{"wrong-session", "owner", "wrong", http.StatusConflict},
				{"foreign-missing-session", "other", "", http.StatusConflict},
				{"owner", "owner", sess.ID, http.StatusOK},
				{"fallback-foreign", "other", sess.ID, http.StatusForbidden},
				{"fallback-owner", "owner", sess.ID, http.StatusOK},
				{"ordinary", "other", "", http.StatusOK},
			} {
				t.Run(tc.name, func(t *testing.T) {
					root := sess.CWD
					if tc.name == "ordinary" {
						root = ordinary
						t.Chdir(root)
					}
					name := "collection-" + strings.ToLower(method) + "-" + string(rune('a'+i))
					cwd := root
					if strings.HasPrefix(tc.name, "fallback-") {
						cwd = ""
					}
					body, err := json.Marshal(map[string]string{"cwd": cwd, "name": name, "sessionID": tc.session})
					if err != nil {
						t.Fatal(err)
					}
					req, err := http.NewRequest(method, ts.URL+"/api/v1/worktrees?cwd="+url.QueryEscape(ordinary)+"&sessionID="+url.QueryEscape(tc.session), strings.NewReader(string(body)))
					if method == http.MethodGet {
						query := url.Values{"sessionID": {tc.session}}
						if !strings.HasPrefix(tc.name, "fallback-") {
							query.Set("cwd", root)
						}
						req, err = http.NewRequest(method, ts.URL+"/api/v1/worktrees?"+query.Encode(), nil)
					}
					if err != nil {
						t.Fatal(err)
					}
					if tc.subject != "" {
						req.Header.Set("Authorization", "Bearer "+tc.subject+"-token")
					}
					req.Header.Set("Content-Type", "application/json")
					resp, err := ts.Client().Do(req)
					if err != nil {
						t.Fatal(err)
					}
					data, err := io.ReadAll(resp.Body)
					resp.Body.Close()
					if err != nil {
						t.Fatal(err)
					}
					want := tc.want
					if want == http.StatusOK && method == http.MethodPost {
						want = http.StatusCreated
					}
					if resp.StatusCode != want {
						t.Errorf("status=%d want=%d body=%s", resp.StatusCode, want, data)
					}
					if tc.want >= 400 {
						if strings.Contains(string(data), sess.CWD) {
							t.Error("denial disclosed workspace path")
						}
						if method == http.MethodPost {
							if _, err := os.Stat(filepath.Join(root, ".createcode", "worktrees", name)); !os.IsNotExist(err) {
								t.Errorf("denied POST created worktree: %v", err)
							}
						}
					}
				})
			}
		})
	}
}
