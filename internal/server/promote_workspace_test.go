package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

var promoteTestKeys atomic.Int64

func promoteRequest(t *testing.T, s *server, sessionID, body string) *httptest.ResponseRecorder {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "/api/v1/sessions/"+sessionID+"/promote", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "promote-"+sessionID+"-"+strconv.FormatInt(promoteTestKeys.Add(1), 10))
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	return rec
}

func writePromoteFixture(t *testing.T, root, rel, content string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPromoteTemporarySessionDryRunConflictAndMove(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	projectDir := t.TempDir()
	if err := s.st.UpsertProject(ctx, projectDir, "Project One"); err != nil {
		t.Fatal(err)
	}
	otherDir := t.TempDir()
	if err := s.st.UpsertProject(ctx, otherDir, "Other"); err != nil {
		t.Fatal(err)
	}
	sess, err := s.st.CreateTemporarySession(ctx, "promote-move", "req-promote-move", s.tempWorkspaceRoot, "promotetitlemarker", "m", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, sess.ID); err != nil {
		t.Fatal(err)
	}
	writePromoteFixture(t, sess.CWD, "file.txt", "temp content")
	writePromoteFixture(t, sess.CWD, "sub/nested.txt", "nested content")
	if err := s.st.SetProjectAssociation(ctx, sess.ID, otherDir); err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, sess.ID, []provider.Message{{Role: provider.RoleUser, Content: "promotemessagemarker"}}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(s.tempWorkspaceRoot, sess.ID)

	projectBody, _ := json.Marshal(projectDir)
	dry := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(projectBody)+`,"dryRun":true}`)
	if dry.Code != http.StatusOK {
		t.Fatalf("dry run status = %d, body=%s", dry.Code, dry.Body.String())
	}
	var plan PromoteResponse
	if err := json.Unmarshal(dry.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.Files, ",") != "file.txt,sub/nested.txt" || len(plan.Conflicts) != 0 {
		t.Fatalf("dry run plan = %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "file.txt")); !os.IsNotExist(err) {
		t.Fatalf("dry run created a destination file: %v", err)
	}
	if !sessStillTemporary(t, s, sess.ID) {
		t.Fatal("dry run changed the session's temporary state")
	}

	writePromoteFixture(t, projectDir, "file.txt", "existing content")
	conflictDry := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(projectBody)+`,"dryRun":true}`)
	if conflictDry.Code != http.StatusOK {
		t.Fatalf("conflict dry run status = %d, body=%s", conflictDry.Code, conflictDry.Body.String())
	}
	var conflictPlan PromoteResponse
	if err := json.Unmarshal(conflictDry.Body.Bytes(), &conflictPlan); err != nil {
		t.Fatal(err)
	}
	if strings.Join(conflictPlan.Conflicts, ",") != "file.txt" {
		t.Fatalf("conflict plan = %+v", conflictPlan)
	}

	withoutOverwrite := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(projectBody)+`}`)
	if withoutOverwrite.Code != http.StatusConflict {
		t.Fatalf("promote without overwrite status = %d, body=%s", withoutOverwrite.Code, withoutOverwrite.Body.String())
	}
	if data, _ := os.ReadFile(filepath.Join(projectDir, "file.txt")); string(data) != "existing content" {
		t.Fatalf("rejected promote changed the destination file: %q", data)
	}
	if !sessStillTemporary(t, s, sess.ID) {
		t.Fatal("rejected promote changed the session")
	}

	moved := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(projectBody)+`,"overwrite":["file.txt"]}`)
	if moved.Code != http.StatusOK {
		t.Fatalf("promote status = %d, body=%s", moved.Code, moved.Body.String())
	}
	var result PromoteResponse
	if err := json.Unmarshal(moved.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.Copied, ",") != "file.txt,sub/nested.txt" || strings.Join(result.Overwritten, ",") != "file.txt" {
		t.Fatalf("promote result = %+v", result)
	}
	if data, _ := os.ReadFile(filepath.Join(projectDir, "file.txt")); string(data) != "temp content" {
		t.Fatalf("destination file = %q, want temp content", data)
	}
	if data, _ := os.ReadFile(filepath.Join(projectDir, "sub", "nested.txt")); string(data) != "nested content" {
		t.Fatalf("nested file = %q", data)
	}
	updated, err := s.st.GetSession(ctx, sess.ID)
	if err != nil || updated.CWD != projectDir {
		t.Fatalf("session cwd after promote = %q, err=%v", updated.CWD, err)
	}
	if temporary, err := s.st.IsTemporarySession(ctx, sess.ID); err != nil || temporary {
		t.Fatalf("temporary after promote = %v, err=%v", temporary, err)
	}
	if path, ok, err := s.st.GetProjectAssociation(ctx, sess.ID); err != nil || ok || path != "" {
		t.Fatalf("association after promote = %q ok=%v err=%v", path, ok, err)
	}
	if _, err := os.Lstat(folder); !os.IsNotExist(err) {
		t.Fatalf("temporary folder still present after promote: %v", err)
	}
	sessionHits, _, _, err := s.st.SearchDocuments(ctx, "promotetitlemarker", session.SearchRequest{Kinds: []string{"session"}})
	if err != nil || len(sessionHits) != 1 || sessionHits[0].ProjectPath != projectDir {
		t.Fatalf("session search after promote = %+v, err=%v", sessionHits, err)
	}
	messageHits, _, _, err := s.st.SearchDocuments(ctx, "promotemessagemarker", session.SearchRequest{Kinds: []string{"message"}})
	if err != nil || len(messageHits) != 1 || messageHits[0].ProjectPath != projectDir {
		t.Fatalf("message search after promote = %+v, err=%v", messageHits, err)
	}
}

