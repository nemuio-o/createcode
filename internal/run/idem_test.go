package run

import (
	"context"
	"testing"
)

func TestIdempotencyLifecycle(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := int64(1_000_000)

	ok, err := s.IdemClaim(ctx, "POST /x|tok", "k", "hashA", now)
	if err != nil || !ok {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	// Second claim of the same key is not granted.
	if ok, err := s.IdemClaim(ctx, "POST /x|tok", "k", "hashA", now); err != nil || ok {
		t.Fatalf("re-claim = %v, %v", ok, err)
	}
	rec, err := s.IdemGet(ctx, "POST /x|tok", "k", now)
	if err != nil || rec == nil || rec.Status != StatusPending || rec.ReqHash != "hashA" {
		t.Fatalf("get = %+v, %v", rec, err)
	}
	if err := s.IdemComplete(ctx, "POST /x|tok", "k", 200, `{"ok":true}`); err != nil {
		t.Fatal(err)
	}
	rec, _ = s.IdemGet(ctx, "POST /x|tok", "k", now)
	if rec == nil || rec.Status != "200" || rec.Response != `{"ok":true}` {
		t.Fatalf("completed = %+v", rec)
	}

	// Past the TTL the record is absent (and deleted).
	later := now + IdemTTL.Milliseconds() + 1
	if rec, err := s.IdemGet(ctx, "POST /x|tok", "k", later); err != nil || rec != nil {
		t.Fatalf("expired get = %+v, %v", rec, err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM idempotency WHERE scope='POST /x|tok' AND key='k'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("expired rows = %d, err = %v", n, err)
	}
}

func TestIdemDelete(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.IdemClaim(ctx, "POST /x|", "k", "h", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.IdemDelete(ctx, "POST /x|", "k"); err != nil {
		t.Fatal(err)
	}
	if rec, _ := s.IdemGet(ctx, "POST /x|", "k", 1); rec != nil {
		t.Fatalf("record not deleted: %+v", rec)
	}
}
