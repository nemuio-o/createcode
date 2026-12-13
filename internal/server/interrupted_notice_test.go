package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func addInterruptedRun(t *testing.T, s *server, sessionID string) string {
	t.Helper()
	ctx := context.Background()
	id, err := s.ledger.AdmitRun(ctx, sessionID, "interrupted fixture", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Finish(ctx, id, run.StatusInterrupted); err != nil {
		t.Fatal(err)
	}
	return id
}

func sessionNotices(t *testing.T, s *server, sessionID string) []session.Notification {
	t.Helper()
	list, err := s.st.ListNotifications(context.Background(), sessionID, false, 100)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestNotifyInterruptedRunsCreatesOnce(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	first := addInterruptedRun(t, s, "ses_notice_a")
	second := addInterruptedRun(t, s, "ses_notice_b")

	s.notifyInterruptedRuns(context.Background())
	s.notifyInterruptedRuns(context.Background())

	for _, tc := range []struct{ sessionID, runID string }{
		{"ses_notice_a", first},
		{"ses_notice_b", second},
	} {
		list := sessionNotices(t, s, tc.sessionID)
		if len(list) != 1 {
			t.Fatalf("session %s notices = %d, want 1", tc.sessionID, len(list))
		}
		notice := list[0]
		if notice.Type != "run.interrupted" || notice.Category != session.NotificationCategoryRunFailure ||
			notice.Severity != session.NotificationSeverityWarning || notice.IncidentID != "run:"+tc.runID ||
			notice.Payload != interruptedNoticePayload || notice.OpenedAt == 0 {
			t.Fatalf("notice = %+v", notice)
		}
	}
}

func TestNotifyInterruptedRunsSkipsOtherRuns(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	if _, err := s.ledger.AdmitRun(ctx, "ses_pending", "p", "plan", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	completed, err := s.ledger.AdmitRun(ctx, "ses_completed", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Finish(ctx, completed, run.StatusCompleted); err != nil {
		t.Fatal(err)
	}

	s.notifyInterruptedRuns(ctx)

	list, err := s.st.ListNotifications(ctx, "", false, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("notices for non-interrupted runs = %+v, want none", list)
	}
}

func TestNotifyInterruptedRunsTemporarySessionOwnership(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "server-admin-token"
	ctx := context.Background()
	if err := s.st.SeedAPIToken(ctx, "owner", "read write", hashToken("owner-token")); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SeedAPIToken(ctx, "other", "read write", hashToken("other-token")); err != nil {
		t.Fatal(err)
	}
	temporary, err := s.st.CreateTemporarySession(ctx, "owner-operation", "owner-request", s.tempWorkspaceRoot, "owner", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	addInterruptedRun(t, s, temporary.ID)
	s.notifyInterruptedRuns(ctx)

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	listAs := func(token string) (int, []session.Notification) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/notifications?session="+temporary.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, nil
		}
		var page struct {
			Items []session.Notification `json:"items"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, page.Items
	}

	code, items := listAs("owner-token")
	if code != http.StatusOK || len(items) != 1 || items[0].Type != "run.interrupted" {
		t.Fatalf("owner list = %d %+v, want one interrupted notice", code, items)
	}
	if code, _ := listAs("other-token"); code != http.StatusNotFound {
		t.Fatalf("other list status = %d, want 404", code)
	}
}

func TestNotifyInterruptedRunsConcurrentCreatesOnce(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	first := addInterruptedRun(t, s, "ses_notice_c1")
	second := addInterruptedRun(t, s, "ses_notice_c2")

	const workers = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			s.notifyInterruptedRuns(context.Background())
		}()
	}
	close(start)
	wg.Wait()

	for _, tc := range []struct{ sessionID, runID string }{
		{"ses_notice_c1", first},
		{"ses_notice_c2", second},
	} {
		list := sessionNotices(t, s, tc.sessionID)
		if len(list) != 1 {
			t.Fatalf("session %s notices = %d, want 1", tc.sessionID, len(list))
		}
		if list[0].IncidentID != "run:"+tc.runID {
			t.Fatalf("notice incident = %q, want %q", list[0].IncidentID, "run:"+tc.runID)
		}
	}
}

func TestNotifyInterruptedRunsSkipsHistoricRuns(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	old := addInterruptedRun(t, s, "ses_notice_old")
	oldUpdated := time.Now().Add(-interruptedNoticeWindow - 24*time.Hour).UnixMilli()
	if _, err := s.st.DB().ExecContext(ctx, `UPDATE run SET time_updated=? WHERE id=?`, oldUpdated, old); err != nil {
		t.Fatal(err)
	}
	addInterruptedRun(t, s, "ses_notice_recent")

	s.notifyInterruptedRuns(ctx)

	if list := sessionNotices(t, s, "ses_notice_old"); len(list) != 0 {
		t.Fatalf("historic run notices = %+v, want none", list)
	}
	if list := sessionNotices(t, s, "ses_notice_recent"); len(list) != 1 {
		t.Fatalf("recent run notices = %d, want 1", len(list))
	}
}
