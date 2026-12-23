package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/testenv"
)

func writeHousekeepJSON(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHousekeepCmdRequiresYes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	testenv.DisableGoTelemetry(t)
	t.Setenv("CREATECODE_SHARES_DIR", "")
	t.Setenv("CREATECODE_APPROVAL_LOG", "")
	share := filepath.Join(home, ".createcode", "shares", "expired.json")
	writeHousekeepJSON(t, share, map[string]any{
		"expires_at": time.Now().Add(-time.Hour).UnixMilli(),
	})

	out := captureStdout(t, func() {
		if err := housekeepCmd(nil); err == nil || !strings.Contains(err.Error(), "--yes") {
			t.Fatalf("housekeep without --yes err = %v", err)
		}
	})
	if !strings.Contains(out, "would delete") {
		t.Fatalf("listing out = %q", out)
	}
	if _, err := os.Stat(share); err != nil {
		t.Fatalf("share must not be deleted without --yes: %v", err)
	}

	out = captureStdout(t, func() {
		if err := housekeepCmd([]string{"--dry-run"}); err != nil {
			t.Fatalf("housekeep --dry-run: %v", err)
		}
	})
	if !strings.Contains(out, "dry-run") {
		t.Fatalf("dry-run out = %q", out)
	}
	if _, err := os.Stat(share); err != nil {
		t.Fatalf("share must not be deleted by dry-run: %v", err)
	}

	out = captureStdout(t, func() {
		if err := housekeepCmd([]string{"--yes"}); err != nil {
			t.Fatalf("housekeep --yes: %v", err)
		}
	})
	if !strings.Contains(out, "deleted=1") {
		t.Fatalf("housekeep out = %q", out)
	}
	if _, err := os.Stat(share); !os.IsNotExist(err) {
		t.Fatalf("share should be deleted, stat err = %v", err)
	}
}

func TestHousekeepCmdRejectsUnknownFlag(t *testing.T) {
	if err := housekeepCmd([]string{"--bogus"}); err == nil {
		t.Fatal("unknown flag should fail")
	}
}

func TestHousekeepCmdSweepsOrphanedSessionData(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	testenv.DisableGoTelemetry(t)
	t.Setenv("CREATECODE_SHARES_DIR", "")
	t.Setenv("CREATECODE_APPROVAL_LOG", "")
	db := filepath.Join(home, ".createcode", "createcode.db")
	t.Setenv("CREATECODE_DB", db)

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "live", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO approvals(id,run_id,session,tool,args,status,requested_at,expires_at) VALUES(?,?,?,?,?,?,?,?)`,
		"apr_orphan", "", "ses_0000000000000000", "bash", "{}", "pending", 1, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO events(session,type,payload,ts) VALUES(?,'log',?,?)`,
		"ses_0000000000000000", `{"output":"orphan"}`, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown) VALUES(?,?,?,?,?,?)`,
		"2026-12-01", "ses_0000000000000000", "m", 5, 2, 0); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := housekeepCmd([]string{"--dry-run"}); err != nil {
			t.Fatalf("housekeep --dry-run: %v", err)
		}
	})
	if !strings.Contains(out, "orphan data") || !strings.Contains(out, "would delete") {
		t.Fatalf("dry-run out = %q", out)
	}

	check, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if n := countQueryForTest(t, check, `SELECT COUNT(*) FROM approvals WHERE session=?`, "ses_0000000000000000"); n != 1 {
		t.Fatalf("dry-run deleted orphan approvals: %d", n)
	}
	check.Close()

	out = captureStdout(t, func() {
		if err := housekeepCmd([]string{"--yes"}); err != nil {
			t.Fatalf("housekeep --yes: %v", err)
		}
	})
	if !strings.Contains(out, "deleted=") {
		t.Fatalf("housekeep out = %q", out)
	}

	after, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	if n := countQueryForTest(t, after, `SELECT COUNT(*) FROM approvals WHERE session=?`, "ses_0000000000000000"); n != 0 {
		t.Fatalf("orphan approvals remain: %d", n)
	}
	if n := countQueryForTest(t, after, `SELECT COUNT(*) FROM events WHERE session=?`, "ses_0000000000000000"); n != 0 {
		t.Fatalf("orphan events remain: %d", n)
	}
	if n := countQueryForTest(t, after, `SELECT COUNT(*) FROM sessions WHERE id=?`, id); n != 1 {
		t.Fatalf("live session removed: %d", n)
	}
	if n := countQueryForTest(t, after, `SELECT COUNT(*) FROM usage_daily WHERE day='2026-12-01' AND session_id='' AND input_tokens=5`); n != 1 {
		t.Fatalf("orphan usage aggregate = %d, want 1", n)
	}
}

func countQueryForTest(t *testing.T, st *session.Store, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count query %q: %v", query, err)
	}
	return n
}
