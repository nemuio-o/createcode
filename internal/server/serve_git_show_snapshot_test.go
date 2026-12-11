package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/gitops"
	"github.com/nemuio-o/createcode/internal/session"
)

// showAuthorizationContext injects the ref move at the diff authorization
// boundary, after Show has returned its captured patch.
// This test-only context needs no production hook, sleeps, or racing goroutine.
type showAuthorizationContext struct {
	context.Context
	move func()
}

func (c *showAuthorizationContext) Value(key any) any {
	if _, ok := key.(authCtxKey); ok && c.move != nil {
		pcs := make([]uintptr, 16)
		n := runtime.Callers(2, pcs)
		frames := runtime.CallersFrames(pcs[:n])
		for {
			frame, more := frames.Next()
			if strings.HasSuffix(frame.Function, "(*server).authorizeBackupDiff") {
				move := c.move
				c.move = nil
				move()
				break
			}
			if !more {
				break
			}
		}
	}
	return c.Context.Value(key)
}

// Host-authorized execution only: every Git invocation targets a t.TempDir repo.
// This is an expected-security regression, not an assertion that leakage is OK.
func TestGitShowAuthorizationSnapshot(t *testing.T) {
	s := newTestServerAt(t, filepath.Join(t.TempDir(), "source.db"), 2, time.Second)
	const private = "synthetic-show-snapshot-private-marker"
	const ordinary = "synthetic-show-snapshot-ordinary-marker"
	if _, err := s.st.CreateTemporarySession(t.Context(), "snapshot-op", "snapshot-request", t.TempDir(), private, "fixture", "owner"); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(t.TempDir(), "backup.db")
	if err := s.st.Backup(t.Context(), backupPath); err != nil {
		t.Fatal(err)
	}
	backup := mustReadFile(t, backupPath)
	if session.ClassifyDatabaseBackupContent(t.Context(), backup) != session.DatabaseBackupRecognized {
		t.Fatal("fixture is not a recognized backup")
	}
	for _, shape := range []string{"root", "single_parent", "merge"} {
		t.Run(shape, func(t *testing.T) {
			repo := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				out, failed := runGit(repo, args...)
				if failed {
					t.Fatalf("disposable Git %s failed: %s", args[0], out)
				}
				return strings.TrimSpace(out)
			}
			write := func(name string, data []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(repo, name), data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			git("init")
			git("config", "user.email", "fixture@example.invalid")
			git("config", "user.name", "Disposable fixture")
			write(".gitattributes", []byte("artifact diff\n"))
			write("artifact", []byte(ordinary+"\n"))
			git("add", ".")
			ordinaryTree := git("write-tree")
			b := git("commit-tree", ordinaryTree, "-m", "ordinary B")
			write("artifact", []byte("second-parent-marker\n"))
			git("add", "artifact")
			secondParentTree := git("write-tree")
			p := git("commit-tree", secondParentTree, "-m", "second parent")
			parents := []string{}
			if shape != "root" {
				parents = append(parents, "-p", b)
			}
			if shape == "merge" {
				parents = append(parents, "-p", p)
			}
			for _, protected := range []bool{true, false} {
				data, marker := backup, private
				if !protected {
					data, marker = []byte(ordinary+" changed\n"), ordinary
				}
				write("artifact", data)
				git("add", "artifact")
				tree := git("write-tree")
				a := git(append([]string{"commit-tree", tree, "-m", "captured A"}, parents...)...)
				for _, control := range []struct {
					revision  string
					protected bool
				}{{a, protected}, {b, false}} {
					found, err := gitops.DiffContains(t.Context(), repo, control.revision, func(data []byte) bool {
						return session.ClassifyDatabaseBackupContent(t.Context(), data) != session.DatabaseBackupUnrelated
					})
					if err != nil || found != control.protected {
						t.Fatalf("stable blob control: protected=%t want=%t err=%v", found, control.protected, err)
					}
				}
				for _, admin := range []bool{false, true} {
					git("update-ref", "refs/heads/probe", a)
					captured, err := gitops.Show(t.Context(), repo, "probe", "")
					if err != nil || captured["revision"] != a || (shape != "merge" && !strings.Contains(captured["diff"], marker)) {
						t.Fatalf("capture control failed: revision=%q marker=%q err=%v", captured["revision"], marker, err)
					}
					if session.ClassifyDatabaseBackupContent(t.Context(), []byte(captured["diff"])) != session.DatabaseBackupUnrelated {
						t.Fatal("patch text unexpectedly classified; does not isolate blob authorization")
					}
					ctx := &showAuthorizationContext{Context: context.WithValue(t.Context(), authCtxKey{}, authInfo{subject: "reader", scopes: map[string]bool{"read": true, "admin": admin}})}
					moved := false
					ctx.move = func() {
						git("update-ref", "refs/heads/probe", b, a)
						moved = true
					}
					req := httptest.NewRequest(http.MethodGet, "/api/v1/git/show?cwd="+url.QueryEscape(repo)+"&revision=probe", nil).WithContext(ctx)
					response := httptest.NewRecorder()
					s.handleGitShow(response, req)
					if !moved || git("rev-parse", "probe") != b {
						t.Fatal("authorization-boundary injection did not move revision to B")
					}
					if protected && !admin {
						if response.Code != http.StatusForbidden {
							t.Errorf("protected=%t admin=%t status=%d, want 403", protected, admin, response.Code)
						}
						for _, secret := range [][]byte{[]byte(private), []byte("SQLite format 3"), backup} {
							if bytes.Contains(response.Body.Bytes(), secret) {
								t.Error("non-admin denial leaked protected fixture content")
							}
						}
					} else {
						var got map[string]string
						wantMarker := marker
						if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil || response.Code != http.StatusOK || got["revision"] != a || (shape != "merge" && !strings.Contains(got["diff"], wantMarker)) {
							t.Errorf("protected=%t admin=%t captured-A control failed: status=%d decode=%v revision=%q want=%q marker-present=%t", protected, admin, response.Code, err, got["revision"], a, strings.Contains(got["diff"], wantMarker))
						}
					}
					if !bytes.Equal(mustReadFile(t, filepath.Join(repo, "artifact")), data) {
						t.Fatal("read changed fixture artifact")
					}
				}
			}
		})
	}
}
