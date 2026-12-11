package retention

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeTestJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, data)
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("%s should exist: %v", path, err)
	}
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("%s should be removed, stat err = %v", path, err)
	}
}

func newTestSweeper(t *testing.T) (*Sweeper, string) {
	t.Helper()
	base := filepath.Join(t.TempDir(), ".createcode")
	s := NewAt(base)
	s.Now = func() time.Time { return testNow }
	return s, base
}

func TestSweepBgJobsProtectsRunningAndUnknown(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "bgjobs")
	writeTestJSON(t, filepath.Join(root, "running", "meta.json"), map[string]any{
		"status":     "running",
		"started_at": testNow.Add(-30 * 24 * time.Hour),
	})
	writeTestJSON(t, filepath.Join(root, "unknown", "meta.json"), map[string]any{
		"status":     "mystery",
		"started_at": testNow.Add(-30 * 24 * time.Hour),
	})
	writeTestFile(t, filepath.Join(root, "broken", "meta.json"), []byte("{"))
	writeTestJSON(t, filepath.Join(root, "old", "meta.json"), map[string]any{
		"status":     "exited",
		"started_at": testNow.Add(-10 * 24 * time.Hour),
	})
	writeTestJSON(t, filepath.Join(root, "old", "exit.json"), map[string]any{
		"status":      "exited",
		"finished_at": testNow.Add(-9 * 24 * time.Hour),
	})
	writeTestJSON(t, filepath.Join(root, "fresh", "meta.json"), map[string]any{
		"status":     "failed",
		"started_at": testNow.Add(-24 * time.Hour),
	})
	writeTestFile(t, filepath.Join(root, "old", "stdout.log"), []byte("old output"))
	writeTestFile(t, filepath.Join(root, "fresh", "stdout.log"), []byte("fresh output"))

	report, err := s.SweepBgJobs(context.Background(), Policy{MaxAgeDays: 7, MaxItems: 200}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 1 || report.Entries[0].Reason != "age" {
		t.Fatalf("entries = %+v", report.Entries)
	}
	mustNotExist(t, filepath.Join(root, "old"))
	mustExist(t, filepath.Join(root, "fresh"))
	mustExist(t, filepath.Join(root, "running"))
	mustExist(t, filepath.Join(root, "unknown"))
	mustExist(t, filepath.Join(root, "broken"))
	if report.Bytes == 0 {
		t.Fatal("report bytes should include the removed job directory")
	}
}

func TestSweepBgJobsUsesStatusFromExitFile(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "bgjobs")
	writeTestJSON(t, filepath.Join(root, "done", "meta.json"), map[string]any{
		"started_at": testNow.Add(-10 * 24 * time.Hour),
	})
	writeTestJSON(t, filepath.Join(root, "done", "exit.json"), map[string]any{
		"status":      "exited",
		"finished_at": testNow.Add(-9 * 24 * time.Hour),
	})
	writeTestJSON(t, filepath.Join(root, "live", "meta.json"), map[string]any{
		"started_at": testNow.Add(-10 * 24 * time.Hour),
	})
	writeTestJSON(t, filepath.Join(root, "live", "exit.json"), map[string]any{
		"status":      "running",
		"finished_at": testNow.Add(-9 * 24 * time.Hour),
	})

	report, err := s.SweepBgJobs(context.Background(), Policy{MaxAgeDays: 7}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 1 {
		t.Fatalf("entries = %+v", report.Entries)
	}
	mustNotExist(t, filepath.Join(root, "done"))
	mustExist(t, filepath.Join(root, "live"))
}

func TestSweepBgJobsMaxItems(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "bgjobs")
	for i, id := range []string{"a", "b", "c"} {
		writeTestJSON(t, filepath.Join(root, id, "meta.json"), map[string]any{
			"status":     "exited",
			"started_at": testNow.Add(-time.Duration(i+1) * time.Hour),
		})
	}
	report, err := s.SweepBgJobs(context.Background(), Policy{MaxItems: 2}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 1 || report.Entries[0].Reason != "count" {
		t.Fatalf("entries = %+v", report.Entries)
	}
	mustNotExist(t, filepath.Join(root, "c"))
	mustExist(t, filepath.Join(root, "a"))
	mustExist(t, filepath.Join(root, "b"))
}

