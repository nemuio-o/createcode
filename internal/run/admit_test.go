package run

import (
	"context"
	"testing"
)

func TestAdmitRun(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.AdmitRun(ctx, "ses_1", "p", "plan", "/tmp", "prompt", "k1", "hash1")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.GetRun(ctx, id)
	if err != nil || r == nil {
		t.Fatalf("run = %+v, err = %v", r, err)
	}
	if r.Status != StatusPending || r.Kind != "agent" || r.Prompt != "p" || r.CWD != "/tmp" {
		t.Fatalf("admitted run = %+v", r)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM idempotency WHERE scope='prompt' AND key='k1' AND run_id=?`, id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("idempotency row = %d, err = %v", n, err)
	}

	// No key -> no idempotency row.
	if _, err := s.AdmitRun(ctx, "ses_1", "p2", "plan", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	agentID, err := s.AdmitRunWithAgent(ctx, "ses_1", "p3", "plan", "/tmp", "reviewer", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	agentRun, err := s.GetRun(ctx, agentID)
	if err != nil || agentRun == nil || agentRun.AgentName != "reviewer" {
		t.Fatalf("Agent attribution = %+v, err=%v", agentRun, err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM idempotency`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("idempotency total = %d, err = %v", n, err)
	}
}
