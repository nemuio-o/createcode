package run

import (
	"context"
	"testing"
	"time"
)

func TestListUnknownSinceFiltersByUpdateTime(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	oldID, err := s.AdmitRun(ctx, "ses_old", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	recentID, err := s.AdmitRun(ctx, "ses_recent", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{oldID, recentID} {
		if err := s.Finish(ctx, id, StatusInterrupted); err != nil {
			t.Fatal(err)
		}
	}
	oldUpdated := time.Now().Add(-8 * 24 * time.Hour).UnixMilli()
	if _, err := s.db.ExecContext(ctx, `UPDATE run SET time_updated=? WHERE id=?`, oldUpdated, oldID); err != nil {
		t.Fatal(err)
	}

	windowStart := time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	since, err := s.ListUnknownSince(ctx, windowStart)
	if err != nil {
		t.Fatal(err)
	}
	if len(since) != 1 || since[0].RunID != recentID {
		t.Fatalf("ListUnknownSince = %+v, want only %s", since, recentID)
	}

	all, err := s.ListUnknown(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("ListUnknown = %d rows, want 2", len(all))
	}
}
