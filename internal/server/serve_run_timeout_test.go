package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestPromptRejectsInvalidTimeoutSeconds(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	for _, tc := range []struct {
		name string
		body string
	}{
		{"negative", `{"prompt":"p","timeoutSeconds":-1}`},
		{"above maximum", `{"prompt":"p","timeoutSeconds":86401}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := postIdem(t, ts.URL+"/api/v1/prompt", tc.body)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
			var problem struct {
				Detail string `json:"detail"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&problem); err != nil {
				t.Fatal(err)
			}
			if problem.Detail == "" {
				t.Fatal("problem detail is empty")
			}
		})
	}
}

func TestAsyncRunWallClockTimeoutEndsFailed(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	s.runFn = func(ctx context.Context, _ *run.LiveRegistry, _ *agentRegistry, _, _, _, _ string) (string, string, error) {
		<-ctx.Done()
		return "ses_1", "", ctx.Err()
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"p","async":true,"timeoutSeconds":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		resp.Body.Close()
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}
	var accepted struct {
		RunID string `json:"runID"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()

	waitCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(waitCtx); err != nil {
		t.Fatalf("async run did not finish: %v", err)
	}
	r, err := s.ledger.GetRun(context.Background(), accepted.RunID)
	if err != nil || r == nil {
		t.Fatalf("run = %+v, err = %v", r, err)
	}
	if r.Status != run.StatusFailed || r.StopReason != "wall-clock" || r.Error != "wall-clock timeout after 1s" {
		t.Fatalf("run = status %q stop %q error %q", r.Status, r.StopReason, r.Error)
	}
	notifications, err := s.st.ListNotifications(context.Background(), "", false, 20)
	if err != nil || len(notifications) != 1 {
		t.Fatalf("notifications = %+v, err = %v", notifications, err)
	}
	if notifications[0].Category != session.NotificationCategoryRunFailure || notifications[0].Payload != "wall-clock timeout after 1s" {
		t.Fatalf("notification = %+v, want run-failure wall-clock", notifications[0])
	}
}

func TestRunLimitsEndpoint(t *testing.T) {
	t.Run("server default", func(t *testing.T) {
		t.Setenv("CREATECODE_RUN_TIMEOUT", "30m")
		s := newTestServer(t, 1, time.Second)
		ts := httptest.NewServer(s.handler())
		defer ts.Close()
		out := getJSON(t, ts.URL+"/api/v1/runs/limits")
		if out["defaultTimeoutSeconds"] != float64(1800) || out["maxTimeoutSeconds"] != float64(86400) {
			t.Fatalf("limits = %+v", out)
		}
	})

	t.Run("no limit", func(t *testing.T) {
		t.Setenv("CREATECODE_RUN_TIMEOUT", "0")
		s := newTestServer(t, 1, time.Second)
		ts := httptest.NewServer(s.handler())
		defer ts.Close()
		out := getJSON(t, ts.URL+"/api/v1/runs/limits")
		if out["defaultTimeoutSeconds"] != float64(0) || out["maxTimeoutSeconds"] != float64(86400) {
			t.Fatalf("limits = %+v", out)
		}
	})
}
