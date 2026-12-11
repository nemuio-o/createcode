package bgjob

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess is not a real test: the manager starts the test binary
// itself with BGJOB_HELPER set to get a portable long/short-lived command.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("BGJOB_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "print":
		fmt.Fprintln(os.Stdout, "hello-out")
		fmt.Fprintln(os.Stderr, "hello-err")
		os.Exit(0)
	case "fail":
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(3)
	case "sleep":
		time.Sleep(2 * time.Minute)
		os.Exit(0)
	}
	os.Exit(2)
}

func helperOpts(t *testing.T, mode string, timeout time.Duration) StartOptions {
	t.Helper()
	return StartOptions{
		Command: os.Args[0],
		Args:    []string{"-test.run=TestHelperProcess", "--"},
		Dir:     t.TempDir(),
		Env:     append(os.Environ(), "BGJOB_HELPER="+mode),
		Timeout: timeout,
	}
}

func waitForStatus(t *testing.T, m *Manager, id string, want Status) *Job {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var last *Job
	for time.Now().Before(deadline) {
		job, err := m.Get(id)
		if err != nil {
			t.Fatalf("Get(%q): %v", id, err)
		}
		last = job
		if job.Status == want {
			return job
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %s stayed %s, want %s", id, last.Status, want)
	return nil
}

func stopCleanup(t *testing.T, m *Manager, id string) {
	t.Helper()
	t.Cleanup(func() { _, _ = m.Stop(id) })
}

func TestStartRecordsExitAndLogs(t *testing.T) {
	m := NewWithLimit(t.TempDir(), 4)
	job, err := m.Start(helperOpts(t, "print", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if job.Status != StatusRunning {
		t.Fatalf("start status = %s", job.Status)
	}
	if job.PID <= 0 {
		t.Fatalf("pid = %d", job.PID)
	}
	done := waitForStatus(t, m, job.ID, StatusExited)
	if done.ExitCode == nil || *done.ExitCode != 0 {
		t.Fatalf("exit_code = %v", done.ExitCode)
	}
	if done.ElapsedSec < 0 {
		t.Fatalf("elapsed = %v", done.ElapsedSec)
	}
	logs, err := m.Logs(job.ID, 10)
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	if !strings.Contains(strings.Join(logs.Stdout, "\n"), "hello-out") {
		t.Fatalf("stdout = %v", logs.Stdout)
	}
	if !strings.Contains(strings.Join(logs.Stderr, "\n"), "hello-err") {
		t.Fatalf("stderr = %v", logs.Stderr)
	}
}

func TestStartRecordsFailure(t *testing.T) {
	m := NewWithLimit(t.TempDir(), 4)
	job, err := m.Start(helperOpts(t, "fail", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	done := waitForStatus(t, m, job.ID, StatusFailed)
	if done.ExitCode == nil || *done.ExitCode != 3 {
		t.Fatalf("exit_code = %v", done.ExitCode)
	}
}

func TestStopKillsProcessTree(t *testing.T) {
	m := NewWithLimit(t.TempDir(), 4)
	job, err := m.Start(helperOpts(t, "sleep", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	stopCleanup(t, m, job.ID)
	stopped, err := m.Stop(job.ID)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if stopped.Status != StatusKilled {
		t.Fatalf("status = %s", stopped.Status)
	}
	if stopped.ExitCode != nil {
		t.Fatalf("exit_code = %v, want nil", *stopped.ExitCode)
	}
	deadline := time.Now().Add(5 * time.Second)
	for pidAlive(job.PID) {
		if time.Now().After(deadline) {
			t.Fatalf("pid %d still alive after stop", job.PID)
		}
		time.Sleep(20 * time.Millisecond)
	}
	again, err := m.Stop(job.ID)
	if err != nil {
		t.Fatalf("second Stop: %v", err)
	}
	if again.Status != StatusKilled {
		t.Fatalf("second stop status = %s", again.Status)
	}
}

func TestConcurrentLimit(t *testing.T) {
	m := NewWithLimit(t.TempDir(), 1)
	job, err := m.Start(helperOpts(t, "sleep", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	stopCleanup(t, m, job.ID)
	_, err = m.Start(helperOpts(t, "sleep", 0))
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("second start error = %v, want ErrLimit", err)
	}
	if _, err := m.Stop(job.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	next, err := m.Start(helperOpts(t, "sleep", 0))
	if err != nil {
		t.Fatalf("start after stop: %v", err)
	}
	stopCleanup(t, m, next.ID)
}

func TestTimeout(t *testing.T) {
	m := NewWithLimit(t.TempDir(), 4)
	job, err := m.Start(helperOpts(t, "sleep", 300*time.Millisecond))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	done := waitForStatus(t, m, job.ID, StatusTimeout)
	if done.ExitCode != nil {
		t.Fatalf("exit_code = %v, want nil", *done.ExitCode)
	}
	if done.ElapsedSec < 0.3 {
		t.Fatalf("elapsed = %v", done.ElapsedSec)
	}
	if pidAlive(job.PID) {
		_ = killTree(job.PID)
		t.Fatalf("pid %d still alive after timeout", job.PID)
	}
}

func TestUnknownAndInvalidID(t *testing.T) {
	m := NewWithLimit(t.TempDir(), 4)
	if _, err := m.Get("deadbeefdeadbeef"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get error = %v", err)
	}
	if _, err := m.Logs("deadbeefdeadbeef", 5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Logs error = %v", err)
	}
	if _, err := m.Stop("deadbeefdeadbeef"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stop error = %v", err)
	}
	for _, id := range []string{"../escape", "UPPER", "has space"} {
		if _, err := m.Get(id); err == nil {
			t.Fatalf("Get(%q) accepted an invalid id", id)
		}
		if _, err := m.Logs(id, 5); err == nil {
			t.Fatalf("Logs(%q) accepted an invalid id", id)
		}
		if _, err := m.Stop(id); err == nil {
			t.Fatalf("Stop(%q) accepted an invalid id", id)
		}
	}
}

func TestEmptyLogsAreArrays(t *testing.T) {
	m := NewWithLimit(t.TempDir(), 4)
	job, err := m.Start(helperOpts(t, "sleep", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	stopCleanup(t, m, job.ID)
	logs, err := m.Logs(job.ID, 5)
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	if logs.Stdout == nil || logs.Stderr == nil {
		t.Fatalf("logs = %+v, want empty arrays", logs)
	}
}

func TestLimitFromEnv(t *testing.T) {
	t.Setenv("CREATECODE_BGJOBS_MAX", "7")
	if m := New(t.TempDir()); m.max != 7 {
		t.Fatalf("max = %d, want 7", m.max)
	}
	t.Setenv("CREATECODE_BGJOBS_MAX", "0")
	if got := limitFromEnv(); got != defaultMax {
		t.Fatalf("limitFromEnv = %d, want %d", got, defaultMax)
	}
	t.Setenv("CREATECODE_BGJOBS_MAX", "junk")
	if got := limitFromEnv(); got != defaultMax {
		t.Fatalf("limitFromEnv = %d, want %d", got, defaultMax)
	}
}

func TestLimitCountsJobsFromAnotherManager(t *testing.T) {
	root := t.TempDir()
	first := NewWithLimit(root, 4)
	job, err := first.Start(helperOpts(t, "sleep", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	stopCleanup(t, first, job.ID)

	second := NewWithLimit(root, 1)
	if _, err := second.Start(helperOpts(t, "sleep", 0)); !errors.Is(err, ErrLimit) {
		t.Fatalf("second manager start error = %v, want ErrLimit", err)
	}
}

func TestStaleJobDoesNotReportOrCountRunning(t *testing.T) {
	if !startTokenSupported {
		t.Skip("process start-time tokens are unavailable on this platform")
	}
	root := t.TempDir()
	m := NewWithLimit(root, 4)
	job, err := m.Start(helperOpts(t, "sleep", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := m.Stop(job.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	metaPath := filepath.Join(root, job.ID, "meta.json")
	var meta metaFile
	if err := readJSON(metaPath, &meta); err != nil {
		t.Fatal(err)
	}
	meta.PID = os.Getpid()
	meta.ProcStart = "stale-token"
	if err := writeJSON(metaPath, meta); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, job.ID, "exit.json")); err != nil {
		t.Fatal(err)
	}
	stale, err := m.Get(job.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if stale.Status == StatusRunning {
		t.Fatalf("stale job status = %s, want not running", stale.Status)
	}
	limited := NewWithLimit(root, 1)
	next, err := limited.Start(helperOpts(t, "sleep", 0))
	if err != nil {
		t.Fatalf("start with a stale directory: %v", err)
	}
	stopCleanup(t, limited, next.ID)
}

func TestStopRefusesReusedPID(t *testing.T) {
	if !startTokenSupported {
		t.Skip("process start-time tokens are unavailable on this platform")
	}
	root := t.TempDir()
	owner := NewWithLimit(root, 4)
	job, err := owner.Start(helperOpts(t, "sleep", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	stopCleanup(t, owner, job.ID)

	metaPath := filepath.Join(root, job.ID, "meta.json")
	var meta metaFile
	if err := readJSON(metaPath, &meta); err != nil {
		t.Fatal(err)
	}
	meta.ProcStart = "stale-token"
	if err := writeJSON(metaPath, meta); err != nil {
		t.Fatal(err)
	}

	other := NewWithLimit(root, 4)
	foreign, err := other.Stop(job.ID)
	if err != nil {
		t.Fatalf("foreign Stop: %v", err)
	}
	if foreign.Status == StatusRunning {
		t.Fatalf("foreign stop left status %s", foreign.Status)
	}
	if !pidAlive(job.PID) {
		t.Fatalf("foreign stop killed pid %d despite the ownership mismatch", job.PID)
	}
	stopped, err := owner.Stop(job.ID)
	if err != nil {
		t.Fatalf("owner Stop: %v", err)
	}
	if stopped.Status != StatusKilled {
		t.Fatalf("owner stop status = %s", stopped.Status)
	}
}

func TestStartValidation(t *testing.T) {
	dir := t.TempDir()
	m := NewWithLimit(t.TempDir(), 4)
	if _, err := m.Start(StartOptions{Command: "", Dir: dir}); err == nil {
		t.Fatal("empty command was accepted")
	}
	if _, err := m.Start(StartOptions{Command: os.Args[0], Dir: filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("missing cwd was accepted")
	}
	if _, err := m.Start(StartOptions{Command: os.Args[0], Dir: dir, Timeout: 25 * time.Hour}); err == nil {
		t.Fatal("oversized timeout was accepted")
	}
	if _, err := m.Start(StartOptions{Command: "createcode-no-such-command-xyz", Dir: dir}); err == nil {
		t.Fatal("missing executable was accepted")
	}
}

func TestListNewestFirst(t *testing.T) {
	m := NewWithLimit(t.TempDir(), 4)
	first, err := m.Start(helperOpts(t, "print", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	second, err := m.Start(helperOpts(t, "print", 0))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForStatus(t, m, first.ID, StatusExited)
	waitForStatus(t, m, second.ID, StatusExited)
	jobs, err := m.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d", len(jobs))
	}
	if jobs[0].ID != second.ID || jobs[1].ID != first.ID {
		t.Fatalf("order = %s, %s", jobs[0].ID, jobs[1].ID)
	}
}
