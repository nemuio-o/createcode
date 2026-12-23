package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/session"
)

// startRun gives the session a live run that ends shortly after it is cancelled.
func startRun(t *testing.T, s *server, sessionID string) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	runID, _, err := s.ledger.Begin(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	s.live.Add(runID, sessionID, cancel)
	go func() {
		<-ctx.Done()
		time.Sleep(150 * time.Millisecond)
		_ = s.ledger.Finish(context.Background(), runID, run.StatusCancelled)
		s.live.Remove(runID)
	}()
	return ctx
}

func TestRunningSessionIsRemovedOnlyAfterStopping(t *testing.T) {
	cases := []struct {
		name                     string
		trashed                  bool
		method, path, stopPath   string
		body, stopBody           string
		wantCode                 int
		keepsSession, keepsFiles bool
	}{
		{name: "delete", method: "DELETE", path: "/api/v1/sessions/{id}", stopPath: "/api/v1/sessions/{id}?stopRunning=true", wantCode: 204},
		{name: "trash", method: "POST", path: "/api/v1/sessions/{id}/trash", stopPath: "/api/v1/sessions/{id}/trash?stopRunning=true", wantCode: 204, keepsSession: true, keepsFiles: true},
		{name: "empty trash", trashed: true, method: "POST", path: "/api/v1/trash/purge", stopPath: "/api/v1/trash/purge", body: `{"confirm":true}`, stopBody: `{"confirm":true,"stopRunning":true}`, wantCode: 200},
		{name: "clear trash", trashed: true, method: "DELETE", path: "/api/v1/trash", stopPath: "/api/v1/trash?stopRunning=true", wantCode: 200},
		{name: "purge by age", method: "POST", path: "/api/v1/purge", stopPath: "/api/v1/purge", body: `{"older_than_days":1,"confirm":true}`, stopBody: `{"older_than_days":1,"confirm":true,"stopRunning":true}`, wantCode: 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t, 1, time.Second)
			s.token = "root-token"
			sess := createTempSessionWithWorkspace(t, s, "op")
			file := filepath.Join(s.tempWorkspaceRoot, sess.ID, "file.txt")
			if tc.trashed {
				if err := s.st.SetTrashed(t.Context(), sess.ID); err != nil {
					t.Fatal(err)
				}
			}
			running := startRun(t, s, sess.ID)
			if _, err := s.st.DB().Exec(`UPDATE sessions SET updated_at=1 WHERE id=?`, sess.ID); err != nil {
				t.Fatal(err)
			}
			do := func(path, body string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(tc.method, strings.ReplaceAll(path, "{id}", sess.ID), strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer root-token")
				req.Header.Set("Idempotency-Key", tc.name+body+path)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				s.handler().ServeHTTP(rec, req)
				return rec
			}

			rec := do(tc.path, tc.body)
			var problem struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &problem)
			if rec.Code != http.StatusConflict || problem.Code != codeRunActive {
				t.Fatalf("without stopRunning = %d %s", rec.Code, rec.Body)
			}
			if running.Err() != nil {
				t.Fatal("a refused request stopped the run")
			}
			if _, err := os.Stat(file); err != nil {
				t.Fatalf("a refused request removed the workspace: %v", err)
			}

			if rec := do(tc.stopPath, tc.stopBody); rec.Code != tc.wantCode {
				t.Fatalf("with stopRunning = %d %s", rec.Code, rec.Body)
			}
			if running.Err() == nil {
				t.Error("the run was not stopped")
			}
			if _, err := s.st.GetSession(t.Context(), sess.ID); (err == nil) != tc.keepsSession {
				t.Errorf("session after: err=%v", err)
			}
			if _, err := os.Stat(file); (err == nil) != tc.keepsFiles {
				t.Errorf("workspace after: err=%v", err)
			}
		})
	}
}

