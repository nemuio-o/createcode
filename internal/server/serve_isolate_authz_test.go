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
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/worktree"
)

func TestIsolateWorkspaceAuthorization(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	isolateRoot, err := os.MkdirTemp(os.TempDir(), "cci-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(isolateRoot) })
	t.Setenv("CREATECODE_ISOLATE_ROOT", isolateRoot)
	s.token = "fixture-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write admin", hashToken(subject+"-fixture")); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.st.SeedAPIToken(t.Context(), "reader", "read write", hashToken("owner-reader")); err != nil {
		t.Fatal(err)
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "isolate", "fixture", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	initRepo := func(root string) {
		t.Helper()
		if err := os.MkdirAll(root, 0755); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"init"}, {"-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "fixture"}} {
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git: %v: %s", err, out)
			}
		}
	}
	initRepo(sess.CWD)
	ordinary := t.TempDir()
	initRepo(ordinary)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	t.Run("replay", func(t *testing.T) {
		t.Chdir(sess.CWD)
		body, err := json.Marshal(map[string]any{
			"sessionID":     sess.ID,
			"name":          "replay",
			"command":       "echo isolate-fixture >> replay-count.txt & type replay-count.txt",
			"keep":          true,
			"allowReadDirs": []string{ordinary},
		})
		if err != nil {
			t.Fatal(err)
		}
		var firstOwnerResponse []byte
		for index, token := range []string{"owner-fixture", "owner-fixture", "other-fixture", "fixture-admin", "owner-reader"} {
			req, err := http.NewRequest("POST", ts.URL+"/api/v1/isolate?cwd="+url.QueryEscape(ordinary), strings.NewReader(string(body)))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Idempotency-Key", "isolate-replay")
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			want := 403
			// The server (settings) token may use another subject's temporary
			// workspace; only other API subjects and readers are refused.
			if token == "owner-fixture" || token == "fixture-admin" {
				want = 200
				if runtime.GOOS != "windows" {
					want = http.StatusNotImplemented
				}
			}
			if resp.StatusCode != want {
				t.Errorf("%s replay status=%d want=%d body=%s", token, resp.StatusCode, want, data)
			}
			if token == "owner-fixture" {
				if firstOwnerResponse == nil {
					firstOwnerResponse = data
				} else if index == 1 && resp.StatusCode == http.StatusOK && string(data) != string(firstOwnerResponse) {
					t.Errorf("idempotent replay response changed: first=%s replay=%s", firstOwnerResponse, data)
				}
			}
		}
		clonePath, err := worktree.IsolatedClonePath(isolateRoot, sess.CWD, "replay")
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" {
			// Strict isolation needs Windows AppContainer. Elsewhere the
			// server refuses with 501 and must not run the command or leave
			// a clone behind.
			if _, err := os.Stat(clonePath); !os.IsNotExist(err) {
				t.Fatalf("refused isolate left a clone: %v", err)
			}
			return
		}
		count, err := os.ReadFile(filepath.Join(clonePath, "replay-count.txt"))
		if err != nil {
			t.Fatalf("read replay execution marker: %v", err)
		}
		// The owner's resend replays (one run); the server token is another
		// caller, so the same key runs once more for it instead of receiving
		// the owner's cached response.
		if lines := strings.Fields(string(count)); len(lines) != 2 {
			t.Fatalf("same idempotency key ran command %d times, want 2 (owner once, operator once); output=%q", len(lines), count)
		}
		var replayResult struct {
			AllowReadDirs []string `json:"allowReadDirs"`
		}
		if err := json.Unmarshal(firstOwnerResponse, &replayResult); err != nil {
			t.Errorf("decode successful isolate response: %v", err)
		} else if len(replayResult.AllowReadDirs) != 1 || replayResult.AllowReadDirs[0] != ordinary {
			t.Errorf("successful response read roots=%v want [%s]", replayResult.AllowReadDirs, ordinary)
		}
		if err := worktree.RemoveIsolatedClone(isolateRoot, sess.CWD, "replay"); err != nil {
			t.Fatalf("remove replay clone: %v", err)
		}
	})
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			t.Chdir(sess.CWD)
			for _, tc := range []struct {
				name, token, session string
				want                 int
			}{
				{"unauthenticated", "", sess.ID, 401},
				{"foreign-admin", "other-fixture", sess.ID, 403},
				{"fallback-admin", "fixture-admin", sess.ID, 200},
				{"missing-session", "owner-fixture", "", 409},
				{"wrong-session", "owner-fixture", "wrong", 409},
				{"owner", "owner-fixture", sess.ID, 200},
				{"fallback-owner", "owner-fixture", sess.ID, 200},
				{"non-admin", "owner-reader", sess.ID, 403},
				{"missing-key", "owner-fixture", sess.ID, 200},
				{"ordinary", "other-fixture", "", 200},
			} {
				t.Run(tc.name, func(t *testing.T) {
					root := sess.CWD
					if tc.name == "ordinary" {
						root = ordinary
						t.Chdir(root)
					}
					cwd := root
					if tc.name == "fallback-owner" {
						cwd = ""
					}
					body, err := json.Marshal(map[string]any{"cwd": cwd, "sessionID": tc.session, "name": tc.name, "command": "echo isolate-fixture", "keep": true})
					if err != nil {
						t.Fatal(err)
					}
					req, err := http.NewRequest(method, ts.URL+"/api/v1/isolate?sessionID="+url.QueryEscape(tc.session), strings.NewReader(string(body)))
					if err != nil {
						t.Fatal(err)
					}
					if tc.token != "" {
						req.Header.Set("Authorization", "Bearer "+tc.token)
					}
					req.Header.Set("Content-Type", "application/json")
					if tc.name != "missing-key" {
						req.Header.Set("Idempotency-Key", "isolate-"+tc.name)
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
					want := tc.want
					if method == http.MethodPost && runtime.GOOS != "windows" && want == http.StatusOK {
						want = http.StatusNotImplemented
					}
					if method == "POST" && tc.name == "non-admin" {
						want = 403
					}
					if method == "POST" && tc.name == "missing-key" {
						want = 400
					}
					if resp.StatusCode != want {
						t.Errorf("status=%d want=%d body=%s", resp.StatusCode, want, data)
					}
					if want >= 400 && method == "POST" {
						clonePath, pathErr := worktree.IsolatedClonePath(isolateRoot, root, tc.name)
						if pathErr != nil {
							t.Errorf("resolve denied isolate path: %v", pathErr)
						} else if _, err := os.Stat(clonePath); !os.IsNotExist(err) {
							t.Errorf("denied POST left isolate clone: %v", err)
						}
					}
					if want == http.StatusOK && method == http.MethodPost && !strings.Contains(string(data), "isolate-fixture") {
						t.Errorf("missing command output: %s", data)
					}
				})
			}
		})
	}
}

func TestIsolateAvailabilityUsesRequestedWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	sess, err := s.st.CreateTemporarySession(t.Context(), "isolate-availability", "fixture", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	for _, tc := range []struct {
		name      string
		sessionID string
		want      int
	}{
		{name: "foreign session is denied for the requested temporary workspace", sessionID: "other-session", want: http.StatusConflict},
		{name: "owning session can query availability for its workspace", sessionID: sess.ID, want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqURL := ts.URL + "/api/v1/isolate?cwd=" + url.QueryEscape(sess.CWD) + "&sessionID=" + url.QueryEscape(tc.sessionID)
			resp, err := http.Get(reqURL)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				raw, _ := io.ReadAll(resp.Body)
				t.Fatalf("GET isolate availability = %d, want %d: %s", resp.StatusCode, tc.want, raw)
			}
			if tc.want == http.StatusOK {
				var result map[string]any
				if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
					t.Fatal(err)
				}
				if _, ok := result["available"].(bool); !ok {
					t.Fatalf("availability response = %+v", result)
				}
			}
		})
	}
}
