package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

func createTempSessionWithWorkspace(t *testing.T, s *server, op string) session.Session {
	t.Helper()
	ctx := context.Background()
	sess, err := s.st.CreateTemporarySession(ctx, op, "req-"+op, s.tempWorkspaceRoot, "temp", "m", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sess.CWD, "file.txt"), []byte("temp content"), 0o600); err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestDeleteSessionRemovesTemporaryWorkspace(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	sess := createTempSessionWithWorkspace(t, s, "delete-temp")
	folder := filepath.Join(s.tempWorkspaceRoot, sess.ID)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/sessions/"+sess.ID, nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Lstat(folder); !os.IsNotExist(err) {
		t.Fatalf("temporary workspace still present: %v", err)
	}
}

func TestDeleteSessionKeepsProjectWorkspace(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "keep.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := s.st.CreateProjectSession(context.Background(), "project", project, "m")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/sessions/"+id, nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(project, "keep.txt")); err != nil {
		t.Fatalf("project workspace removed: %v", err)
	}
}

func TestPurgeEndpointsRemoveTemporaryWorkspaces(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	s.token = "root-token"
	ctx := context.Background()

	do := func(method, path, body, key string) int {
		req, err := http.NewRequest(method, path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer root-token")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		s.handler().ServeHTTP(rec, req)
		return rec.Code
	}
	folderGone := func(folder string) {
		t.Helper()
		if _, err := os.Lstat(folder); !os.IsNotExist(err) {
			t.Fatalf("temporary workspace %s still present: %v", folder, err)
		}
	}

	trashPurge := createTempSessionWithWorkspace(t, s, "trash-purge")
	if err := s.st.SetTrashed(ctx, trashPurge.ID); err != nil {
		t.Fatal(err)
	}
	if code := do(http.MethodPost, "/api/v1/trash/purge", `{"confirm":true}`, "trash-purge-key"); code != http.StatusOK {
		t.Fatalf("trash purge status = %d", code)
	}
	folderGone(filepath.Join(s.tempWorkspaceRoot, trashPurge.ID))

	trashClear := createTempSessionWithWorkspace(t, s, "trash-clear")
	if err := s.st.SetTrashed(ctx, trashClear.ID); err != nil {
		t.Fatal(err)
	}
	if code := do(http.MethodDelete, "/api/v1/trash", "", ""); code != http.StatusOK {
		t.Fatalf("trash clear status = %d", code)
	}
	folderGone(filepath.Join(s.tempWorkspaceRoot, trashClear.ID))

	oldPurge := createTempSessionWithWorkspace(t, s, "old-purge")
	if _, err := s.st.DB().Exec(`UPDATE sessions SET updated_at=? WHERE id=?`, time.Now().Add(-48*time.Hour).UnixMilli(), oldPurge.ID); err != nil {
		t.Fatal(err)
	}
	if code := do(http.MethodPost, "/api/v1/purge", `{"older_than_days":1,"confirm":true}`, "old-purge-key"); code != http.StatusOK {
		t.Fatalf("purge status = %d", code)
	}
	folderGone(filepath.Join(s.tempWorkspaceRoot, oldPurge.ID))
}