func TestSweepSharesExpiredOnly(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "shares")
	writeTestJSON(t, filepath.Join(root, "expired.json"), map[string]any{
		"token":      "expired",
		"expires_at": testNow.Add(-time.Minute).UnixMilli(),
	})
	writeTestJSON(t, filepath.Join(root, "live.json"), map[string]any{
		"token":      "live",
		"expires_at": testNow.Add(time.Hour).UnixMilli(),
	})
	writeTestJSON(t, filepath.Join(root, "unknown.json"), map[string]any{"token": "unknown"})
	writeTestFile(t, filepath.Join(root, "readme.txt"), []byte("not a share"))

	report, err := s.SweepShares(context.Background(), Policy{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 1 || report.Entries[0].Path != filepath.Join(root, "expired.json") {
		t.Fatalf("entries = %+v", report.Entries)
	}
	mustNotExist(t, filepath.Join(root, "expired.json"))
	mustExist(t, filepath.Join(root, "live.json"))
	mustExist(t, filepath.Join(root, "unknown.json"))
	mustExist(t, filepath.Join(root, "readme.txt"))
}

func TestSweepKnowledgeOldIndexes(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "knowledge")
	writeTestJSON(t, filepath.Join(root, "old", "index.json"), map[string]any{
		"version":    1,
		"updated_at": testNow.Add(-31 * 24 * time.Hour).Unix(),
	})
	writeTestJSON(t, filepath.Join(root, "fresh", "index.json"), map[string]any{
		"version":    1,
		"updated_at": testNow.Add(-2 * 24 * time.Hour).Unix(),
	})
	writeTestJSON(t, filepath.Join(root, "unknown", "index.json"), map[string]any{"version": 1})
	writeTestFile(t, filepath.Join(root, "broken", "index.json"), []byte("nope"))

	report, err := s.SweepKnowledge(context.Background(), Policy{MaxAgeDays: 30}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 1 || report.Entries[0].Reason != "age" {
		t.Fatalf("entries = %+v", report.Entries)
	}
	mustNotExist(t, filepath.Join(root, "old"))
	mustExist(t, filepath.Join(root, "fresh"))
	mustExist(t, filepath.Join(root, "unknown"))
	mustExist(t, filepath.Join(root, "broken"))
}

func TestSweepAuditRotatesAndDeletesOldLogs(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "audit")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(root, "approvals.log")
	oldRotated := filepath.Join(root, "approvals.log.1")
	unrelated := filepath.Join(root, "other.log")
	writeTestFile(t, current, []byte("01234567890123456789"))
	writeTestFile(t, oldRotated, []byte("stale"))
	writeTestFile(t, unrelated, []byte("other tool"))
	oldTime := testNow.Add(-40 * 24 * time.Hour)
	if err := os.Chtimes(oldRotated, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(unrelated, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	report, err := s.SweepAudit(context.Background(), Policy{MaxAgeDays: 30, MaxBytes: 10}, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Rotated != 1 || report.Deleted != 1 {
		t.Fatalf("deleted=%d rotated=%d entries=%+v", report.Deleted, report.Rotated, report.Entries)
	}
	mustNotExist(t, current)
	mustExist(t, current+".1")
	if data, err := os.ReadFile(current + ".1"); err != nil || string(data) != "01234567890123456789" {
		t.Fatalf("rotated log = %q, err = %v", data, err)
	}
	mustExist(t, unrelated)
}

func TestSweepAuditReplacesExistingRotation(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "audit")
	writeTestFile(t, filepath.Join(root, "approvals.log"), []byte("new data over limit"))
	writeTestFile(t, filepath.Join(root, "approvals.log.1"), []byte("previous"))
	report, err := s.SweepAudit(context.Background(), Policy{MaxBytes: 4}, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Rotated != 1 || report.Deleted != 1 {
		t.Fatalf("deleted=%d rotated=%d entries=%+v", report.Deleted, report.Rotated, report.Entries)
	}
	if data, err := os.ReadFile(filepath.Join(root, "approvals.log.1")); err != nil || !strings.Contains(string(data), "new data") {
		t.Fatalf("rotation = %q, err = %v", data, err)
	}
}

func TestSweepUpdateCacheTTL(t *testing.T) {
	s, base := newTestSweeper(t)
	path := filepath.Join(base, "update-cache.json")
	writeTestJSON(t, path, map[string]any{
		"url":       "https://example.invalid/manifest.json",
		"fetchedAt": testNow.Add(-48 * time.Hour).Format(time.RFC3339Nano),
		"manifest":  map[string]any{"version": "1.2.3"},
	})
	report, err := s.SweepUpdateCache(context.Background(), Policy{MaxAgeDays: 1}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 1 || report.Entries[0].Reason != "ttl" {
		t.Fatalf("entries = %+v", report.Entries)
	}
	mustNotExist(t, path)

	writeTestJSON(t, path, map[string]any{
		"fetchedAt": testNow.Add(-2 * time.Hour).Format(time.RFC3339Nano),
		"manifest":  map[string]any{"version": "1.2.3"},
	})
	report, err = s.SweepUpdateCache(context.Background(), Policy{MaxAgeDays: 1}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Entries) != 0 {
		t.Fatalf("fresh cache entries = %+v", report.Entries)
	}
	mustExist(t, path)
}

func TestDryRunSelectsButDoesNotDelete(t *testing.T) {
	s, base := newTestSweeper(t)
	share := filepath.Join(base, "shares", "expired.json")
	job := filepath.Join(base, "bgjobs", "old")
	knowledge := filepath.Join(base, "knowledge", "old")
	audit := filepath.Join(base, "audit", "approvals.log.2")
	cache := filepath.Join(base, "update-cache.json")
	writeTestJSON(t, share, map[string]any{"expires_at": testNow.Add(-time.Hour).UnixMilli()})
	writeTestJSON(t, filepath.Join(job, "meta.json"), map[string]any{
		"status":     "exited",
		"started_at": testNow.Add(-10 * 24 * time.Hour),
	})
	writeTestJSON(t, filepath.Join(knowledge, "index.json"), map[string]any{
		"updated_at": testNow.Add(-40 * 24 * time.Hour).Unix(),
	})
	writeTestFile(t, audit, []byte("old log"))
	oldTime := testNow.Add(-40 * 24 * time.Hour)
	if err := os.Chtimes(audit, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	writeTestJSON(t, cache, map[string]any{"fetchedAt": testNow.Add(-48 * time.Hour).Format(time.RFC3339)})

	reports, err := s.SweepAll(context.Background(), DefaultPolicies(), true)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, report := range reports {
		total += len(report.Entries)
		if report.Deleted != 0 || report.Rotated != 0 {
			t.Fatalf("dry-run report = %+v", report)
		}
	}
	if total != 5 {
		t.Fatalf("dry-run selected %d entries, want 5: %+v", total, reports)
	}
	mustExist(t, share)
	mustExist(t, job)
	mustExist(t, knowledge)
	mustExist(t, audit)
	mustExist(t, cache)
}

func TestPartialFailureReport(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "shares")
	good := filepath.Join(root, "good.json")
	bad := filepath.Join(root, "bad.json")
	for _, path := range []string{good, bad} {
		writeTestJSON(t, path, map[string]any{"expires_at": testNow.Add(-time.Hour).UnixMilli()})
	}
	s.remove = func(path string) error {
		if strings.Contains(path, "bad") {
			return errors.New("access denied")
		}
		return os.Remove(path)
	}
	report, err := s.SweepShares(context.Background(), Policy{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Deleted != 1 || report.Failed != 1 {
		t.Fatalf("deleted=%d failed=%d entries=%+v", report.Deleted, report.Failed, report.Entries)
	}
	mustNotExist(t, good)
	mustExist(t, bad)
}

func TestUnknownTarget(t *testing.T) {
	s, _ := newTestSweeper(t)
	if _, err := s.Sweep(context.Background(), Target("nope"), Policy{}, true); err == nil {
		t.Fatal("unknown target should fail")
	}
}

func TestSweepAuditLeavesUnrelatedLogsAlone(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "audit")
	old := testNow.Add(-90 * 24 * time.Hour)
	writeOldTestFile(t, filepath.Join(root, "unrelated.log"), []byte("other tool"), old)
	writeOldTestFile(t, filepath.Join(root, "service.log.3"), []byte("other tool"), old)
	writeOldTestFile(t, filepath.Join(root, "approvals.log.2"), []byte("audit"), old)
	report, err := s.SweepAudit(context.Background(), Policy{MaxAgeDays: 30}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "unrelated.log")); err != nil {
		t.Fatalf("unrelated.log was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "service.log.3")); err != nil {
		t.Fatalf("service.log.3 was removed: %v", err)
	}
	if report.Deleted != 1 {
		t.Fatalf("deleted=%d, want only the audit rotation", report.Deleted)
	}
}

func TestSweepAuditNeverDeletesCurrentLog(t *testing.T) {
	s, base := newTestSweeper(t)
	root := filepath.Join(base, "audit")
	old := testNow.Add(-90 * 24 * time.Hour)
	writeOldTestFile(t, filepath.Join(root, "approvals.log"), []byte("active audit log"), old)
	report, err := s.SweepAudit(context.Background(), Policy{MaxAgeDays: 30}, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Deleted != 0 {
		t.Fatalf("deleted=%d, current audit log must never be deleted", report.Deleted)
	}
	if _, err := os.Stat(filepath.Join(root, "approvals.log")); err != nil {
		t.Fatalf("approvals.log missing: %v", err)
	}
}

func TestDefaultRootsUsesApprovalLogBase(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "custom-audit.log")
	t.Setenv("CREATECODE_APPROVAL_LOG", logPath)
	t.Setenv("CREATECODE_SHARES_DIR", "")
	roots, err := DefaultRoots()
	if err != nil {
		t.Fatal(err)
	}
	if roots.AuditBase != "custom-audit.log" {
		t.Fatalf("AuditBase = %q", roots.AuditBase)
	}
	if roots.Audit != filepath.Dir(logPath) {
		t.Fatalf("Audit = %q, want %q", roots.Audit, filepath.Dir(logPath))
	}
}

func writeOldTestFile(t *testing.T, path string, data []byte, mod time.Time) {
	t.Helper()
	writeTestFile(t, path, data)
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}
