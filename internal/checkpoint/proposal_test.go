package checkpoint

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestAfterContentIsStored fills in after-content through SetAfter and checks the
// History rows carry the origin and the stored content.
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

// TestAfterContentOverLimitIsNotStored leaves after-content NULL for a large
// file, so Proposal reports too_large.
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

// TestProposalSelection covers the origin/reason precedence: the newest agent
// row wins over user and restore rows; legacy and missing rows are reported.
func TestProposalSelection(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("current\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := time.UnixMilli(1000)

	// Legacy agent row (origin "" and no after-content) written first.
	if err := s.SaveVersionAtRoot(ctx, "ses", root, "a.txt", true, []byte("legacy\n"), base, "run_0", "write"); err != nil {
		t.Fatal(err)
	}
	// User edit row is newer but must not be chosen as the proposal.
	if _, err := s.SaveOpAtRootID(ctx, "ses", root, "a.txt", true, []byte("legacy\n"), "", "write", OriginUser); err != nil {
		t.Fatal(err)
	}

	p, err := s.Proposal(ctx, root, "a.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	// The newest agent row is the legacy one, so the proposal is legacy.
	if p.Available || p.Reason != "legacy" {
		t.Fatalf("proposal = %+v, want legacy", p)
	}

	// A newer agent row with after-content becomes the proposal.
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

	// A file the AI never wrote has reason none.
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

// TestProposalDeleteHasNoAfterContent records that the file did not exist after
// the operation, so MatchesCurrent tracks a missing file.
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
	// after_state=deleted: the deletion itself is the proposal.
	if !p.Available || !p.MatchesCurrent {
		t.Fatalf("proposal = %+v, want available and matching the missing file", p)
	}
}

// TestProposalUnknownAfterStateIsNotADeletion guards the dangerous case: an
// agent row whose after hook never ran (failed write, tool without an after
// hook) must not be read as "the agent deleted the file", or going back would
// delete the user's file.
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

// TestProposalEmptyFileIsRestorable: an empty file written by the agent is a
// real proposal, not a missing or too-large one.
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

// TestRestoreProposalReversesUserEdit writes the agent's proposal back over a
// user-edited file and records an origin restore row.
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
	// The restored agent row now matches the file.
	p, err := s.Proposal(ctx, root, "a.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Available || !p.MatchesCurrent {
		t.Fatalf("proposal after restore = %+v", p)
	}
	// A restore of an unavailable proposal reports the reason.
	if _, err := s.RestoreProposal(ctx, root, "missing.txt", "ses"); err == nil {
		t.Fatal("restore of a missing proposal should fail")
	} else if un, ok := err.(*ProposalUnavailableError); !ok || un.Reason == "" {
		t.Fatalf("want ProposalUnavailableError, got %v", err)
	}
}

// TestHistoryOriginDefaultsToAgent keeps legacy rows (origin "") reported as
// "agent" and user rows as "user".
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
