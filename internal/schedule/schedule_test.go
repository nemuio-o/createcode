package schedule

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAddListDueAndDone(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.Add(ctx, Item{SessionID: "ses_test", Cwd: "/workspace", Prompt: "hi", Mode: "plan", Model: "provider/model", AgentName: "reviewer", RunAt: time.Now().Add(-time.Second).UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, "pending")
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %d, err = %v", len(list), err)
	}
	if list[0].Model != "provider/model" || list[0].AgentName != "reviewer" {
		t.Fatalf("scheduled execution context = model %q agent %q", list[0].Model, list[0].AgentName)
	}
	due, err := s.Due(ctx, time.Now().UnixMilli())
	if err != nil || len(due) != 1 || due[0].ID != id {
		t.Fatalf("due = %v, err = %v", due, err)
	}
	if due[0].Model != "provider/model" || due[0].AgentName != "reviewer" {
		t.Fatalf("due execution context = model %q agent %q", due[0].Model, due[0].AgentName)
	}
	claimed, err := s.Claim(ctx, time.Now().UnixMilli())
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim before done = %d, err = %v", len(claimed), err)
	}
	if err := s.SetStatus(ctx, id, "done"); err != nil {
		t.Fatal(err)
	}
	due2, _ := s.Due(ctx, time.Now().UnixMilli())
	if len(due2) != 0 {
		t.Fatalf("expected no due after done, got %d", len(due2))
	}
}

func TestClaimPreventsDoubleRun(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.Add(ctx, Item{Prompt: "hi", RunAt: time.Now().Add(-time.Second).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	first, err := s.Claim(ctx, time.Now().UnixMilli())
	if err != nil || len(first) != 1 {
		t.Fatalf("first claim = %d, err = %v", len(first), err)
	}
	second, err := s.Claim(ctx, time.Now().UnixMilli())
	if err != nil || len(second) != 0 {
		t.Fatalf("second claim = %d (item was double-claimed), err = %v", len(second), err)
	}
}

func TestStaleClaimBecomesUnknownAndCannotBeReplayed(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	const claimedAt = int64(1_700_000_000_000)
	id, err := s.Add(ctx, Item{SessionID: "ses_test", Prompt: "uncertain prompt", RunAt: claimedAt - 1})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.ClaimOwned(ctx, claimedAt, "worker-a")
	if err != nil || len(claimed) != 1 || claimed[0].ID != id {
		t.Fatalf("claim = %+v, err=%v", claimed, err)
	}
	if err := s.HeartbeatClaims(ctx, "worker-a", claimedAt+40_000); err != nil {
		t.Fatal(err)
	}
	if n, err := s.MarkStaleClaims(ctx, claimedAt+39_999); err != nil || n != 0 {
		t.Fatalf("fresh lease recovery = %d, err=%v; want no recovery", n, err)
	}
	if n, err := s.MarkStaleClaims(ctx, claimedAt+40_001); err != nil || n != 1 {
		t.Fatalf("stale lease recovery = %d, err=%v; want one unknown outcome", n, err)
	}
	if err := s.SetStatusOwned(ctx, id, "done", "worker-a"); err != nil {
		t.Fatal(err)
	}
	item, err := s.Get(ctx, id)
	if err != nil || item == nil || item.Status != "interrupted_unknown" {
		t.Fatalf("old owner settled recovered item: item=%+v err=%v", item, err)
	}
	active, err := s.List(ctx, "active")
	if err != nil || len(active) != 1 || active[0].Status != "interrupted_unknown" {
		t.Fatalf("active schedule list = %+v, err=%v", active, err)
	}
	if claimed, err := s.ClaimOwned(ctx, claimedAt+50_000, "worker-b"); err != nil || len(claimed) != 0 {
		t.Fatalf("unknown item was replayed: claim=%+v err=%v", claimed, err)
	}
	if ok, err := s.CancelPendingOrInterrupted(ctx, id); err != nil || !ok {
		t.Fatalf("explicit dismiss = %v, err=%v", ok, err)
	}
}

func TestActiveClaimCannotBeDismissed(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	const now = int64(1_700_000_000_000)
	id, err := s.Add(ctx, Item{Prompt: "active prompt", RunAt: now - 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimOwned(ctx, now, "worker-active"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.CancelPendingOrInterrupted(ctx, id); err != nil || ok {
		t.Fatalf("active claim dismissal = %v, err=%v; want protected", ok, err)
	}
}

func TestLegacyRowsMigrateWithWorkspaceModelDefaults(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE schedules (
		id TEXT PRIMARY KEY, session_id TEXT NOT NULL DEFAULT '', cwd TEXT NOT NULL DEFAULT '',
		prompt TEXT NOT NULL, mode TEXT NOT NULL DEFAULT 'plan', run_at INTEGER NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending', created_at INTEGER NOT NULL,
		recurrence TEXT NOT NULL DEFAULT '', every_n INTEGER NOT NULL DEFAULT 1,
		timezone TEXT NOT NULL DEFAULT 'UTC', stop_after INTEGER NOT NULL DEFAULT 0,
		stop_at INTEGER NOT NULL DEFAULT 0, occurrence INTEGER NOT NULL DEFAULT 0
	);
	INSERT INTO schedules(id,session_id,cwd,prompt,mode,run_at,status,created_at) VALUES('sch_old','ses_old','/old','old prompt','plan',1000,'pending',1);`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	item, err := s.Get(context.Background(), "sch_old")
	if err != nil || item == nil {
		t.Fatalf("legacy schedule = %+v, err = %v", item, err)
	}
	if item.Model != "" || item.AgentName != "" || item.Prompt != "old prompt" {
		t.Fatalf("legacy schedule migration changed defaults/data: %+v", item)
	}
}

func TestParseAt(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got, err := ParseAt("+10m", now); err != nil || !got.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("+10m -> %v, %v", got, err)
	}
	if got, err := ParseAt("2026-01-02T10:00", now); err != nil || got.Hour() != 10 {
		t.Fatalf("timestamp -> %v, %v", got, err)
	}
	if _, err := ParseAt("not-a-time", now); err == nil {
		t.Fatal("expected an error for an unparseable time")
	}
}

func TestNewAtTheSameMomentOnAFreshDatabase(t *testing.T) {
	for round := 0; round < 20; round++ {
		db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "same.db"))
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1) // as session.Open does
		start, errs := make(chan struct{}), make(chan error, 8)
		for i := 0; i < cap(errs); i++ {
			go func() {
				<-start
				_, err := New(db)
				errs <- err
			}()
		}
		close(start)
		for i := 0; i < cap(errs); i++ {
			if err := <-errs; err != nil {
				t.Errorf("round %d: %v", round, err)
			}
		}
		db.Close()
	}
}
