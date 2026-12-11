package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func isolateLogs(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit", "approvals.log")
	t.Setenv("CREATECODE_APPROVAL_LOG", path)
	return path
}

func TestLogsCmd(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	isolateLogs(t)
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := st.CreateSession(ctx, "a", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateSession(ctx, "b", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	rs, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	runID, _, err := rs.Begin(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	iid, err := rs.Intent(ctx, runID, a, "bash")
	if err != nil {
		t.Fatal(err)
	}
	if err := rs.Outcome(ctx, iid, "ok"); err != nil {
		t.Fatal(err)
	}
	if err := rs.Finish(ctx, runID, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.EnqueueJob(ctx, b, "job for b", "build", "/"); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := logsCmd([]string{"--limit", "10"}); err != nil {
			t.Fatalf("logsCmd: %v", err)
		}
	})
	for _, want := range []string{"run", "intent", "job", "bash"} {
		if !strings.Contains(out, want) {
			t.Fatalf("out=%q missing %q", out, want)
		}
	}
	out = captureStdout(t, func() {
		if err := logsCmd([]string{"--session", b, "--limit", "10"}); err != nil {
			t.Fatalf("logsCmd: %v", err)
		}
	})
	if !strings.Contains(out, "job for b") || strings.Contains(out, "bash") {
		t.Fatalf("session filter out=%q", out)
	}
	out = captureStdout(t, func() {
		if err := logsCmd([]string{"--json", "--tail", "1"}); err != nil {
			t.Fatalf("logsCmd: %v", err)
		}
	})
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 1 {
		t.Fatalf("tail=1 got %d lines: %q", len(lines), out)
	}
	var item map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &item); err != nil {
		t.Fatalf("ndjson=%q: %v", out, err)
	}
	if item["kind"] == nil || item["time"] == nil {
		t.Fatalf("ndjson entry missing fields: %+v", item)
	}
}

func TestLogsCmdEmpty(t *testing.T) {
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	isolateLogs(t)
	out := captureStdout(t, func() {
		if err := logsCmd(nil); err != nil {
			t.Fatalf("logsCmd: %v", err)
		}
	})
	if strings.TrimSpace(out) != "" {
		t.Fatalf("empty out=%q", out)
	}
	out = captureStdout(t, func() {
		if err := logsCmd([]string{"--json"}); err != nil {
			t.Fatalf("logsCmd --json: %v", err)
		}
	})
	if strings.TrimSpace(out) != "" {
		t.Fatalf("empty ndjson out=%q, want no lines", out)
	}
}

// --session must not drop that session's runs even when newer runs of other
// sessions dominate the global limit.
func TestLogsCmdSessionFilterDoesNotDrop(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	isolateLogs(t)
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	b, err := st.CreateSession(ctx, "b", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.CreateSession(ctx, "a", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	rs, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := rs.Begin(ctx, b); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if _, _, err := rs.Begin(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, _, err := rs.Begin(ctx, a); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := logsCmd([]string{"--session", b, "--limit", "1"}); err != nil {
			t.Fatalf("logsCmd: %v", err)
		}
	})
	if !strings.Contains(out, b) {
		t.Fatalf("session b run was dropped: out=%q", out)
	}
}

func TestLogsCmdErrors(t *testing.T) {
	isolateLogs(t)
	if err := logsCmd([]string{"--nope"}); err == nil {
		t.Fatal("unknown flag = nil error")
	}
	if err := logsCmd([]string{"--limit", "0"}); err == nil {
		t.Fatal("limit 0 = nil error")
	}
	if err := logsCmd([]string{"--limit", "x"}); err == nil {
		t.Fatal("limit x = nil error")
	}
	if err := logsCmd([]string{"--limit"}); err == nil {
		t.Fatal("limit missing value = nil error")
	}
	if err := logsCmd([]string{"--session"}); err == nil {
		t.Fatal("session missing value = nil error")
	}
	if err := logsCmd([]string{"--limit=abc"}); err == nil {
		t.Fatal("limit=abc = nil error")
	}
	if err := logsCmd([]string{"--tail", "0"}); err == nil {
		t.Fatal("tail 0 = nil error")
	}
	if err := logsCmd([]string{"--tail"}); err == nil {
		t.Fatal("tail missing value = nil error")
	}
	if err := logsCmd([]string{"--since", "not-a-duration"}); err == nil {
		t.Fatal("invalid since = nil error")
	}
	if err := logsCmd([]string{"--since"}); err == nil {
		t.Fatal("since missing value = nil error")
	}
}

func TestLogsCmdSinceFiltersOldEvents(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	isolateLogs(t)
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := st.CreateSession(ctx, "a", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	rs, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	oldID, _, err := rs.Begin(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if err := rs.SetRunPlan(ctx, oldID, "ancient goal", "", 0); err != nil {
		t.Fatal(err)
	}
	newID, _, err := rs.Begin(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if err := rs.SetRunPlan(ctx, newID, "recent goal", "", 0); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := st.DB().ExecContext(ctx, `UPDATE run SET time_created=? WHERE id=?`, now.Add(-2*time.Hour).UnixMilli(), oldID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE run SET time_created=? WHERE id=?`, now.Add(-10*time.Minute).UnixMilli(), newID); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := logsCmd([]string{"--json", "--since", "1h"}); err != nil {
			t.Fatalf("logsCmd: %v", err)
		}
	})
	if strings.Contains(out, "ancient goal") {
		t.Fatalf("since 1h kept an old run: %q", out)
	}
	if !strings.Contains(out, "recent goal") {
		t.Fatalf("since 1h dropped the recent run: %q", out)
	}
	out = captureStdout(t, func() {
		if err := logsCmd([]string{"--json", "--since", "1h", "--tail", "1"}); err != nil {
			t.Fatalf("logsCmd: %v", err)
		}
	})
	if got := len(strings.Split(strings.TrimSpace(out), "\n")); got != 1 {
		t.Fatalf("tail=1 produced %d lines: %q", got, out)
	}
}

func TestLogsCmdMasksSecretsAndIncludesAudit(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	auditPath := isolateLogs(t)
	const dummy = "plain-dummy-secret-value"
	t.Setenv("DUMMY_API_KEY", dummy)
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := st.CreateSession(ctx, "a", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	rs, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rs.EnqueueJob(ctx, a, "use key "+dummy, "build", "/"); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if err := os.MkdirAll(filepath.Dir(auditPath), 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"time":"` + time.Now().UTC().Format(time.RFC3339Nano) + `","mode":"bypass","tool":"bash","decision":"allow","reason":"key=` + dummy + `"}`
	if err := os.WriteFile(auditPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func() {
		if err := logsCmd([]string{"--json"}); err != nil {
			t.Fatalf("logsCmd: %v", err)
		}
	})
	if strings.Contains(out, dummy) {
		t.Fatalf("logs leaked a secret value: %q", out)
	}
	if !strings.Contains(out, `"kind":"audit"`) {
		t.Fatalf("audit event missing: %q", out)
	}
	if !strings.Contains(out, "****") {
		t.Fatalf("masked audit reason missing mask marker: %q", out)
	}
}

func TestFollowLogsStopsOnContextCancel(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	isolateLogs(t)
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	a, err := st.CreateSession(ctx, "a", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	rs, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := rs.Begin(ctx, a); err != nil {
		t.Fatal(err)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	var buf bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- followLogs(runCtx, rs, logOptions{Tail: 10, JSON: true}, &buf) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("followLogs: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("followLogs did not stop after context cancellation")
	}
	if !strings.Contains(buf.String(), `"kind":"run"`) {
		t.Fatalf("follow initial output = %q", buf.String())
	}
}