func sessStillTemporary(t *testing.T, s *server, sessionID string) bool {
	t.Helper()
	temporary, err := s.st.IsTemporarySession(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !temporary {
		return false
	}
	sess, err := s.st.GetSession(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return sameWorkspaceIdentity(sess.CWD, filepath.Join(s.tempWorkspaceRoot, sessionID))
}

func TestPromoteCopyFailureKeepsDatabaseAndListsCopiedFiles(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	projectDir := t.TempDir()
	if err := s.st.UpsertProject(ctx, projectDir, "Project"); err != nil {
		t.Fatal(err)
	}
	sess, err := s.st.CreateTemporarySession(ctx, "promote-fail", "req-promote-fail", s.tempWorkspaceRoot, "fail", "m", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, sess.ID); err != nil {
		t.Fatal(err)
	}
	writePromoteFixture(t, sess.CWD, "a.txt", "first")
	writePromoteFixture(t, sess.CWD, "b.txt", "second")
	promoteCopyHook = func(rel string) error {
		if rel == "b.txt" {
			return errors.New("simulated copy failure")
		}
		return nil
	}
	defer func() { promoteCopyHook = nil }()

	projectBody, _ := json.Marshal(projectDir)
	rec := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(projectBody)+`}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("promote failure status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var failure map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	copied, _ := failure["copied"].([]any)
	if len(copied) != 1 || copied[0] != "a.txt" {
		t.Fatalf("failure copied list = %v, body=%s", failure["copied"], rec.Body.String())
	}
	if data, _ := os.ReadFile(filepath.Join(projectDir, "a.txt")); string(data) != "first" {
		t.Fatalf("already copied file = %q", data)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("failed file exists: %v", err)
	}
	if !sessStillTemporary(t, s, sess.ID) {
		t.Fatal("failed copy switched the session to the project")
	}
	if _, err := os.Lstat(filepath.Join(s.tempWorkspaceRoot, sess.ID)); err != nil {
		t.Fatalf("temporary folder removed after failed copy: %v", err)
	}
}

func TestPromoteRejectsSymlinksGitCaseCollisionsAndNonTemporaryThreads(t *testing.T) {
	ctx := context.Background()
	if a, b, collision := detectPromoteCaseCollisions([]promoteEntry{{Rel: "A.txt"}, {Rel: "a.txt"}}, true); !collision || a != "A.txt" || b != "a.txt" {
		t.Fatalf("case-insensitive collision = %q %q %v", a, b, collision)
	}
	if _, _, collision := detectPromoteCaseCollisions([]promoteEntry{{Rel: "A.txt"}, {Rel: "a.txt"}}, false); collision {
		t.Fatal("case-sensitive file systems allow differently cased names")
	}

	t.Run("git folder", func(t *testing.T) {
		s := newTestServer(t, 1, time.Second)
		projectDir := t.TempDir()
		if err := s.st.UpsertProject(ctx, projectDir, "Project"); err != nil {
			t.Fatal(err)
		}
		sess, err := s.st.CreateTemporarySession(ctx, "promote-git", "req-promote-git", s.tempWorkspaceRoot, "git", "m", "owner")
		if err != nil {
			t.Fatal(err)
		}
		if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, sess.ID); err != nil {
			t.Fatal(err)
		}
		writePromoteFixture(t, sess.CWD, ".git/config", "git")
		projectBody, _ := json.Marshal(projectDir)
		rec := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(projectBody)+`,"dryRun":true}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), ".git") {
			t.Fatalf("git promote status = %d, body=%s", rec.Code, rec.Body.String())
		}
		if !sessStillTemporary(t, s, sess.ID) {
			t.Fatal("git rejection changed the session")
		}
	})

	t.Run("symbolic link", func(t *testing.T) {
		s := newTestServer(t, 1, time.Second)
		projectDir := t.TempDir()
		if err := s.st.UpsertProject(ctx, projectDir, "Project"); err != nil {
			t.Fatal(err)
		}
		sess, err := s.st.CreateTemporarySession(ctx, "promote-link", "req-promote-link", s.tempWorkspaceRoot, "link", "m", "owner")
		if err != nil {
			t.Fatal(err)
		}
		if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, sess.ID); err != nil {
			t.Fatal(err)
		}
		writePromoteFixture(t, sess.CWD, "target.txt", "target")
		if err := os.Symlink(filepath.Join(sess.CWD, "target.txt"), filepath.Join(sess.CWD, "link.txt")); err != nil {
			t.Skipf("symbolic links are unavailable here: %v", err)
		}
		projectBody, _ := json.Marshal(projectDir)
		rec := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(projectBody)+`,"dryRun":true}`)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "link.txt") {
			t.Fatalf("symlink promote status = %d, body=%s", rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(filepath.Join(projectDir, "link.txt")); !os.IsNotExist(err) {
			t.Fatalf("symlink was copied: %v", err)
		}
	})

	t.Run("case conflicts follow the destination file system", func(t *testing.T) {
		s := newTestServer(t, 1, time.Second)
		projectDir := t.TempDir()
		if err := s.st.UpsertProject(ctx, projectDir, "Project"); err != nil {
			t.Fatal(err)
		}
		sess, err := s.st.CreateTemporarySession(ctx, "promote-case", "req-promote-case", s.tempWorkspaceRoot, "case", "m", "owner")
		if err != nil {
			t.Fatal(err)
		}
		if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, sess.ID); err != nil {
			t.Fatal(err)
		}
		writePromoteFixture(t, projectDir, "Report.txt", "old")
		writePromoteFixture(t, sess.CWD, "report.txt", "new")
		projectBody, _ := json.Marshal(projectDir)
		rec := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(projectBody)+`,"dryRun":true}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("case dry run status = %d, body=%s", rec.Code, rec.Body.String())
		}
		var plan PromoteResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
			t.Fatal(err)
		}
		wantConflict := destinationCaseInsensitive(projectDir)
		hasConflict := len(plan.Conflicts) == 1 && plan.Conflicts[0] == "report.txt"
		if hasConflict != wantConflict {
			t.Fatalf("case conflict = %v, destination case-insensitive = %v, plan=%+v", hasConflict, wantConflict, plan)
		}
	})

	t.Run("non-temporary thread and unknown project", func(t *testing.T) {
		s := newTestServer(t, 1, time.Second)
		projectDir := t.TempDir()
		if err := s.st.UpsertProject(ctx, projectDir, "Project"); err != nil {
			t.Fatal(err)
		}
		id, err := s.st.CreateProjectSession(ctx, "project thread", projectDir, "m")
		if err != nil {
			t.Fatal(err)
		}
		projectBody, _ := json.Marshal(projectDir)
		rec := promoteRequest(t, s, id, `{"projectPath":`+string(projectBody)+`,"dryRun":true}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("non-temporary promote status = %d, body=%s", rec.Code, rec.Body.String())
		}
		sess, err := s.st.CreateTemporarySession(ctx, "promote-unknown", "req-promote-unknown", s.tempWorkspaceRoot, "unknown", "m", "owner")
		if err != nil {
			t.Fatal(err)
		}
		if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, sess.ID); err != nil {
			t.Fatal(err)
		}
		missingBody, _ := json.Marshal(filepath.Join(t.TempDir(), "missing"))
		missing := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(missingBody)+`}`)
		if missing.Code != http.StatusNotFound {
			t.Fatalf("unknown project status = %d, body=%s", missing.Code, missing.Body.String())
		}
	})
}

