package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/schedule"
)

func TestQueueRunEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "queued task", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.EnqueueJob(ctx, sessionID, "do it", "plan", ""); err != nil {
		t.Fatal(err)
	}
	var calls int32
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		calls++
		return sessionID, "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/queue/run", "")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("queue run = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Processed int `json:"processed"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Processed != 1 {
		t.Fatalf("processed = %+v, err = %v", out, err)
	}
	resp.Body.Close()
	if calls != 1 {
		t.Fatalf("runFn calls = %d, want 1", calls)
	}
	if done, _ := s.ledger.ListJobs(ctx, run.JobDone); len(done) != 1 {
		t.Fatalf("done jobs = %d, want 1", len(done))
	}
}

func TestQueueRunDoesNotClaimBeforeServerCapacity(t *testing.T) {
	s := newTestServer(t, 1, 20*time.Millisecond)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "queued capacity task", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.EnqueueJob(ctx, sessionID, "do it", "plan", ""); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		calls++
		return sessionID, "ok", nil
	}
	s.sem <- struct{}{}
	tsrv := httptest.NewServer(s.handler())
	defer tsrv.Close()
	post := func() (*http.Response, error) {
		req, err := http.NewRequest(http.MethodPost, tsrv.URL+"/api/v1/queue/run", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Idempotency-Key", "queue-capacity-retry")
		return http.DefaultClient.Do(req)
	}
	resp, err := post()
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("queue run under saturation = %d, want 503", resp.StatusCode)
	}
	queued, err := s.ledger.ListJobs(ctx, run.JobQueued)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 {
		t.Fatalf("queued jobs after capacity rejection = %d, want 1", len(queued))
	}
	<-s.sem
	retry, err := post()
	if err != nil {
		t.Fatal(err)
	}
	retry.Body.Close()
	if retry.StatusCode != http.StatusOK || calls != 1 {
		t.Fatalf("same-key retry = status %d, calls %d; want 200 and one execution", retry.StatusCode, calls)
	}
}

func TestQueueWorkerCancellationLeavesJobQueuedWhileWaitingForCapacity(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "queued worker task", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.EnqueueJob(ctx, sessionID, "do it", "plan", ""); err != nil {
		t.Fatal(err)
	}
	s.sem <- struct{}{}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := runQueuedJobs(cancelled, s.st, s.ledger, s.live, s.agents, s.sem); err == nil {
		t.Fatal("runQueuedJobs error = nil, want context cancellation")
	}
	queued, err := s.ledger.ListJobs(ctx, run.JobQueued)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 {
		t.Fatalf("queued jobs after cancellation = %d, want 1", len(queued))
	}
}

func TestFinishQueuedJobPersistsCancellationAfterExecutionContextEnds(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "cancelled queue task", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	jobID, err := s.ledger.EnqueueJob(ctx, sessionID, "do it", "plan", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.ClaimJobByID(ctx, jobID); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := finishQueuedJob(cancelled, s.ledger, jobID, run.JobCancelled, "context canceled"); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.ledger.ListJobs(ctx, run.JobCancelled)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ID != jobID {
		t.Fatalf("cancelled jobs = %+v, want job %s", jobs, jobID)
	}
}

func TestDueSchedulesSkipClaimWhenServerCapacityIsFull(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	id, err := sch.Add(context.Background(), schedule.Item{
		Cwd: t.TempDir(), Prompt: "due", Mode: "plan", RunAt: time.Now().Add(-time.Minute).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	s.sem <- struct{}{}
	n, err := runDueSchedulesWithCapacity(context.Background(), s.sem)
	if err != nil || n != 0 {
		t.Fatalf("runDueSchedulesWithCapacity = (%d, %v), want (0, nil)", n, err)
	}
	item, err := sch.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if item == nil || item.Status != "pending" {
		t.Fatalf("schedule after full-capacity tick = %+v, want pending", item)
	}
}
