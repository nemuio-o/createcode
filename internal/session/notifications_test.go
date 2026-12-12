package session

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/migrate"
)

func TestNotificationClassificationAndIncidentResolution(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "notifications.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	firstID, err := st.AddNotificationRecord(ctx, Notification{
		Session: "session-1", Type: "error", Payload: "first failure",
		CreatedAt: 100, Category: NotificationCategoryRunFailure,
		Severity: NotificationSeverityError, IncidentID: "run:r1", OpenedAt: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := st.AddNotificationRecord(ctx, Notification{
		Session: "session-1", Type: "error", Payload: "repeated failure",
		CreatedAt: 200, Category: NotificationCategoryRunFailure,
		Severity: NotificationSeverityError, IncidentID: "run:r1", OpenedAt: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	plainID, err := st.AddNotification(ctx, "session-1", "completed", "legacy producer")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.MarkNotificationRead(ctx, firstID); err != nil || !ok {
		t.Fatalf("mark read = %v, %v", ok, err)
	}

	found, resolvable, err := st.ResolveNotificationIncident(ctx, firstID, 300)
	if err != nil || !found || !resolvable {
		t.Fatalf("resolve incident = found:%v resolvable:%v err:%v", found, resolvable, err)
	}
	for _, id := range []int64{firstID, secondID} {
		notice, err := st.GetNotification(ctx, id)
		if err != nil || notice == nil {
			t.Fatalf("get resolved notification %d = %+v, %v", id, notice, err)
		}
		if notice.ResolvedAt != 300 {
			t.Fatalf("notification %d resolved_at = %d, want 300", id, notice.ResolvedAt)
		}
		if id == firstID && notice.ReadAt == 0 {
			t.Fatal("resolving an incident must not clear or replace read_at")
		}
	}
	if found, resolvable, err := st.ResolveNotificationIncident(ctx, firstID, 400); err != nil || !found || !resolvable {
		t.Fatalf("repeated resolve = found:%v resolvable:%v err:%v", found, resolvable, err)
	}
	first, err := st.GetNotification(ctx, firstID)
	if err != nil || first == nil || first.ResolvedAt != 300 {
		t.Fatalf("repeated resolve overwrote resolution time: %+v, %v", first, err)
	}
	if found, resolvable, err := st.ResolveNotificationIncident(ctx, plainID, 500); err != nil || !found || resolvable {
		t.Fatalf("legacy notification resolution = found:%v resolvable:%v err:%v", found, resolvable, err)
	}
	if found, resolvable, err := st.ResolveNotificationIncident(ctx, 9999, 500); err != nil || found || resolvable {
		t.Fatalf("missing notification resolution = found:%v resolvable:%v err:%v", found, resolvable, err)
	}
}

func TestNotificationIncidentCorrelationIsExplicitScopedAndReversible(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "correlation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	add := func(sessionID, incidentID string, openedAt int64) int64 {
		t.Helper()
		id, err := st.AddNotificationRecord(ctx, Notification{
			Session: sessionID, Type: "error", Payload: "build failed",
			Category: NotificationCategoryRunFailure, Severity: NotificationSeverityError,
			IncidentID: incidentID, OpenedAt: openedAt, CreatedAt: openedAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := add("session-1", "run:r1", 100)
	firstDuplicate := add("session-1", "run:r1", 100)
	second := add("session-1", "run:r2", 200)
	third := add("session-1", "run:r3", 300)
	fourth := add("session-1", "run:r4", 350)
	otherSession := add("session-2", "run:r4", 400)
	approval, err := st.AddNotificationRecord(ctx, Notification{Session: "session-1", Category: NotificationCategoryApproval, IncidentID: "approval:a1", OpenedAt: 150})
	if err != nil {
		t.Fatal(err)
	}

	group, found, err := st.CorrelateNotificationIncidents(ctx, first, second)
	if err != nil || !found || group == "" {
		t.Fatalf("correlate = group:%q found:%v err:%v", group, found, err)
	}
	for _, id := range []int64{first, firstDuplicate, second} {
		notice, err := st.GetNotification(ctx, id)
		if err != nil || notice == nil || notice.CorrelationID != group {
			t.Fatalf("notification %d correlation = %+v, %v; want %q", id, notice, err, group)
		}
	}
	if _, _, err := st.CorrelateNotificationIncidents(ctx, first, firstDuplicate); !errors.Is(err, ErrNotificationCorrelationInvalid) {
		t.Fatalf("same incident duplicate correlation error = %v", err)
	}
	if _, _, err := st.CorrelateNotificationIncidents(ctx, first, otherSession); !errors.Is(err, ErrNotificationCorrelationInvalid) {
		t.Fatalf("cross-session correlation error = %v", err)
	}
	if _, _, err := st.CorrelateNotificationIncidents(ctx, first, approval); !errors.Is(err, ErrNotificationCorrelationInvalid) {
		t.Fatalf("approval correlation error = %v", err)
	}
	secondGroup, found, err := st.CorrelateNotificationIncidents(ctx, third, fourth)
	if err != nil || !found || secondGroup == "" {
		t.Fatalf("second correlation = group:%q found:%v err:%v", secondGroup, found, err)
	}
	if _, _, err := st.CorrelateNotificationIncidents(ctx, first, third); !errors.Is(err, ErrNotificationCorrelationConflict) {
		t.Fatalf("merging distinct groups error = %v", err)
	}

	found, unlinked, err := st.UnlinkNotificationIncident(ctx, second)
	if err != nil || !found || !unlinked {
		t.Fatalf("unlink = found:%v unlinked:%v err:%v", found, unlinked, err)
	}
	for _, id := range []int64{first, firstDuplicate} {
		notice, err := st.GetNotification(ctx, id)
		if err != nil || notice == nil || notice.CorrelationID != group {
			t.Fatalf("unlinking one occurrence changed other group member %d: %+v, %v", id, notice, err)
		}
	}
	if notice, err := st.GetNotification(ctx, second); err != nil || notice == nil || notice.CorrelationID != "" {
		t.Fatalf("unlinked occurrence still has a group: %+v, %v", notice, err)
	}
}

func TestNotificationMigrationLeavesLegacyMetadataUnknown(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE notifications (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		session TEXT NOT NULL DEFAULT '',
		type TEXT NOT NULL DEFAULT '',
		payload TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL DEFAULT 0,
		read_at INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO notifications(session,type,payload,created_at,read_at) VALUES('s','error','old',123,456)`); err != nil {
		t.Fatal(err)
	}

	var step migrate.Step
	for _, candidate := range sessionMigrations() {
		if candidate.Version == 14 {
			step = candidate
			break
		}
	}
	if step.Version != 14 {
		t.Fatal("notification lifecycle migration v14 not found")
	}
	if err := migrate.Apply(ctx, db, []migrate.Step{step}, false); err != nil {
		t.Fatal(err)
	}
	var category, severity, incidentID string
	var createdAt, readAt, openedAt, resolvedAt int64
	if err := db.QueryRowContext(ctx, `SELECT created_at,read_at,category,severity,incident_id,opened_at,resolved_at FROM notifications WHERE id=1`).
		Scan(&createdAt, &readAt, &category, &severity, &incidentID, &openedAt, &resolvedAt); err != nil {
		t.Fatal(err)
	}
	if createdAt != 123 || readAt != 456 {
		t.Fatalf("legacy notification timestamps changed: created=%d read=%d", createdAt, readAt)
	}
	if category != "" || severity != "" || incidentID != "" || openedAt != 0 || resolvedAt != 0 {
		t.Fatalf("migration fabricated historical metadata: category=%q severity=%q incident=%q opened=%d resolved=%d", category, severity, incidentID, openedAt, resolvedAt)
	}
}

func TestNotificationCorrelationMigrationLeavesLegacyRowsUnlinked(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy-correlation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE notifications (
		id INTEGER PRIMARY KEY AUTOINCREMENT, session TEXT NOT NULL DEFAULT '', type TEXT NOT NULL DEFAULT '',
		payload TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL DEFAULT 0, read_at INTEGER NOT NULL DEFAULT 0,
		category TEXT NOT NULL DEFAULT '', severity TEXT NOT NULL DEFAULT '', incident_id TEXT NOT NULL DEFAULT '',
		opened_at INTEGER NOT NULL DEFAULT 0, resolved_at INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO notifications(session,type,category,incident_id,opened_at) VALUES('s','error','run_failure','run:old',123)`); err != nil {
		t.Fatal(err)
	}
	var step migrate.Step
	for _, candidate := range sessionMigrations() {
		if candidate.Version == 15 {
			step = candidate
			break
		}
	}
	if step.Version != 15 {
		t.Fatal("notification correlation migration v15 not found")
	}
	if err := migrate.Apply(ctx, db, []migrate.Step{step}, false); err != nil {
		t.Fatal(err)
	}
	var correlationID string
	if err := db.QueryRowContext(ctx, `SELECT correlation_id FROM notifications WHERE id=1`).Scan(&correlationID); err != nil {
		t.Fatal(err)
	}
	if correlationID != "" {
		t.Fatalf("migration fabricated a correlation group %q for a legacy incident", correlationID)
	}
}