func TestPromoteKeepsTheFolderWhenARunStartsMeanwhile(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		writes     bool
	}{
		{name: "run started", code: "run active"},
		{name: "file written", code: "files changed", writes: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t, 1, time.Second)
			projectDir := t.TempDir()
			if err := s.st.UpsertProject(t.Context(), projectDir, "P"); err != nil {
				t.Fatal(err)
			}
			sess := createTempSessionWithWorkspace(t, s, "promote-race")
			late := filepath.Join(sess.CWD, "written-by-run.txt")
			promoteCopyHook = func(string) error {
				if tc.writes {
					return os.WriteFile(late, []byte("work"), 0o600)
				}
				_, _, err := s.ledger.Begin(context.Background(), sess.ID)
				return err
			}
			t.Cleanup(func() { promoteCopyHook = nil })
			project, err := json.Marshal(projectDir)
			if err != nil {
				t.Fatal(err)
			}
			rec := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(project)+`}`)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), tc.code) || !strings.Contains(rec.Body.String(), "file.txt") {
				t.Fatalf("promote = %d %s", rec.Code, rec.Body)
			}
			if !sessStillTemporary(t, s, sess.ID) {
				t.Fatal("the thread was moved")
			}
			if _, err := os.Stat(filepath.Join(sess.CWD, "file.txt")); err != nil {
				t.Fatalf("the temporary folder was removed: %v", err)
			}
			if _, err := os.Stat(late); tc.writes && err != nil {
				t.Fatalf("the new file was lost: %v", err)
			}
		})
	}
}

func TestPromoteOverwritesANameWithTwoDots(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	projectDir := t.TempDir()
	if err := s.st.UpsertProject(t.Context(), projectDir, "P"); err != nil {
		t.Fatal(err)
	}
	sess := createTempSessionWithWorkspace(t, s, "promote-dots")
	writePromoteFixture(t, sess.CWD, "v1..v2.diff", "new")
	writePromoteFixture(t, projectDir, "v1..v2.diff", "old")
	project, err := json.Marshal(projectDir)
	if err != nil {
		t.Fatal(err)
	}
	rec := promoteRequest(t, s, sess.ID, `{"projectPath":`+string(project)+`,"overwrite":["v1..v2.diff"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	if got, err := os.ReadFile(filepath.Join(projectDir, "v1..v2.diff")); err != nil || string(got) != "new" {
		t.Fatalf("file = %q, %v", got, err)
	}
}
