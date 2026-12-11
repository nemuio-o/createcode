package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

type approvalPostResult struct {
	status  int
	replay  bool
	approve session.Approval
}

func postApproval(t *testing.T, ts *httptest.Server, id, action string) approvalPostResult {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/approvals/"+id+"/"+action, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer root")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	result := approvalPostResult{
		status: resp.StatusCode,
		replay: resp.Header.Get("X-CreateCode-Idempotent-Replay") == "true",
	}
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, &result.approve); err != nil {
			t.Fatalf("decode approval: %v (body %q)", err, body)
		}
	}
	return result
}

func countApprovalEvents(t *testing.T, s *server, sessionID string) int {
	t.Helper()
	rows, err := s.st.EventsSince(context.Background(), sessionID, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, row := range rows {
		if row.Type == "approval" {
			n++
		}
	}
	return n
}

func TestApprovalDecisionIsIdempotent(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap", Session: "ses", Tool: "bash"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	first := postApproval(t, ts, "ap", "allow")
	if first.status != http.StatusOK || first.replay {
		t.Fatalf("first allow = %+v, want 200 without replay header", first)
	}
	second := postApproval(t, ts, "ap", "allow")
	if second.status != http.StatusOK || !second.replay {
		t.Fatalf("second allow = %+v, want 200 with replay header", second)
	}
	if got := countApprovalEvents(t, s, "ses"); got != 1 {
		t.Fatalf("approval events = %d, want 1", got)
	}
}

func TestApprovalDenyTwiceIsIdempotent(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap", Session: "ses", Tool: "bash"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	if got := postApproval(t, ts, "ap", "deny"); got.status != http.StatusOK {
		t.Fatalf("first deny = %d, want 200", got.status)
	}
	second := postApproval(t, ts, "ap", "deny")
	if second.status != http.StatusOK || !second.replay {
		t.Fatalf("second deny = %+v, want 200 replay", second)
	}
	if got := countApprovalEvents(t, s, "ses"); got != 1 {
		t.Fatalf("approval events = %d, want 1", got)
	}
}

func TestApprovalConflictingDecisionIsConflict(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap", Session: "ses", Tool: "bash"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	if got := postApproval(t, ts, "ap", "allow"); got.status != http.StatusOK {
		t.Fatalf("allow = %d, want 200", got.status)
	}
	if got := postApproval(t, ts, "ap", "deny"); got.status != http.StatusConflict || got.replay {
		t.Fatalf("conflicting deny = %+v, want 409 without replay", got)
	}
}

func TestApprovalRuleSavingActionAfterDecisionIsConflict(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap", Session: "ses", Tool: "bash"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	if got := postApproval(t, ts, "ap", "allow"); got.status != http.StatusOK {
		t.Fatalf("allow = %d, want 200", got.status)
	}
	// allow-always would also save a rule, which a plain allow never did, so it
	// must not report success on an approval that is already decided.
	for _, action := range []string{"allow-always", "allow-session"} {
		got := postApproval(t, ts, "ap", action)
		if got.status != http.StatusConflict || got.replay {
			t.Fatalf("%s after allow = %+v, want 409 without replay", action, got)
		}
	}
	if got := countApprovalEvents(t, s, "ses"); got != 1 {
		t.Fatalf("approval events = %d, want 1", got)
	}
}

func TestApprovalExpiredIsConflict(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	expiresAt := time.Now().Add(-time.Second).UnixMilli()
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap", Session: "ses", Tool: "bash", ExpiresAt: expiresAt}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := postApproval(t, ts, "ap", "allow")
	if got.status != http.StatusConflict || got.replay {
		t.Fatalf("expired allow = %+v, want 409 without replay", got)
	}
}

func TestApprovalConcurrentReplaysEmitOneEvent(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap", Session: "ses", Tool: "bash"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	const workers = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan int, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/approvals/ap/allow", nil)
			if err != nil {
				results <- 0
				return
			}
			req.Header.Set("Authorization", "Bearer root")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				results <- 0
				return
			}
			resp.Body.Close()
			results <- resp.StatusCode
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	for status := range results {
		if status != http.StatusOK {
			t.Fatalf("concurrent allow status = %d, want 200", status)
		}
	}
	if got := countApprovalEvents(t, s, "ses"); got != 1 {
		t.Fatalf("approval events = %d, want exactly 1", got)
	}
}

func TestApprovalStatusFilterValidation(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	for _, status := range []string{"", "pending", "approved", "denied", "expired", "all"} {
		target := ts.URL + "/api/v1/approvals"
		if status != "" {
			target += "?status=" + status
		}
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Authorization", "Bearer root")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status=%q = %d, want 200", status, resp.StatusCode)
		}
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/approvals?status=bogus", nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status=bogus = %d, want 400", resp.StatusCode)
	}
}
