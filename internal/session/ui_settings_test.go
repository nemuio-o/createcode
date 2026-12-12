package session

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestUISettingsPersistenceCASAndReplay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "settings.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrateUISettings(ctx, s.db); err != nil {
		t.Fatal(err)
	}
	settings, etag, err := s.ReadUISettings(ctx)
	if err != nil || settings.NotificationRetentionDays != 30 || !settings.RestoreTabs {
		t.Fatalf("defaults %v %v", settings, err)
	}
	settings.RestoreTabs = false
	_, updated, err := s.WriteUISettings(ctx, etag, settings, "first")
	if err != nil || updated == etag {
		t.Fatalf("write %s %v", updated, err)
	}
	if _, _, err = s.WriteUISettings(ctx, etag, settings, "second"); !errors.Is(err, ErrUISettingsConflict) {
		t.Fatalf("stale update: %v", err)
	}
	if _, replayed, err := s.WriteUISettings(ctx, etag, settings, "first"); err != nil || replayed != updated {
		t.Fatalf("replay %s %v", replayed, err)
	}
	settings.RestoreTabs = true
	if _, _, err = s.WriteUISettings(ctx, updated, settings, "first"); !errors.Is(err, ErrUISettingsIdempotency) {
		t.Fatalf("reused key %v", err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = migrateUISettings(ctx, s.db); err != nil {
		t.Fatal(err)
	}
	settings, restored, err := s.ReadUISettings(ctx)
	if err != nil || settings.RestoreTabs || restored != updated {
		t.Fatalf("restart %v %s %v", settings, restored, err)
	}
}

func TestNotificationRetentionPreservesUnreadRecentAndUnresolvedIncidents(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "notifications.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	now := time.Now()
	old := now.Add(-60 * 24 * time.Hour).UnixMilli()
	for _, readAt := range []int64{0, old, now.UnixMilli()} {
		if _, err = s.db.ExecContext(ctx, `INSERT INTO notifications(session,type,payload,created_at,read_at) VALUES('session','completed','',?,?)`, old, readAt); err != nil {
			t.Fatal(err)
		}
	}
	unresolvedID, err := s.AddNotificationRecord(ctx, Notification{
		Session: "session", Type: "error", Payload: "old unresolved incident", CreatedAt: old,
		Category: NotificationCategoryRunFailure, Severity: NotificationSeverityError,
		IncidentID: "run:unresolved", OpenedAt: old,
	})
	if err != nil {
		t.Fatal(err)
	}
	resolvedID, err := s.AddNotificationRecord(ctx, Notification{
		Session: "session", Type: "error", Payload: "old resolved incident", CreatedAt: old,
		Category: NotificationCategoryRunFailure, Severity: NotificationSeverityError,
		IncidentID: "run:resolved", OpenedAt: old, ResolvedAt: old,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE notifications SET read_at=? WHERE id IN (?,?)`, old, unresolvedID, resolvedID); err != nil {
		t.Fatal(err)
	}
	count, err := s.PruneReadNotifications(ctx, 30, now)
	if err != nil || count != 2 {
		t.Fatalf("prune %d %v, want only old read non-incident and resolved notifications", count, err)
	}
	remaining, err := s.ListNotifications(ctx, "", false, 100)
	if err != nil || len(remaining) != 3 {
		t.Fatalf("remaining %v %v", remaining, err)
	}
	unread, err := s.ListNotifications(ctx, "", true, 100)
	if err != nil || len(unread) != 1 {
		t.Fatalf("unread lost %v %v", unread, err)
	}
	unresolved, err := s.GetNotification(ctx, unresolvedID)
	if err != nil || unresolved == nil || unresolved.ResolvedAt != 0 {
		t.Fatalf("old unresolved incident was pruned or altered: %+v %v", unresolved, err)
	}
}

func TestUISettingsValidation(t *testing.T) {
	for _, feed := range []string{"http://example.com/feed", "https://user:secret@example.com/feed", "https://127.0.0.1/feed", "https://example.com/feed?token=secret"} {
		settings := DefaultUISettings()
		settings.NewsFeedURL = feed
		if err := settings.Validate(); err == nil {
			t.Errorf("accepted unsafe or secret-bearing feed %q", feed)
		}
	}
}
