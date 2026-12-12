package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestAsyncPromptReturns202AndRuns(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	started := make(chan struct{})
	release := make(chan struct{})
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		close(started)
		<-release
		return "ses_1", "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"p","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, "/api/v1/runs/") {
		t.Fatalf("Location = %q", loc)
	}
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out["runID"] == "" {
		t.Fatalf("body = %+v, err = %v", out, err)
	}

	<-started
	r, err := s.ledger.GetRun(context.Background(), out["runID"])
	if err != nil || r == nil || r.Status != run.StatusRunning {
		t.Fatalf("run = %+v, err = %v", r, err)
	}

	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		r, _ := s.ledger.GetRun(context.Background(), out["runID"])
		if r != nil && r.Status == run.StatusCompleted {
			if r.Response != "ok" {
				t.Fatalf("response = %q", r.Response)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("async run did not complete")
		}
		time.Sleep(5 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatalf("async run %s final writes did not finish: %v", out["runID"], err)
	}
	notifications, err := s.st.ListNotifications(context.Background(), "", false, 20)
	if err != nil || len(notifications) != 1 || notifications[0].Payload != "Task completed" {
		t.Fatalf("completion notification after async run: notifications=%+v err=%v", notifications, err)
	}
	if notifications[0].Category != session.NotificationCategoryRunComplete || notifications[0].Severity != session.NotificationSeverityInfo || notifications[0].IncidentID != "" {
		t.Fatalf("completion notification classification = %+v", notifications[0])
	}
}

func TestAsyncRunFailureCreatesResolvableIncidentMetadata(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	started := make(chan struct{})
	release := make(chan struct{})
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		close(started)
		<-release
		return "ses_1", "", errors.New("synthetic run failure")
	}
	tsServer := httptest.NewServer(s.handler())
	defer tsServer.Close()

	resp, err := postIdem(t, tsServer.URL+"/api/v1/prompt", `{"prompt":"p","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		resp.Body.Close()
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out["runID"] == "" {
		resp.Body.Close()
		t.Fatalf("body = %+v, err = %v", out, err)
	}
	resp.Body.Close()
	<-started
	sub, err := s.bus.SubscribeFiltered("", s.bus.LastID())
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatalf("async failure writes did not finish: %v", err)
	}
	notifications, err := s.st.ListNotifications(ctx, "", false, 20)
	if err != nil || len(notifications) != 1 {
		t.Fatalf("failure notifications = %+v, err=%v", notifications, err)
	}
	notice := notifications[0]
	if notice.Category != session.NotificationCategoryRunFailure || notice.Severity != session.NotificationSeverityError || notice.IncidentID != "run:"+out["runID"] || notice.OpenedAt <= 0 || notice.ResolvedAt != 0 {
		t.Fatalf("failure incident metadata = %+v", notice)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case event := <-sub.Events():
			if event.Type != "notice" {
				continue
			}
			var payload struct {
				ID     int64  `json:"id"`
				RunID  string `json:"runID"`
				Status string `json:"status"`
			}
			if err := json.Unmarshal(event.Data, &payload); err != nil {
				t.Fatalf("notification event payload: %v", err)
			}
			if payload.ID != notice.ID || payload.RunID != out["runID"] || payload.Status != "failed" {
				t.Fatalf("notification event = %+v, want persisted failure notification", payload)
			}
			return
		case <-deadline:
			t.Fatal("async run failure did not publish a notification event")
		}
	}
}

func TestAsyncPromptWithoutLedger(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	s.ledger = nil
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		return "ses_1", "ok", nil
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", strings.NewReader(`{"prompt":"p","async":true}`))
	req.Header.Set("Idempotency-Key", "test-key")
	s.handlePrompt(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
}
