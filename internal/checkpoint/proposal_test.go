package checkpoint

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAfterContentIsStored(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.SaveOpAtRootID(ctx, "ses", root, "a.txt", true, []byte("before\n"), "run_1", "write", OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAfter(ctx, id, true, []byte("after\n")); err != nil {
		t.Fatal(err)
	}

	items, err := s.History(ctx, root, "a.txt", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Origin != OriginAgent {
		t.Fatalf("origin = %q, want agent", items[0].Origin)
	}

	p, err := s.Proposal(ctx, root, "a.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Available || p.Reason != "" || !p.MatchesCurrent || p.RunID != "run_1" {
		t.Fatalf("proposal = %+v", p)
	}
}

func TestAfterContentOverLimitIsNotStored(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	big := make([]byte, MaxAfterBytes+1)
	for i := range big {
		big[i] = 'x'
	}
	if err := os.WriteFile(filepath.Join(root, "big.txt"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.SaveOpAtRootID(ctx, "ses", root, "big.txt", true, nil, "", "write", OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAfter(ctx, id, true, big); err != nil {
		t.Fatal(err)
	}
	p, err := s.Proposal(ctx, root, "big.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Available || p.Reason != "too_large" {
		t.Fatalf("proposal = %+v, want too_large", p)
	}
}

func TestProposalSelection(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("current\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := time.UnixMilli(1000)

	if err := s.SaveVersionAtRoot(ctx, "ses", root, "a.txt", true, []byte("legacy\n"), base, "run_0", "write"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SaveOpAtRootID(ctx, "ses", root, "a.txt", true, []byte("legacy\n"), "", "write", OriginUser); err != nil {
		t.Fatal(err)
	}

	p, err := s.Proposal(ctx, root, "a.txt", "")
	if err != nil {
		t.Fatal(err)
	}

	if p.Available || p.Reason != "legacy" {
		t.Fatalf("proposal = %+v, want legacy", p)
	}

	id, err := s.SaveOpAtRootID(ctx, "ses", root, "a.txt", true, []byte("current\n"), "run_2", "write", OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAfter(ctx, id, true, []byte("agent\n")); err != nil {
		t.Fatal(err)
	}
	p, err = s.Proposal(ctx, root, "a.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Available || p.RunID != "run_2" || p.MatchesCurrent {
		t.Fatalf("proposal = %+v", p)
	}

	if err := os.WriteFile(filepath.Join(root, "other.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err = s.Proposal(ctx, root, "other.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Available || p.Reason != "none" || p.ETag == "" {
		t.Fatalf("empty proposal = %+v", p)
	}
}

func TestProposalDeleteMatchesMissingFile(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	id, err := s.SaveOpAtRootID(ctx, "ses", root, "gone.txt", false, []byte("old\n"), "", "delete", OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAfter(ctx, id, false, nil); err != nil {
		t.Fatal(err)
	}
	p, err := s.Proposal(ctx, root, "gone.txt", "")
	if err != nil {
		t.Fatal(err)
	}

	if !p.Available || !p.MatchesCurrent {
		t.Fatalf("proposal = %+v, want available and matching the missing file", p)
	}
}

func TestProposalUnknownAfterStateIsNotADeletion(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	if err := os.WriteFile(filepath.Join(root, "kept.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveOpAtRootID(ctx, "ses", root, "kept.txt", true, []byte("old\n"), "", "write", OriginAgent); err != nil {
		t.Fatal(err)
	}
	p, err := s.Proposal(ctx, root, "kept.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Available || p.Reason != "legacy" {
		t.Fatalf("proposal = %+v, want unavailable with reason legacy", p)
	}
	if _, err := s.RestoreProposal(ctx, root, "kept.txt", ""); err == nil {
		t.Fatal("RestoreProposal succeeded for an unknown after state")
	}
	if data, err := os.ReadFile(filepath.Join(root, "kept.txt")); err != nil || string(data) != "mine\n" {
		t.Fatalf("file changed: %q, %v", data, err)
	}
}

func TestProposalEmptyFileIsRestorable(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	if err := os.WriteFile(filepath.Join(root, "empty.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.SaveOpAtRootID(ctx, "ses", root, "empty.txt", false, nil, "", "write", OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAfter(ctx, id, true, []byte{}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Proposal(ctx, root, "empty.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Available || p.MatchesCurrent {
		t.Fatalf("proposal = %+v, want available and different from the edit", p)
	}
	if _, err := s.RestoreProposal(ctx, root, "empty.txt", ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "empty.txt")); err != nil || len(data) != 0 {
		t.Fatalf("restored = %q, %v; want empty file", data, err)
	}
}

func TestRestoreProposalReversesUserEdit(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("user edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.SaveOpAtRootID(ctx, "ses", root, "a.txt", true, []byte("before\n"), "run_1", "write", OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAfter(ctx, id, true, []byte("agent\n")); err != nil {
		t.Fatal(err)
	}

	res, err := s.RestoreProposal(ctx, root, "a.txt", "ses")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Restored {
		t.Fatalf("result = %+v", res)
	}
	if got, _ := os.ReadFile(target); string(got) != "agent\n" {
		t.Fatalf("file = %q, want agent", got)
	}

	items, err := s.History(ctx, root, "a.txt", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	foundRestore := false
	for _, item := range items {
		if item.Origin == OriginRestore {
			foundRestore = true
		}
	}
	if !foundRestore {
		t.Fatalf("no restore row in %+v", items)
	}

	p, err := s.Proposal(ctx, root, "a.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Available || !p.MatchesCurrent {
		t.Fatalf("proposal after restore = %+v", p)
	}

	if _, err := s.RestoreProposal(ctx, root, "missing.txt", "ses"); err == nil {
		t.Fatal("restore of a missing proposal should fail")
	} else if un, ok := err.(*ProposalUnavailableError); !ok || un.Reason == "" {
		t.Fatalf("want ProposalUnavailableError, got %v", err)
	}
}

func TestHistoryOriginDefaultsToAgent(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	if err := s.SaveVersionAtRoot(ctx, "ses", root, "a.txt", true, []byte("x"), time.UnixMilli(1000), "", "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveOpAtRootID(ctx, "ses", root, "a.txt", true, []byte("y"), "", "write", OriginUser); err != nil {
		t.Fatal(err)
	}
	items, err := s.History(ctx, root, "a.txt", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	origins := map[string]bool{}
	for _, item := range items {
		origins[item.Origin] = true
	}
	if !origins[OriginAgent] || !origins[OriginUser] {
		t.Fatalf("origins = %+v", items)
	}
	if items[0].Origin != OriginUser {
		t.Fatalf("newest origin = %q, want user", items[0].Origin)
	}
}
