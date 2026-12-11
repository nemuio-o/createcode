package run

import (
	"context"
	"testing"
)

func TestIntentRecordsActor(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	actorCtx := ContextWithActor(ctx, "reviewer")
	if got := ActorFromContext(actorCtx); got != "reviewer" {
		t.Fatalf("actor ctx = %q", got)
	}
	if _, err := s.Intent(actorCtx, id, "ses_1", "write"); err != nil {
		t.Fatal(err)
	}
	var actor string
	if err := s.db.QueryRow(`SELECT actor FROM tool_intent WHERE run_id=?`, id).Scan(&actor); err != nil || actor != "reviewer" {
		t.Fatalf("actor = %q, err = %v", actor, err)
	}
	// No actor in context -> empty.
	if _, err := s.Intent(ctx, id, "ses_1", "read"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT actor FROM tool_intent WHERE run_id=? AND tool='read'`, id).Scan(&actor); err != nil || actor != "" {
		t.Fatalf("empty actor = %q, err = %v", actor, err)
	}
}
