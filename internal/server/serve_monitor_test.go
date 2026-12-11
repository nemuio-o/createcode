package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/session"
)

func getJSON(t *testing.T, url string) map[string]any {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d", url, resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRunDetailEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.ledger.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.ledger.Intent(ctx, id, "ses_1", "bash")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Outcome(ctx, intent, "ok"); err != nil {
		t.Fatal(err)
	}
	childID, childLease, err := s.ledger.BeginChild(ctx, "ses_1", id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunPromptOwned(ctx, childID, childLease, "inspect delegated work"); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunResponseOwned(ctx, childID, childLease, "child result"); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.FinishOwned(ctx, childID, childLease, run.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	foreignChildID, foreignChildLease, err := s.ledger.BeginChild(ctx, "ses_other", id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunResponseOwned(ctx, foreignChildID, foreignChildLease, "must not leak"); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.FinishOwned(ctx, foreignChildID, foreignChildLease, run.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/runs/"+id+"/detail")
	rn, ok := got["run"].(map[string]any)
	if !ok || rn["ID"] != id {
		t.Fatalf("run detail = %+v", got)
	}
	intents, ok := got["intents"].([]any)
	if !ok || len(intents) != 1 {
		t.Fatalf("intents = %+v", got["intents"])
	}
	if _, ok := got["tool_counts"].(map[string]any); !ok {
		t.Fatalf("tool_counts missing: %+v", got)
	}
	children, ok := got["children"].([]any)
	if !ok || len(children) != 1 {
		t.Fatalf("children = %+v, want one same-session child", got["children"])
	}
	child, ok := children[0].(map[string]any)
	if !ok || child["id"] != childID || child["status"] != run.StatusCompleted || child["prompt"] != "inspect delegated work" || child["response"] != "child result" {
		t.Fatalf("child detail = %+v", children[0])
	}
}

func TestRunDetailNotFound(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/runs/run_missing/detail", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestAuditEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.ledger.AdmitRun(ctx, "ses_aud", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.Intent(ctx, id, "ses_aud", "read"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/audit?session=ses_aud")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("audit items = %+v", got["items"])
	}
	byRun := getJSON(t, ts.URL+"/api/v1/audit?run="+id)
	if items, _ := byRun["items"].([]any); len(items) != 1 {
		t.Fatalf("audit by run = %+v", byRun["items"])
	}
}

func TestAdminSummaryEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.ledger.AdmitRun(context.Background(), "ses_1", "p", "plan", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/admin/summary")
	if got["total_runs"] != float64(1) {
		t.Fatalf("summary = %+v", got)
	}
}

func TestRecoveryEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/recovery")
	if _, ok := got["items"]; !ok {
		t.Fatalf("recovery GET = %+v", got)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/recovery", "")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("recovery POST status = %d", resp.StatusCode)
	}
	var res map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatal(err)
	}
	if _, ok := res["unknown_runs"]; !ok {
		t.Fatalf("recovery POST = %+v", res)
	}
}

func TestRecoveryEndpointReturnsEmptyArrayWhenNoUnknownRuns(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/recovery")
	items, ok := got["items"].([]any)
	if !ok || items == nil || len(items) != 0 {
		t.Fatalf("recovery GET items = %#v; want an empty JSON array", got["items"])
	}
}

func TestSchedulesEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sch.Add(context.Background(), schedule.Item{
		SessionID: "ses_1", Prompt: "later", Mode: "plan", RunAt: time.Now().Add(time.Hour).UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/schedules")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("schedules = %+v", got["items"])
	}
}

func TestScheduleDetailAndTriggerEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	sessionID, err := s.st.CreateSession(ctx, "scheduled fixture", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	id, err := sch.Add(ctx, schedule.Item{
		SessionID: sessionID, Cwd: root, Prompt: "synthetic scheduled prompt", Mode: "plan", RunAt: time.Now().Add(time.Hour).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	detail := getJSON(t, ts.URL+"/api/v1/schedules/"+id)
	if detail["ID"] != id || detail["SessionID"] != sessionID {
		t.Fatalf("GET schedule = %+v", detail)
	}
	triggered, err := postIdem(t, ts.URL+"/api/v1/schedules/"+id+"/trigger", "")
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]string
	if err := json.NewDecoder(triggered.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	triggered.Body.Close()
	if triggered.StatusCode != http.StatusCreated || result["jobID"] == "" {
		t.Fatalf("POST schedule trigger = %d %+v", triggered.StatusCode, result)
	}
	jobs, err := s.ledger.ListJobs(ctx, run.JobQueued)
	if err != nil || len(jobs) != 1 || jobs[0].Prompt != "synthetic scheduled prompt" {
		t.Fatalf("triggered jobs = %+v err=%v", jobs, err)
	}
}

func TestScheduleCancelRejectsRunningButAllowsDismissalAfterRecovery(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	sessionID, err := s.st.CreateSession(ctx, "schedule recovery fixture", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	id, err := sch.Add(ctx, schedule.Item{SessionID: sessionID, Cwd: root, Prompt: "synthetic schedule", RunAt: time.Now().Add(-time.Minute).UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sch.ClaimOwned(ctx, time.Now().UnixMilli(), "worker-test"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	response, err := postIdem(t, ts.URL+"/api/v1/schedules/"+id+"/cancel", "")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("cancel running schedule = %d, want 409", response.StatusCode)
	}
	item, err := sch.Get(ctx, id)
	if err != nil || item == nil || item.Status != "running" {
		t.Fatalf("running schedule after rejected cancellation = %+v, err=%v", item, err)
	}
	if count, err := sch.MarkStaleClaims(ctx, time.Now().Add(time.Second).UnixMilli()); err != nil || count != 1 {
		t.Fatalf("mark interrupted = %d, err=%v", count, err)
	}
	listed := getJSON(t, ts.URL+"/api/v1/schedules?status=active")
	items, ok := listed["items"].([]any)
	if !ok || len(items) != 1 || items[0].(map[string]any)["Status"] != "interrupted_unknown" {
		t.Fatalf("active schedule list = %#v", listed["items"])
	}
	response, err = postIdem(t, ts.URL+"/api/v1/schedules/"+id+"/cancel", "")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("dismiss interrupted schedule = %d, want 200", response.StatusCode)
	}
	item, err = sch.Get(ctx, id)
	if err != nil || item != nil {
		t.Fatalf("dismissed schedule remains = %+v, err=%v", item, err)
	}
}

func TestQueueEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.ledger.EnqueueJob(context.Background(), "ses_1", "do it", "plan", ""); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/queue")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("queue = %+v", got["items"])
	}
}

func TestQueueCancelEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.ledger.EnqueueJob(ctx, "ses_1", "do it", "plan", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/queue/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("queue cancel status = %d", resp.StatusCode)
	}
	queued := getJSON(t, ts.URL+"/api/v1/queue")
	if items, _ := queued["items"].([]any); len(items) != 0 {
		t.Fatalf("queue after cancel = %+v", queued)
	}
	// Cancelling again is a conflict (no longer queued).
	again, err := http.Post(ts.URL+"/api/v1/queue/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	again.Body.Close()
	if again.StatusCode != http.StatusConflict {
		t.Fatalf("re-cancel status = %d, want 409", again.StatusCode)
	}
}

func TestQueueCancelRejectsPendingAgentRun(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id, err := s.ledger.AdmitRun(context.Background(), "ses_1", "do it", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/queue/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("queue cancel for agent run = %d, want 409", resp.StatusCode)
	}

	got, err := s.ledger.GetRun(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Status != run.StatusPending {
		t.Fatalf("agent run after queue cancel = %+v, want pending", got)
	}
}

func TestRunStopEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.ledger.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.Adopt(ctx, id); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/runs/"+id+"/stop", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("stop status = %d, want 202", resp.StatusCode)
	}
	requested, err := s.ledger.StopRequested(ctx, id)
	if err != nil || !requested {
		t.Fatalf("StopRequested = %v, %v", requested, err)
	}
}

func TestRunStopNotRunning(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.ledger.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Finish(ctx, id, run.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/runs/"+id+"/stop", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stop on completed run status = %d, want 409", resp.StatusCode)
	}
}

func TestNotificationsEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.AddNotification(ctx, "ses_1", "run.completed", "done")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	first := getJSON(t, ts.URL+"/api/v1/notifications")
	if items, _ := first["items"].([]any); len(items) != 1 {
		t.Fatalf("notifications = %+v", first)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/notifications/"+strconv.FormatInt(id, 10)+"/read", "")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read status = %d", resp.StatusCode)
	}
	got := getJSON(t, ts.URL+"/api/v1/notifications?unread=1")
	if items, _ := got["items"].([]any); len(items) != 0 {
		t.Fatalf("unread after read = %+v", items)
	}
}

func TestNotificationReadAllAndDeleteRoutes(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	firstID, err := s.st.AddNotification(ctx, "", "run.completed", "first")
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := s.st.AddNotification(ctx, "", "run.completed", "second")
	if err != nil {
		t.Fatal(err)
	}
	deletedID, err := s.st.AddNotification(ctx, "", "run.completed", "delete me")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	readAll, err := postIdem(t, ts.URL+"/api/v1/notifications/read-all", "{}")
	if err != nil {
		t.Fatal(err)
	}
	var marked struct {
		Marked int64 `json:"marked"`
	}
	if err := json.NewDecoder(readAll.Body).Decode(&marked); err != nil {
		readAll.Body.Close()
		t.Fatal(err)
	}
	readAll.Body.Close()
	if readAll.StatusCode != http.StatusOK || marked.Marked != 3 {
		t.Fatalf("read-all status=%d marked=%d, want 200 and 3", readAll.StatusCode, marked.Marked)
	}
	unread := getJSON(t, ts.URL+"/api/v1/notifications?unread=1")
	if items, _ := unread["items"].([]any); len(items) != 0 {
		t.Fatalf("unread after read-all = %+v", unread)
	}

	deleteReq, err := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/notifications/"+strconv.FormatInt(deletedID, 10), nil)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := http.DefaultClient.Do(deleteReq)
	if err != nil {
		t.Fatal(err)
	}
	deleted.Body.Close()
	if deleted.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d, want %d", deleted.StatusCode, http.StatusNoContent)
	}

	all := getJSON(t, ts.URL+"/api/v1/notifications")
	items, _ := all["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("notifications after delete = %+v", all)
	}
	seen := map[float64]bool{}
	for _, item := range items {
		if notice, ok := item.(map[string]any); ok {
			id, ok := notice["id"].(float64)
			if !ok {
				t.Fatalf("notification has no numeric id: %+v", notice)
			}
			seen[id] = true
		} else {
			t.Fatalf("unexpected notification item: %+v", item)
		}
	}
	if !seen[float64(firstID)] || !seen[float64(secondID)] || seen[float64(deletedID)] {
		t.Fatalf("notifications after delete contain unexpected IDs: %+v", items)
	}
}

