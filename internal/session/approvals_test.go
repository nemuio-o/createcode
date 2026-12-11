package session

import (
	"context"
	"path/filepath"
	"testing"
)

func TestApprovalsLifecycle(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	now := int64(1_000_000)

	if err := st.CreateApproval(ctx, Approval{ID: "a1", Tool: "bash", Args: "rm -rf /", ReasonCode: "policy_explicit_ask"}); err != nil {
		t.Fatal(err)
	}
	ap, err := st.GetApproval(ctx, "a1")
	if err != nil || ap == nil || ap.Status != ApprovalPending || ap.ReasonCode != "policy_explicit_ask" || ap.RequestedAt <= 0 {
		t.Fatalf("approval = %+v, err = %v", ap, err)
	}
	notices, err := st.ListNotifications(ctx, "", false, 20)
	if err != nil || len(notices) != 1 {
		t.Fatalf("approval notification = %+v, err = %v", notices, err)
	}
	if notices[0].Category != NotificationCategoryApproval || notices[0].Severity != NotificationSeverityWarning ||
		notices[0].IncidentID != approvalIncidentID("a1") || notices[0].OpenedAt != ap.RequestedAt || notices[0].ResolvedAt != 0 {
		t.Fatalf("approval notification metadata = %+v", notices[0])
	}
	// Legacy rows have the migration defaults and remain explicitly unknown;
	// the migration must not manufacture historical request times or reasons.
	if _, err := st.db.ExecContext(ctx, `INSERT INTO approvals(id,tool,status) VALUES(?,?,?)`, "legacy", "write", ApprovalPending); err != nil {
		t.Fatal(err)
	}
	legacy, err := st.GetApproval(ctx, "legacy")
	if err != nil || legacy == nil || legacy.RequestedAt != 0 || legacy.ReasonCode != "" {
		t.Fatalf("legacy approval metadata = %+v, err = %v", legacy, err)
	}
	ok, err := st.DecideApproval(ctx, "a1", ApprovalApproved, "rev", now)
	if err != nil || !ok {
		t.Fatalf("decide = %v, %v", ok, err)
	}
	// A second decision is rejected (single consumer wins).
	if ok, _ := st.DecideApproval(ctx, "a1", ApprovalDenied, "other", now); ok {
		t.Fatal("double decision must be rejected")
	}
	if list, _ := st.ListApprovals(ctx, ApprovalApproved, 0); len(list) != 1 {
		t.Fatalf("approved = %d", len(list))
	}
	resolved, err := st.GetNotification(ctx, notices[0].ID)
	if err != nil || resolved == nil || resolved.ResolvedAt != now || resolved.ReadAt != 0 {
		t.Fatalf("approval resolution must not mark read: notice=%+v err=%v", resolved, err)
	}

	// Expired pending approval cannot be decided.
	if err := st.CreateApproval(ctx, Approval{ID: "a2", Tool: "bash", ExpiresAt: now - 1}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.DecideApproval(ctx, "a2", ApprovalApproved, "rev", now); ok {
		t.Fatal("expired approval must not be decidable")
	}
	if n, _ := st.ExpireApprovals(ctx, now); n != 1 {
		t.Fatalf("expired count = %d, want 1", n)
	}
	expiredApproval, err := st.GetApproval(ctx, "a2")
	if err != nil || expiredApproval == nil || expiredApproval.Status != ApprovalExpired || expiredApproval.DecidedAt != now {
		t.Fatalf("expired approval state = %+v, err=%v", expiredApproval, err)
	}
	notices, err = st.ListNotifications(ctx, "", false, 20)
	if err != nil || len(notices) != 2 {
		t.Fatalf("notifications after expiry = %+v, err=%v", notices, err)
	}
	var expiredNotice *Notification
	for i := range notices {
		if notices[i].IncidentID == approvalIncidentID("a2") {
			expiredNotice = &notices[i]
		}
	}
	if expiredNotice == nil || expiredNotice.ResolvedAt != now {
		t.Fatalf("expired approval incident = %+v", expiredNotice)
	}
}

func TestCancelRunExpiresOnlyItsPendingApprovalsAndResolvesNotices(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	for _, approval := range []Approval{
		{ID: "cancel-pending", RunID: "run-cancel", Session: "session-cancel", Tool: "bash"},
		{ID: "cancel-approved", RunID: "run-cancel", Session: "session-cancel", Tool: "bash"},
		{ID: "other-run-pending", RunID: "run-other", Session: "session-cancel", Tool: "bash"},
	} {
		if err := st.CreateApproval(ctx, approval); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := st.DecideApproval(ctx, "cancel-approved", ApprovalApproved, "test", 2_000_000); err != nil || !ok {
		t.Fatalf("seed accepted decision = %v, %v", ok, err)
	}
	const now = int64(2_000_100)
	count, err := st.ExpirePendingApprovalsForRun(ctx, "run-cancel", now)
	if err != nil || count != 1 {
		t.Fatalf("expired approvals = %d, err=%v; want 1", count, err)
	}
	if count, err := st.ExpirePendingApprovalsForRun(ctx, "run-cancel", now+1); err != nil || count != 0 {
		t.Fatalf("repeat expiry = %d, err=%v; want 0", count, err)
	}
	for id, want := range map[string]string{
		"cancel-pending":    ApprovalExpired,
		"cancel-approved":   ApprovalApproved,
		"other-run-pending": ApprovalPending,
	} {
		got, err := st.GetApproval(ctx, id)
		if err != nil || got == nil || got.Status != want {
			t.Errorf("approval %s = %+v err=%v; want %s", id, got, err, want)
		}
	}
	notices, err := st.ListNotifications(ctx, "session-cancel", false, 20)
	if err != nil {
		t.Fatal(err)
	}
	var cancelledNotice *Notification
	for i := range notices {
		if notices[i].IncidentID == approvalIncidentID("cancel-pending") {
			cancelledNotice = &notices[i]
		}
	}
	if cancelledNotice == nil || cancelledNotice.ResolvedAt != now {
		t.Fatalf("cancelled approval notice = %+v; want resolved at %d", cancelledNotice, now)
	}
}

func TestApprovalStateSurvivesStoreRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "approval-restart.db")
	ctx := context.Background()

	first, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	requested := int64(1_000_000)
	if err := first.CreateApproval(ctx, Approval{
		ID:          "approval-restart",
		RunID:       "run-restart",
		Session:     "session-restart",
		Tool:        "bash",
		Args:        `{"command":"echo approved"}`,
		ReasonCode:  "policy_explicit_ask",
		RequestedAt: requested,
		ExpiresAt:   requested + 100,
	}); err != nil {
		first.Close()
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := second.GetApproval(ctx, "approval-restart")
	if err != nil || pending == nil {
		second.Close()
		t.Fatalf("approval after first restart = %+v, err=%v", pending, err)
	}
	if pending.Status != ApprovalPending || pending.RunID != "run-restart" || pending.Session != "session-restart" ||
		pending.RequestedAt != requested || pending.ReasonCode != "policy_explicit_ask" {
		second.Close()
		t.Fatalf("pending approval after restart = %+v", pending)
	}

	decided, err := second.DecideApproval(ctx, pending.ID, ApprovalApproved, "owner", requested+50)
	if err != nil || !decided {
		second.Close()
		t.Fatalf("decide approval after restart = %v, err=%v", decided, err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	third, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer third.Close()
	approved, err := third.GetApproval(ctx, "approval-restart")
	if err != nil || approved == nil {
		t.Fatalf("approval after decision restart = %+v, err=%v", approved, err)
	}
	if approved.Status != ApprovalApproved || approved.DecidedBy != "owner" || approved.DecidedAt != requested+50 {
		t.Fatalf("approved state after restart = %+v", approved)
	}
	stillPending, err := third.ListApprovals(ctx, ApprovalPending, 10)
	if err != nil || len(stillPending) != 0 {
		t.Fatalf("pending approvals after decision restart = %+v, err=%v", stillPending, err)
	}
}
