package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
