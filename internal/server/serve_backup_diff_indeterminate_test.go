package server

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/gitops"
	"github.com/nemuio-o/createcode/internal/session"
)

// Run through the host-authorized test path: Git touches only t.TempDir repos.
// Covers modified files, working deletion, and single-parent committed addition/deletion.
// Staged-only, root, merge, and rename diffs remain outside this matrix.
func TestBackupIndeterminateDiffBoundary(t *testing.T) {
	s := newTestServerAt(t, filepath.Join(t.TempDir(), "source.db"), 2, time.Second)
	s.token = "synthetic-server"
	for _, actor := range []struct{ subject, scopes string }{
		{"owner", "read write"}, {"foreign-reader", "read"}, {"admin", "read admin"},
	} {
		if err := s.st.SeedAPIToken(t.Context(), actor.subject, actor.scopes, hashToken("synthetic-"+actor.subject)); err != nil {
			t.Fatal(err)
		}
	}
	const marker = "synthetic-private-diff-marker"
	if _, err := s.st.CreateTemporarySession(t.Context(), "synthetic-operation", "synthetic-request", t.TempDir(), marker, "fixture", "owner"); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(t.TempDir(), "backup.db")
	if err := s.st.Backup(t.Context(), backupPath); err != nil {
		t.Fatal(err)
	}
	backup := mustReadFile(t, backupPath)
	invalidPage := bytes.Clone(backup)
	invalidPage[16], invalidPage[17] = 0, 3
	// A malformed schema preserves the SQLite header and retained fixture bytes.
	db, err := sql.Open("sqlite", backupPath)
	if err != nil {
		t.Fatal(err)
	}
	_, mutateErr := db.Exec(`PRAGMA writable_schema=ON; INSERT INTO sqlite_schema(type,name,tbl_name,rootpage,sql) VALUES('view','probe_bad','probe_bad',0,'CREATE VIEW probe_bad AS SELECT FROM'); PRAGMA writable_schema=OFF`)
	closeErr := db.Close()
	if mutateErr != nil || closeErr != nil {
		t.Fatalf("schema fixture: %v; close: %v", mutateErr, closeErr)
	}
	invalidSchema := mustReadFile(t, backupPath)
	ordinaryPath := filepath.Join(t.TempDir(), "ordinary.db")
	db, err = sql.Open("sqlite", ordinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	_, createErr := db.Exec(`CREATE TABLE sessions(id TEXT); CREATE TABLE messages(body TEXT); INSERT INTO messages VALUES('synthetic ordinary diff marker')`)
	closeErr = db.Close()
	if createErr != nil || closeErr != nil {
		t.Fatalf("ordinary fixture: %v; close: %v", createErr, closeErr)
	}
	ordinary := mustReadFile(t, ordinaryPath)
	handler := s.handler()
	for _, fixture := range []struct {
		name  string
		data  []byte
		class session.DatabaseBackupClassification
	}{
		{"invalid_page", invalidPage, session.DatabaseBackupIndeterminate},
		{"invalid_schema", invalidSchema, session.DatabaseBackupIndeterminate},
		{"unrelated_sqlite", ordinary, session.DatabaseBackupUnrelated},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			if got := session.ClassifyDatabaseBackupContent(t.Context(), fixture.data); got != fixture.class {
				t.Fatalf("classification=%v, want %v", got, fixture.class)
			}
			protected := fixture.class == session.DatabaseBackupIndeterminate
			if protected && !bytes.Contains(fixture.data, []byte(marker)) {
				t.Fatal("fixture lost private marker")
			}
			for _, side := range []string{"base", "target", "addition", "deletion"} {
				t.Run(side, func(t *testing.T) {
					repo := t.TempDir()
					git := func(args ...string) {
						t.Helper()
						if _, failed := runGit(repo, args...); failed {
							t.Fatalf("disposable Git %s failed", args[0])
						}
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
					// Force text output so denial assertions exercise a disclosure-capable diff.
					write(".gitattributes", []byte("artifact diff\n"))
					base, target := []byte("ordinary replacement\n"), fixture.data
					if side == "base" {
						base, target = target, base
					}
					if side == "deletion" {
						base = fixture.data
					}
					if side != "addition" {
						write("artifact", base)
					}
					git("add", ".")
					git("commit", "-m", "baseline")
					if side == "deletion" {
						if err := os.Remove(filepath.Join(repo, "artifact")); err != nil {
							t.Fatal(err)
						}
					} else {
						write("artifact", target)
					}
					revisions := []string{"", "HEAD"}
					if side == "addition" {
						// Untracked additions are not part of the working diff API.
						revisions = []string{"HEAD"}
					}
					attributes := mustReadFile(t, filepath.Join(repo, ".gitattributes"))
					for _, revision := range revisions {
						if revision != "" {
							git("add", "artifact")
							git("commit", "-m", "target")
						}
						found, err := gitops.DiffContains(t.Context(), repo, revision, func(data []byte) bool {
							return session.ClassifyDatabaseBackupContent(t.Context(), data) != session.DatabaseBackupUnrelated
						})
						if err != nil || found != protected {
							t.Fatalf("DiffContains revision=%q found=%t err=%v", revision, found, err)
						}
						endpoint := "/api/v1/diff?cwd=" + url.QueryEscape(repo)
						if revision != "" {
							endpoint = "/api/v1/git/show?revision=HEAD&cwd=" + url.QueryEscape(repo)
						}
						for _, actor := range []string{"foreign-reader", "owner", "admin"} {
							req := httptest.NewRequest(http.MethodGet, endpoint, nil)
							req.Header.Set("Authorization", "Bearer synthetic-"+actor)
							response := httptest.NewRecorder()
							handler.ServeHTTP(response, req)
							body := response.Body.Bytes()
							want := http.StatusOK
							if protected && actor != "admin" {
								want = http.StatusForbidden
								for _, forbidden := range [][]byte{[]byte(marker), []byte("SQLite format 3"), fixture.data} {
									if bytes.Contains(body, forbidden) {
										t.Fatal("denial disclosed fixture bytes")
									}
								}
							} else {
								visible := marker
								if !protected {
									visible = "synthetic ordinary diff marker"
								}
								if !bytes.Contains(body, []byte(visible)) {
									t.Fatal("allowed diff lacks expected fixture marker")
								}
							}
							if response.Code != want {
								t.Fatalf("actor=%s revision=%q status=%d, want %d", actor, revision, response.Code, want)
							}
						}
						if side == "deletion" {
							if _, err := os.Lstat(filepath.Join(repo, "artifact")); !os.IsNotExist(err) {
								t.Fatalf("read probes recreated deleted artifact or stat failed: %v", err)
							}
						} else if !bytes.Equal(mustReadFile(t, filepath.Join(repo, "artifact")), target) {
							t.Fatal("read probes changed artifact")
						}
						if !bytes.Equal(mustReadFile(t, filepath.Join(repo, ".gitattributes")), attributes) {
							t.Fatal("read probes changed attributes")
						}
					}
				})
			}
		})
	}
}
