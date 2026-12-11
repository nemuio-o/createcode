package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

func TestAllowSessionAutoApprovesSameToolOnlyInThatSession(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	ctx := context.Background()
	root := t.TempDir()
	sessionID, err := s.st.CreateProjectSession(ctx, "scope", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	otherSession, err := s.st.CreateProjectSession(ctx, "other", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.CreateApproval(ctx, session.Approval{ID: "ap-scope", Session: sessionID, Tool: "bash", Args: `{"command":"go test"}`}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/approvals/ap-scope/allow-session", nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("allow-session = %d, want 200", resp.StatusCode)
	}

	backend := approvalBackend{st: s.st, runID: "run-1", session: sessionID}
	autoID, err := backend.RequestWithReason(ctx, "bash", `{"command":"go build"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	auto, err := s.st.GetApproval(ctx, autoID)
	if err != nil || auto == nil {
		t.Fatalf("auto approval = %+v, err = %v", auto, err)
	}
	if auto.Status != session.ApprovalApproved || auto.DecidedBy != "session" {
		t.Fatalf("auto approval = %+v, want an approved session decision", auto)
	}

	// A different tool in the same session still asks.
	otherToolID, err := backend.RequestWithReason(ctx, "write", `{"path":"x"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if otherTool, _ := s.st.GetApproval(ctx, otherToolID); otherTool == nil || otherTool.Status != session.ApprovalPending {
		t.Fatalf("different tool approval = %+v, want pending", otherTool)
	}

	// The same tool in another session still asks.
	otherSessionBackend := approvalBackend{st: s.st, runID: "run-2", session: otherSession}
	otherID, err := otherSessionBackend.RequestWithReason(ctx, "bash", `{"command":"go build"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if other, _ := s.st.GetApproval(ctx, otherID); other == nil || other.Status != session.ApprovalPending {
		t.Fatalf("other session approval = %+v, want pending", other)
	}
}

func TestAllowSessionIsForgottenByANewServer(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	allowToolForSession(s.st, "ses-restart", "bash")

	fresh := newTestServer(t, 2, time.Second)
	backend := approvalBackend{st: fresh.st, runID: "run", session: "ses-restart"}
	id, err := backend.RequestWithReason(ctx, "bash", `{"command":"x"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := fresh.st.GetApproval(ctx, id); got == nil || got.Status != session.ApprovalPending {
		t.Fatalf("new server approval = %+v, want pending (in-memory scope must not survive)", got)
	}
}