func TestDeletedTemporaryUsageStaysWithItsOwner(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	sess := createTempSessionWithWorkspace(t, s, "usage")
	if _, err := s.st.DB().Exec(`INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown) VALUES('2026-12-01',?,'m',10,2,0)`, sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.DeleteSession(t.Context(), sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.SweepOrphanedData(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		subject string
		scoped  bool
		want    int
	}{{"owner", true, 1}, {"bob", true, 0}, {"", true, 0}, {"", false, 1}} {
		var rows []session.DailyUsageRow
		rows, err := s.st.DailyUsage(t.Context(), "", tc.subject, tc.scoped)
		if err != nil {
			t.Fatal(err)
		}
		since, err := s.st.RecordingSince(t.Context(), tc.subject, tc.scoped)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != tc.want || (since != "") != (tc.want == 1) {
			t.Errorf("subject %q scoped=%v: rows=%v since=%q, want %d", tc.subject, tc.scoped, rows, since, tc.want)
		}
	}
}

func deleteWithStop(t *testing.T, s *server, sessionID string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/sessions/"+sessionID+"?stopRunning=true", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete with stopRunning = %d %s", rec.Code, rec.Body)
	}
}

func TestPurgeKeepsTheFolderOfAThreadItKeeps(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	sess := createTempSessionWithWorkspace(t, s, "purge-kept")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runID, _, err := s.ledger.Begin(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.live.Add(runID, sess.ID, cancel)
	go func() {
		<-ctx.Done()
		// The stopped run saves its turn, so the thread is no longer old.
		_ = s.st.AppendMessages(context.Background(), sess.ID, []provider.Message{{Role: provider.RoleUser, Content: "back after a month"}})
		_ = s.ledger.Finish(context.Background(), runID, run.StatusCancelled)
		s.live.Remove(runID)
	}()
	if _, err := s.st.DB().Exec(`UPDATE sessions SET updated_at=1 WHERE id=?`, sess.ID); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/purge", strings.NewReader(`{"older_than_days":30,"confirm":true,"stopRunning":true}`))
	req.Header.Set("Idempotency-Key", "purge-kept")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"purged":0`) {
		t.Fatalf("purge = %d %s", rec.Code, rec.Body)
	}
	if _, err := s.st.GetSession(t.Context(), sess.ID); err != nil {
		t.Fatalf("thread after purge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sess.CWD, "file.txt")); err != nil {
		t.Fatalf("the thread was kept but its files were removed: %v", err)
	}
}

func TestStopBeforeDeleteLeavesOtherRunsAlone(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	long, err := s.st.CreateProjectSession(t.Context(), "long run", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	dead, err := s.st.CreateProjectSession(t.Context(), "run of a process that is gone", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	longRun, lease, err := s.ledger.Begin(t.Context(), long)
	if err != nil {
		t.Fatal(err)
	}
	s.live.Add(longRun, long, func() {})
	if _, _, err := s.ledger.Begin(t.Context(), dead); err != nil {
		t.Fatal(err)
	}
	// Both leases have expired, as they do after 30 minutes.
	if _, err := s.st.DB().Exec(`UPDATE process_lease SET expires_at=?`, time.Now().Add(-time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	deleteWithStop(t, s, dead)
	got, err := s.ledger.GetRun(t.Context(), longRun)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != run.StatusRunning {
		t.Fatalf("the long run of the other thread = %s", got.Status)
	}
	if err := s.ledger.FinishOwned(t.Context(), longRun, lease, run.StatusCompleted); err != nil {
		t.Fatalf("finish the long run: %v", err)
	}
}

func TestDeleteCancelsAWaitingAgentRun(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	id, err := s.st.CreateProjectSession(t.Context(), "waiting", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.AdmitRun(t.Context(), id, "p", "build", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	deleteWithStop(t, s, id)
}

func TestDeleteStopsAScheduledRun(t *testing.T) {
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	model := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer model.Close()
	defer close(release)
	dir := t.TempDir()
	s := newTestServer(t, 2, time.Second)
	setRunEnv(t, model.URL, dir)
	t.Setenv("CREATECODE_MODEL", "test-model")
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-config"))
	id, err := s.st.CreateProjectSession(t.Context(), "scheduled", dir, "test-model")
	if err != nil {
		t.Fatal(err)
	}
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sch.Add(t.Context(), schedule.Item{SessionID: id, Cwd: dir, Prompt: "x", Mode: "plan", RunAt: time.Now().Add(-time.Minute).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = runDueSchedulesWith(ctx, s.st)
	}()
	defer func() {
		cancel()
		<-done
	}()
	select {
	case <-entered:
	case <-time.After(20 * time.Second):
		t.Fatal("the scheduled run sent no request")
	}
	deleteWithStop(t, s, id)
}