func TestNotificationResolveRouteSeparatesResolutionFromRead(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	firstID, err := s.st.AddNotificationRecord(ctx, session.Notification{
		Session: "ses_1", Type: "error", Payload: "first",
		Category: session.NotificationCategoryRunFailure, Severity: session.NotificationSeverityError,
		IncidentID: "run:run-1", OpenedAt: 100, CreatedAt: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := s.st.AddNotificationRecord(ctx, session.Notification{
		Session: "ses_1", Type: "error", Payload: "repeat",
		Category: session.NotificationCategoryRunFailure, Severity: session.NotificationSeverityError,
		IncidentID: "run:run-1", OpenedAt: 100, CreatedAt: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	approvalID := "approval-1"
	if err := s.st.CreateApproval(ctx, session.Approval{ID: approvalID, Session: "ses_1", Tool: "write", RequestedAt: 250}); err != nil {
		t.Fatal(err)
	}
	approvalNotices, err := s.st.ListNotifications(ctx, "ses_1", false, 10)
	if err != nil || len(approvalNotices) != 3 {
		t.Fatalf("notifications before resolve = %+v, err=%v", approvalNotices, err)
	}
	var approvalNoticeID int64
	for _, notice := range approvalNotices {
		if notice.IncidentID == "approval:"+approvalID {
			approvalNoticeID = notice.ID
		}
	}
	if approvalNoticeID == 0 {
		t.Fatal("approval incident notification not found")
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	response, err := postIdem(t, ts.URL+"/api/v1/notifications/"+strconv.FormatInt(firstID, 10)+"/resolve", "")
	if err != nil {
		t.Fatal(err)
	}
	var resolved struct {
		ID       int64 `json:"id"`
		Resolved bool  `json:"resolved"`
	}
	if err := json.NewDecoder(response.Body).Decode(&resolved); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !resolved.Resolved || resolved.ID != firstID {
		t.Fatalf("resolve response status=%d body=%+v", response.StatusCode, resolved)
	}
	for _, id := range []int64{firstID, secondID} {
		notice, err := s.st.GetNotification(ctx, id)
		if err != nil || notice == nil || notice.ResolvedAt == 0 {
			t.Fatalf("incident event %d not resolved: %+v, %v", id, notice, err)
		}
		if notice.ReadAt != 0 {
			t.Fatalf("resolving incident %d also marked it read", id)
		}
	}
	approvalNotice, err := s.st.GetNotification(ctx, approvalNoticeID)
	if err != nil || approvalNotice == nil || approvalNotice.ResolvedAt != 0 {
		t.Fatalf("run-failure resolution changed approval incident: %+v, %v", approvalNotice, err)
	}

	response, err = postIdem(t, ts.URL+"/api/v1/notifications/"+strconv.FormatInt(approvalNoticeID, 10)+"/resolve", "")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("approval incident resolve status=%d, want 409", response.StatusCode)
	}
	response, err = postIdem(t, ts.URL+"/api/v1/notifications/99999/resolve", "")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("missing notification resolve status=%d, want 404", response.StatusCode)
	}
}

func TestNotificationCorrelationRoutesLinkOnlySameSessionRunFailures(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	add := func(sessionID, incidentID string, openedAt int64) int64 {
		t.Helper()
		id, err := s.st.AddNotificationRecord(ctx, session.Notification{
			Session: sessionID, Type: "error", Payload: "build failed",
			Category: session.NotificationCategoryRunFailure, Severity: session.NotificationSeverityError,
			IncidentID: incidentID, OpenedAt: openedAt, CreatedAt: openedAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := add("ses_1", "run:one", 100)
	second := add("ses_1", "run:two", 200)
	otherSession := add("ses_2", "run:three", 300)
	approvalID, err := s.st.AddNotificationRecord(ctx, session.Notification{
		Session: "ses_1", Type: "approval", Payload: "approval requested",
		Category: session.NotificationCategoryApproval, IncidentID: "approval:ap-1", OpenedAt: 150,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	response, err := postIdem(t, ts.URL+"/api/v1/notifications/"+strconv.FormatInt(first, 10)+"/correlate", `{"with_id":`+strconv.FormatInt(second, 10)+`}`)
	if err != nil {
		t.Fatal(err)
	}
	var linked struct {
		CorrelationID string `json:"correlation_id"`
		Linked        bool   `json:"linked"`
	}
	if err := json.NewDecoder(response.Body).Decode(&linked); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !linked.Linked || linked.CorrelationID == "" {
		t.Fatalf("link response status=%d body=%+v", response.StatusCode, linked)
	}
	listed := getJSON(t, ts.URL+"/api/v1/notifications?limit=500")
	items, _ := listed["items"].([]any)
	for _, raw := range items {
		row, _ := raw.(map[string]any)
		if id := int64(row["id"].(float64)); id == first || id == second {
			if row["correlation_id"] != linked.CorrelationID {
				t.Fatalf("listed notification %d correlation_id=%v, want %q", id, row["correlation_id"], linked.CorrelationID)
			}
		}
	}

	for _, targetID := range []int64{otherSession, approvalID} {
		response, err = postIdem(t, ts.URL+"/api/v1/notifications/"+strconv.FormatInt(first, 10)+"/correlate", `{"with_id":`+strconv.FormatInt(targetID, 10)+`}`)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusConflict {
			t.Fatalf("invalid target %d link status=%d, want 409", targetID, response.StatusCode)
		}
	}

	request, err := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/notifications/"+strconv.FormatInt(second, 10)+"/correlate", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Idempotency-Key", "test-unlink-notification-correlation")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("unlink status=%d, want 200", response.StatusCode)
	}
	for _, id := range []int64{first, second} {
		notice, err := s.st.GetNotification(ctx, id)
		if err != nil || notice == nil {
			t.Fatalf("get notification %d after unlink: %+v, %v", id, notice, err)
		}
		want := linked.CorrelationID
		if id == second {
			want = ""
		}
		if notice.CorrelationID != want {
			t.Fatalf("notification %d group=%q, want %q", id, notice.CorrelationID, want)
		}
	}
}

func TestErrorsEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.st.AddError(context.Background(), "ses_1", "run_x", "boom"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/errors?session=ses_1")
	items, _ := got["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("errors = %+v", got["items"])
	}
	if m, _ := items[0].(map[string]any); m["message"] != "boom" {
		t.Fatalf("error message = %+v", items[0])
	}
}

func TestScheduleCreateAndCancel(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.st.CreateAgent(context.Background(), "reviewer", "", "", "", "review instructions"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/schedules", `{"session":"ses_1","prompt":"later","at":"1h","model":"provider/model-synthetic","agentName":"reviewer"}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", resp.StatusCode)
	}
	var created map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("no schedule id: %+v", created)
	}
	listed := getJSON(t, ts.URL+"/api/v1/schedules")
	items, _ := listed["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("schedules = %+v", listed)
	}
	item, _ := items[0].(map[string]any)
	if item["Model"] != "provider/model-synthetic" || item["AgentName"] != "reviewer" {
		t.Fatalf("scheduled execution context = %+v", item)
	}
	cancel, err := http.Post(ts.URL+"/api/v1/schedules/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	cancel.Body.Close()
	if cancel.StatusCode != http.StatusOK {
		t.Fatalf("cancel status = %d", cancel.StatusCode)
	}
}

func TestSessionLogs(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.ledger.AdmitRun(context.Background(), "ses_log", "p", "plan", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/sessions/ses_log/logs")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("logs = %+v", got["items"])
	}
}

func TestCancelDurableStop(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.ledger.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.Adopt(ctx, id); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/cancel", "application/json", strings.NewReader(`{"runID":"`+id+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("cancel (remote) status = %d, want 202", resp.StatusCode)
	}
	requested, err := s.ledger.StopRequested(ctx, id)
	if err != nil || !requested {
		t.Fatalf("StopRequested = %v, %v", requested, err)
	}
}

func TestTriggersCRUD(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	t.Chdir(t.TempDir())
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	body := `{"triggers":[{"name":"on-go","glob":"**/*.go","prompt":"review"}]}`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/triggers", strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put triggers status = %d", resp.StatusCode)
	}
	got := getJSON(t, ts.URL+"/api/v1/triggers")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("triggers = %+v", got)
	}

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/triggers/on-go", nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", delResp.StatusCode)
	}
	after := getJSON(t, ts.URL+"/api/v1/triggers")
	if items, _ := after["items"].([]any); len(items) != 0 {
		t.Fatalf("triggers after delete = %+v", items)
	}

	bad, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/triggers", strings.NewReader(`{"triggers":[{"name":"","glob":"","prompt":""}]}`))
	badResp, err := http.DefaultClient.Do(bad)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid triggers status = %d, want 400", badResp.StatusCode)
	}
	badGlob, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/triggers", strings.NewReader(`{"triggers":[{"name":"bad-glob","glob":"../outside/*.go","prompt":"review"}]}`))
	badGlobResp, err := http.DefaultClient.Do(badGlob)
	if err != nil {
		t.Fatal(err)
	}
	badGlobResp.Body.Close()
	if badGlobResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid glob status = %d, want 400", badGlobResp.StatusCode)
	}
	afterBadGlob := getJSON(t, ts.URL+"/api/v1/triggers")
	if items, _ := afterBadGlob["items"].([]any); len(items) != 0 {
		t.Fatalf("invalid glob changed saved triggers = %+v", afterBadGlob)
	}
}

func TestTrashAndRestore(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "gone", "/tmp", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetTrashed(ctx, id); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/trash")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("trash = %+v", got)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/trash/"+id+"/restore", "")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restore status = %d", resp.StatusCode)
	}
	after := getJSON(t, ts.URL+"/api/v1/trash")
	if items, _ := after["items"].([]any); len(items) != 0 {
		t.Fatalf("trash after restore = %+v", items)
	}
}

func TestArchivedSessionsEndpointSeparatesTrash(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	archivedID, err := s.st.CreateSession(ctx, "archived", "/archived", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetArchived(ctx, archivedID, true); err != nil {
		t.Fatal(err)
	}
	trashedID, err := s.st.CreateSession(ctx, "trashed archived", "/trashed", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetArchived(ctx, trashedID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetTrashed(ctx, trashedID); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/sessions/archived")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("archived endpoint status = %d", resp.StatusCode)
	}
	var body struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != archivedID {
		t.Fatalf("archived items = %+v, want only %q", body.Items, archivedID)
	}
}

func TestPurgeEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	purge := func(body, key string) int {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/purge", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	// Missing confirmation is rejected.
	if code := purge(`{"older_than_days":1}`, "purge-unconfirmed"); code != http.StatusBadRequest {
		t.Fatalf("unconfirmed purge status = %d, want 400", code)
	}
	if code := purge(`{"older_than_days":1,"confirm":true}`, "purge-confirmed"); code != http.StatusOK {
		t.Fatalf("purge status = %d", code)
	}
}

func TestTriggersEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/triggers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("triggers status = %d", rec.Code)
	}
}

func TestTrashPurgeRequiresAdminAndConfirm(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	if err := s.st.SeedAPIToken(context.Background(), "writer", "write", hashToken("write-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	do := func(token, body string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/trash/purge", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", token+"-"+body)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	// A write-scoped token cannot purge the trash.
	if code := do("write-token", `{"confirm":true}`); code != http.StatusForbidden {
		t.Fatalf("purge as writer = %d, want 403", code)
	}
	// The admin token still needs an explicit confirmation.
	if code := do("root-token", `{}`); code != http.StatusBadRequest {
		t.Fatalf("purge without confirm = %d, want 400", code)
	}
	if code := do("root-token", `{"confirm":true}`); code != http.StatusOK {
		t.Fatalf("confirmed purge = %d, want 200", code)
	}
}

func TestQueueEnqueueAcceptsPrompt(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "queued", "/", "model")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(key string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/queue", strings.NewReader(`{"sessionID":"`+sessionID+`","prompt":"next","mode":"plan"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	missing := post("")
	defer missing.Body.Close()
	if missing.StatusCode != http.StatusBadRequest {
		t.Fatalf("status without Idempotency-Key = %d, want 400", missing.StatusCode)
	}
	resp := post("k1")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}
	var out struct {
		JobID string `json:"jobID"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.JobID == "" {
		t.Fatal("jobID is empty")
	}
	jobs, err := s.ledger.ListJobs(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, job := range jobs {
		if job.ID == out.JobID && job.SessionID == sessionID && job.Prompt == "next" {
			found = true
		}
	}
	if !found {
		t.Fatalf("job %s not found in ledger: %+v", out.JobID, jobs)
	}
}

func TestQueueDrainSkipsBusySession(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	if _, err := s.ledger.EnqueueJob(ctx, "ses_busy", "held", "plan", ""); err != nil {
		t.Fatal(err)
	}
	s.live.Add("run_live", "ses_busy", func() {})
	defer s.live.Remove("run_live")
	n, err := runQueuedJobs(ctx, s.st, s.ledger, s.live, s.agents, s.sem)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("ran %d jobs, want 0 while the session is busy", n)
	}
	jobs, err := s.ledger.ListJobs(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Status != run.JobQueued {
		t.Fatalf("jobs = %+v, want one still queued", jobs)
	}
}
