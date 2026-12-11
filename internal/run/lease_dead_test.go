package run

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestHelperProcessQueueCrash(t *testing.T) {
	if os.Getenv("CREATECODE_QUEUE_CRASH_HELPER") != "1" {
		return
	}
	db, err := sql.Open("sqlite", os.Getenv("CREATECODE_QUEUE_CRASH_DB"))
	if err != nil {
		os.Exit(2)
	}
	ledger, err := New(db)
	if err != nil {
		os.Exit(3)
	}
	jobID := os.Getenv("CREATECODE_QUEUE_CRASH_JOB")
	job, err := ledger.ClaimJobByID(context.Background(), jobID)
	if err != nil || job == nil {
		os.Exit(4)
	}
	childID, childLease, err := ledger.BeginChild(context.Background(), job.SessionID, job.ID)
	if err != nil {
		os.Exit(5)
	}
	if _, err := ledger.IntentOwned(context.Background(), childID, childLease, job.SessionID, "write"); err != nil {
		os.Exit(6)
	}
	if err := os.WriteFile(os.Getenv("CREATECODE_QUEUE_CRASH_MARKER"), []byte(childID), 0o644); err != nil {
		os.Exit(7)
	}
	select {}
}

func stopQueueCrashHelper(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := cmd.Process.Kill(); err == nil {
		return nil
	} else if runtime.GOOS == "windows" {
		fallback := exec.Command("taskkill.exe", "/PID", fmt.Sprint(cmd.Process.Pid), "/T", "/F")
		return fallback.Run()
	} else {
		return err
	}
}

func TestQueueChildProcessStopClassifiesBothRecords(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "queue-crash.db")
	marker := filepath.Join(dir, "queue-crash.marker")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := New(db)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	jobID, err := ledger.EnqueueJob(context.Background(), "ses_queue_crash", "do it", "build", dir)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcessQueueCrash$")
	cmd.Env = append(os.Environ(),
		"CREATECODE_QUEUE_CRASH_HELPER=1",
		"CREATECODE_QUEUE_CRASH_DB="+dbPath,
		"CREATECODE_QUEUE_CRASH_JOB="+jobID,
		"CREATECODE_QUEUE_CRASH_MARKER="+marker,
	)
	if err := cmd.Start(); err != nil {
		db.Close()
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = stopQueueCrashHelper(cmd)
			_ = cmd.Wait()
			db.Close()
			t.Fatal("queue helper did not reach the child intent boundary")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := stopQueueCrashHelper(cmd); err != nil {
		db.Close()
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recovered, err := New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	result, err := recovered.PrepareRecovery(context.Background(), time.Now().UnixMilli()+31*60*1000)
	if err != nil || result.Runs != 1 || result.Intents != 1 || result.Jobs != 1 {
		t.Fatalf("recovery = %+v err=%v", result, err)
	}
	if len(result.Unknown) != 1 || result.Unknown[0].RunID == jobID || len(result.Unknown[0].Tools) != 1 || result.Unknown[0].Tools[0] != "write" {
		t.Fatalf("unknown = %+v", result.Unknown)
	}
	child, err := recovered.GetRun(context.Background(), result.Unknown[0].RunID)
	if err != nil || child.ParentRunID != jobID || child.Status != StatusInterrupted {
		t.Fatalf("child = %+v err=%v", child, err)
	}
	jobs, err := recovered.ListJobs(context.Background(), JobFailed)
	if err != nil || len(jobs) != 1 || jobs[0].ID != jobID {
		t.Fatalf("failed jobs = %+v err=%v", jobs, err)
	}
}

func TestExpireDeadLeasesReleasesCrashedJobs(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()

	runID, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	jobID, err := s.EnqueueJob(ctx, "ses_1", "do it", "build", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimJob(ctx); err != nil {
		t.Fatal(err)
	}

	// Use the current test executable instead of a platform shell so the lease
	// liveness test behaves the same on Windows and Unix CI runners.
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcessQueueCrash$")
	cmd.Env = append(os.Environ(), "CREATECODE_QUEUE_CRASH_HELPER=0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE process_lease SET pid=? WHERE run_id=?`, cmd.Process.Pid, jobID); err != nil {
		t.Fatal(err)
	}

	n, err := s.ExpireDeadLeases(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expired = %d, want 1", n)
	}
	var live int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM process_lease WHERE host=? AND run_id=? AND expires_at >= ?`,
		host, runID, now).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 1 {
		t.Fatalf("own lease was expired (live=%d)", live)
	}

	failed, err := s.FailStaleRunningJobs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if failed != 1 {
		t.Fatalf("failed jobs = %d, want 1", failed)
	}
	jobs, err := s.ListJobs(ctx, JobFailed)
	if err != nil || len(jobs) != 1 || jobs[0].ID != jobID {
		t.Fatalf("failed jobs = %+v, err = %v", jobs, err)
	}
}

func TestPidAliveSelf(t *testing.T) {
	if !pidAlive(os.Getpid()) {
		t.Fatal("own pid reported dead")
	}
	if pidAlive(0) {
		t.Fatal("pid 0 reported alive")
	}
}
