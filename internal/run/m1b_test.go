package run

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestMigrationsRecordedAndKindFilter(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	for _, v := range []int{50, 51, 52, 53} {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version=?`, v).Scan(&n); err != nil || n != 1 {
			t.Fatalf("migration version %d recorded = %d, err = %v", v, n, err)
		}
	}

	id, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.GetRun(ctx, id)
	if err != nil || r == nil || r.Kind != "agent" {
		t.Fatalf("run = %+v, err = %v", r, err)
	}

	// A job-kind run (dual-write shadow) is hidden from user-facing run lists.
	if _, err := s.db.ExecContext(ctx, `INSERT INTO run(id,session_id,status,kind,time_created,time_updated) VALUES('job_x','ses_1','running','job',?,?)`, time.Now().UnixMilli(), time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListRuns(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, rr := range list {
		if rr.Kind == "job" {
			t.Fatalf("job-kind run leaked into ListRuns: %+v", rr)
		}
	}
	if len(list) != 1 {
		t.Fatalf("ListRuns = %d, want 1 (agent run only)", len(list))
	}
}

func TestReconcileIgnoresJobRuns(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO run(id,session_id,status,kind,time_created,time_updated) VALUES('job_x','ses_1','running','job',1,1)`); err != nil {
		t.Fatal(err)
	}
	future := time.Now().UnixMilli() + 24*3600*1000
	n, _, err := s.Reconcile(ctx, future)
	if err != nil || n != 0 {
		t.Fatalf("reconcile touched a job run: n=%d err=%v", n, err)
	}
}

func runShadow(t *testing.T, s *Store, id string) (status, kind string) {
	t.Helper()
	if err := s.db.QueryRow(`SELECT status,kind FROM run WHERE id=?`, id).Scan(&status, &kind); err != nil {
		t.Fatalf("run shadow %s: %v", id, err)
	}
	return status, kind
}

func TestJobDualWrite(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.EnqueueJob(ctx, "ses_1", "p", "plan", "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	if status, kind := runShadow(t, s, id); status != StatusPending || kind != KindJob {
		t.Fatalf("enqueue shadow = %s/%s, want pending/job", status, kind)
	}
	if _, err := s.ClaimJob(ctx); err != nil {
		t.Fatal(err)
	}
	if status, _ := runShadow(t, s, id); status != StatusRunning {
		t.Fatalf("claim shadow = %s, want running", status)
	}
	if err := s.FinishJob(ctx, id, JobDone, ""); err != nil {
		t.Fatal(err)
	}
	if status, _ := runShadow(t, s, id); status != StatusCompleted {
		t.Fatalf("finish shadow = %s, want completed", status)
	}
}

func TestFailStaleRunningJobsDualWrites(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.EnqueueJob(ctx, "ses_1", "p", "plan", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimJob(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE process_lease SET expires_at=0 WHERE run_id=?`, id); err != nil {
		t.Fatal(err)
	}
	n, err := s.FailStaleRunningJobs(ctx)
	if err != nil || n != 1 {
		t.Fatalf("FailStaleRunningJobs = %d, %v", n, err)
	}
	if status, _ := runShadow(t, s, id); status != StatusFailed {
		t.Fatalf("stale shadow = %s, want failed", status)
	}
}

func TestApplyManualMigrationsDropsJob(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.EnqueueJob(ctx, "ses_1", "p", "plan", ""); err != nil {
		t.Fatal(err)
	}
	// The queue is run-authoritative: no job table is created.
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='job'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("job table exists = %d, err = %v (want 0)", n, err)
	}
	if err := ApplyManualMigrations(ctx, s.db); err != nil {
		t.Fatal(err)
	}
	// The work item (run shadow) is intact.
	var m int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM run WHERE kind='job'`).Scan(&m); err != nil || m != 1 {
		t.Fatalf("job shadow rows = %d, err = %v", m, err)
	}
}

func TestJobToRunBackfill(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(`CREATE TABLE run (
		id TEXT PRIMARY KEY, session_id TEXT NOT NULL DEFAULT '', parent_run_id TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'agent', prompt TEXT NOT NULL DEFAULT '',
		mode TEXT NOT NULL DEFAULT '', cwd TEXT NOT NULL DEFAULT '', time_created INTEGER NOT NULL DEFAULT 0,
		time_updated INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE job (
		id TEXT PRIMARY KEY, session_id TEXT NOT NULL DEFAULT '', prompt TEXT NOT NULL DEFAULT '',
		mode TEXT NOT NULL DEFAULT '', cwd TEXT NOT NULL DEFAULT '', status TEXT NOT NULL,
		created_at INTEGER NOT NULL DEFAULT 0, finished_at INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO job(id,session_id,prompt,status,created_at) VALUES('job_1','ses','p','queued',5)`); err != nil {
		t.Fatal(err)
	}
	for _, st := range runMigrations() {
		if st.Version == 53 {
			if err := st.Run(ctx, db); err != nil {
				t.Fatal(err)
			}
		}
	}
	var status, kind, sid string
	if err := db.QueryRow(`SELECT status,kind,session_id FROM run WHERE id='job_1'`).Scan(&status, &kind, &sid); err != nil {
		t.Fatal(err)
	}
	if status != StatusPending || kind != KindJob || sid != "ses" {
		t.Fatalf("backfilled run = %s/%s/%s", status, kind, sid)
	}
}
