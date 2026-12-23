package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestTemporaryWorkspaceAPIsRequireSessionAndSubjectOwnership(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "server-admin-token"
	if err := s.st.SeedAPIToken(t.Context(), "owner", "read write approve", hashToken("owner-token")); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SeedAPIToken(t.Context(), "other", "read write approve", hashToken("other-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	requestWithKey := func(method, path, token string, body []byte, key string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if method == http.MethodPost {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	request := func(method, path, token string, body []byte) *http.Response {
		return requestWithKey(method, path, token, body, fmt.Sprintf("probe-%d", time.Now().UnixNano()))
	}
	createBody := []byte(`{"title":"owner","model":"model","workspaceType":"temporary"}`)
	created := request(http.MethodPost, "/api/v1/sessions", "owner-token", createBody)
	if created.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(created.Body)
		created.Body.Close()
		t.Fatalf("temporary session creation = %d: %s", created.StatusCode, body)
	}
	var owner struct{ ID, CWD string }
	if err := json.NewDecoder(created.Body).Decode(&owner); err != nil {
		t.Fatal(err)
	}
	created.Body.Close()
	if err := s.st.CreateApproval(t.Context(), session.Approval{ID: "private-temporary-approval", Session: owner.ID, Tool: "bash", Args: "private-approval-marker"}); err != nil {
		t.Fatal(err)
	}
	approvalList := request(http.MethodGet, "/api/v1/approvals", "other-token", nil)
	approvalListBody, _ := io.ReadAll(approvalList.Body)
	approvalList.Body.Close()
	if strings.Contains(string(approvalListBody), "private-temporary-approval") || strings.Contains(string(approvalListBody), "private-approval-marker") {
		t.Error("other subject approval list contains a private temporary-session approval")
	}
	foreignApproval := request(http.MethodGet, "/api/v1/approvals/private-temporary-approval", "other-token", nil)
	foreignApproval.Body.Close()
	if foreignApproval.StatusCode != http.StatusNotFound {
		t.Errorf("other subject approval read = %d, want 404", foreignApproval.StatusCode)
	}
	foreignApprovalDecision := request(http.MethodPost, "/api/v1/approvals/private-temporary-approval/deny", "other-token", []byte(`{}`))
	foreignApprovalDecision.Body.Close()
	if foreignApprovalDecision.StatusCode != http.StatusNotFound {
		t.Errorf("other subject approval decision = %d, want 404", foreignApprovalDecision.StatusCode)
	}
	approvalAfterDeniedDecision, err := s.st.GetApproval(t.Context(), "private-temporary-approval")
	if err != nil || approvalAfterDeniedDecision == nil || approvalAfterDeniedDecision.Status != session.ApprovalPending {
		t.Errorf("other subject changed temporary approval: approval=%v err=%v", approvalAfterDeniedDecision, err)
	}
	if err := s.st.CreateApproval(t.Context(), session.Approval{ID: "private-temporary-approval-replay", Session: owner.ID, Tool: "bash", Args: "private-replay-marker"}); err != nil {
		t.Fatal(err)
	}
	approvalReplayPath := "/api/v1/approvals/private-temporary-approval-replay/deny"
	ownerApprovalDecision := requestWithKey(http.MethodPost, approvalReplayPath, "owner-token", []byte(`{}`), "private-approval-replay")
	ownerApprovalDecision.Body.Close()
	foreignApprovalReplay := requestWithKey(http.MethodPost, approvalReplayPath, "other-token", []byte(`{}`), "private-approval-replay")
	foreignApprovalReplay.Body.Close()
	if foreignApprovalReplay.StatusCode != http.StatusNotFound {
		t.Errorf("other subject cached approval decision replay = %d, want 404", foreignApprovalReplay.StatusCode)
	}
	t.Run("terminal ownership", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("terminal ownership fixture requires Windows ConPTY")
		}
		terminalState, err := s.terminals.Create(t.Context(), owner.CWD, owner.ID, 100, 30)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.terminals.Stop(terminalState.ID) })
		for _, path := range []string{"/api/v1/terminals", "/api/v1/terminals?cwd=" + url.QueryEscape(owner.CWD) + "&session=" + url.QueryEscape(owner.ID)} {
			terminalList := request(http.MethodGet, path, "other-token", nil)
			terminalListBody, _ := io.ReadAll(terminalList.Body)
			terminalList.Body.Close()
			if terminalList.StatusCode != http.StatusOK || strings.Contains(string(terminalListBody), terminalState.ID) {
				t.Errorf("other subject terminal list %s = %d, bodyContainsID=%t; want filtered 200", path, terminalList.StatusCode, strings.Contains(string(terminalListBody), terminalState.ID))
			}
		}
		for _, path := range []string{
			"/api/v1/terminals/" + terminalState.ID,
			"/api/v1/terminals/" + terminalState.ID + "/input-status/foreign-probe",
		} {
			resp := request(http.MethodGet, path, "other-token", nil)
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("other subject terminal read %s = %d, want 404", path, resp.StatusCode)
			}
		}
		for _, methodPath := range []struct {
			method string
			path   string
			body   []byte
		}{
			{http.MethodPost, "/api/v1/terminals/" + terminalState.ID + "/input", []byte(`{"text":""}`)},
			{http.MethodPost, "/api/v1/terminals/" + terminalState.ID + "/resize", []byte(`{"cols":120,"rows":40}`)},
			{http.MethodDelete, "/api/v1/terminals/" + terminalState.ID, nil},
		} {
			resp := request(methodPath.method, methodPath.path, "other-token", methodPath.body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("other subject terminal mutation %s = %d, want 404", methodPath.path, resp.StatusCode)
			}
		}
	})
	ownerMessage := requestWithKey(http.MethodPost, "/api/v1/sessions/"+owner.ID+"/messages", "owner-token", []byte(`{"messages":[{"role":"user","content":"temporary-private-marker"}]}`), "owner-message")
	if ownerMessage.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(ownerMessage.Body)
		ownerMessage.Body.Close()
		t.Fatalf("owner message append = %d: %s", ownerMessage.StatusCode, body)
	}
	ownerMessage.Body.Close()
	foreignSearch := request(http.MethodGet, "/api/v1/search?q=temporary-private-marker", "other-token", nil)
	foreignSearchBody, _ := io.ReadAll(foreignSearch.Body)
	foreignSearch.Body.Close()
	var foreignSearchResult struct {
		Items      []json.RawMessage `json:"items"`
		HasMore    bool              `json:"hasMore"`
		NextCursor string            `json:"nextCursor"`
	}
	if foreignSearch.StatusCode != http.StatusOK || json.Unmarshal(foreignSearchBody, &foreignSearchResult) != nil || foreignSearchResult.Items == nil || len(foreignSearchResult.Items) != 0 || foreignSearchResult.HasMore || foreignSearchResult.NextCursor != "" {
		t.Errorf("other subject search = %d, items=%d hasMore=%t cursorPresent=%t; want an empty page", foreignSearch.StatusCode, len(foreignSearchResult.Items), foreignSearchResult.HasMore, foreignSearchResult.NextCursor != "")
	}
	if strings.Contains(string(foreignSearchBody), "temporary-private-marker") || strings.Contains(string(foreignSearchBody), owner.ID) {
		t.Error("other subject search contains a private temporary-session message")
	}
	ownerMessagePage := requestWithKey(http.MethodPost, "/api/v1/sessions/"+owner.ID+"/messages", "owner-token", []byte(`{"messages":[{"role":"user","content":"temporary-private-marker second-page"}]}`), "owner-message-page")
	if ownerMessagePage.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(ownerMessagePage.Body)
		ownerMessagePage.Body.Close()
		t.Fatalf("owner second search message append = %d: %s", ownerMessagePage.StatusCode, body)
	}
	ownerMessagePage.Body.Close()
	ownerSearchPage := request(http.MethodGet, "/api/v1/search?q=temporary-private-marker&types=message&sort=oldest&limit=1", "owner-token", nil)
	var ownerSearchPageResult struct {
		Items      []json.RawMessage `json:"items"`
		HasMore    bool              `json:"hasMore"`
		NextCursor string            `json:"nextCursor"`
	}
	if ownerSearchPage.StatusCode != http.StatusOK || json.NewDecoder(ownerSearchPage.Body).Decode(&ownerSearchPageResult) != nil || len(ownerSearchPageResult.Items) != 1 || !ownerSearchPageResult.HasMore || ownerSearchPageResult.NextCursor == "" {
		ownerSearchPage.Body.Close()
		t.Fatalf("owner paged search = %d, items=%d hasMore=%t cursorPresent=%t; want a cursor", ownerSearchPage.StatusCode, len(ownerSearchPageResult.Items), ownerSearchPageResult.HasMore, ownerSearchPageResult.NextCursor != "")
	}
	ownerSearchPage.Body.Close()
	ownerCursorPath := "/api/v1/search?q=temporary-private-marker&types=message&sort=oldest&limit=1&cursor=" + url.QueryEscape(ownerSearchPageResult.NextCursor)
	ownerCursor := request(http.MethodGet, ownerCursorPath, "owner-token", nil)
	var ownerCursorResult struct {
		Items []struct {
			SessionID string `json:"sessionId"`
			Snippet   string `json:"snippet"`
		} `json:"items"`
		HasMore bool `json:"hasMore"`
	}
	if ownerCursor.StatusCode != http.StatusOK || json.NewDecoder(ownerCursor.Body).Decode(&ownerCursorResult) != nil || len(ownerCursorResult.Items) != 1 || ownerCursorResult.Items[0].SessionID != owner.ID || !strings.Contains(ownerCursorResult.Items[0].Snippet, "second-page") || ownerCursorResult.HasMore {
		ownerCursor.Body.Close()
		t.Fatalf("owner reused search cursor = %d, items=%+v hasMore=%t; want its second message", ownerCursor.StatusCode, ownerCursorResult.Items, ownerCursorResult.HasMore)
	}
	ownerCursor.Body.Close()
	foreignCursorPath := "/api/v1/search?q=temporary-private-marker&types=message&sort=oldest&limit=1&cursor=" + url.QueryEscape(ownerSearchPageResult.NextCursor)
	foreignCursor := request(http.MethodGet, foreignCursorPath, "other-token", nil)
	foreignCursorBody, _ := io.ReadAll(foreignCursor.Body)
	foreignCursor.Body.Close()
	if foreignCursor.StatusCode != http.StatusBadRequest || strings.Contains(string(foreignCursorBody), "temporary-private-marker") || strings.Contains(string(foreignCursorBody), owner.ID) {
		t.Errorf("foreign subject reused search cursor = %d, bodyContainsPrivate=%t; want denied without private data", foreignCursor.StatusCode, strings.Contains(string(foreignCursorBody), "temporary-private-marker") || strings.Contains(string(foreignCursorBody), owner.ID))
	}
	ownerSearch := request(http.MethodGet, "/api/v1/search?q=temporary-private-marker", "owner-token", nil)
	ownerSearchBody, _ := io.ReadAll(ownerSearch.Body)
	ownerSearch.Body.Close()
	if ownerSearch.StatusCode != http.StatusOK || !strings.Contains(string(ownerSearchBody), "temporary-private-marker") {
		t.Errorf("owner search = %d and bodyContainsPrivate=%t, want authorized result", ownerSearch.StatusCode, strings.Contains(string(ownerSearchBody), "temporary-private-marker"))
	}
	foreignScopedSearch := request(http.MethodGet, "/api/v1/search?q=temporary-private-marker&session="+url.QueryEscape(owner.ID), "other-token", nil)
	foreignScopedSearchBody, _ := io.ReadAll(foreignScopedSearch.Body)
	foreignScopedSearch.Body.Close()
	if strings.Contains(string(foreignScopedSearchBody), "temporary-private-marker") || strings.Contains(string(foreignScopedSearchBody), owner.ID) {
		t.Error("other subject session-scoped search contains a private temporary-session result")
	}
	attachmentPath := filepath.Join(owner.CWD, "private-attachment.txt")
	if err := os.WriteFile(attachmentPath, []byte("temporary-attachment-marker"), 0o600); err != nil {
		t.Fatal(err)
	}
	attachmentBody := []byte(fmt.Sprintf(`{"cwd":%q,"paths":["private-attachment.txt"],"prompt":"inspect"}`, owner.CWD))
	foreignAttachment := request(http.MethodPost, "/api/v1/attachments/render", "other-token", attachmentBody)
	foreignAttachmentResult, _ := io.ReadAll(foreignAttachment.Body)
	foreignAttachment.Body.Close()
	if foreignAttachment.StatusCode < http.StatusBadRequest || strings.Contains(string(foreignAttachmentResult), "temporary-attachment-marker") {
		t.Errorf("other subject attachment render = %d and bodyContainsPrivate=%t, want denied", foreignAttachment.StatusCode, strings.Contains(string(foreignAttachmentResult), "temporary-attachment-marker"))
	}
	ownerAttachmentBody := []byte(fmt.Sprintf(`{"cwd":%q,"sessionID":%q,"paths":["private-attachment.txt"],"prompt":"inspect"}`, owner.CWD, owner.ID))
	ownerAttachment := request(http.MethodPost, "/api/v1/attachments/render", "owner-token", ownerAttachmentBody)
	ownerAttachmentResult, _ := io.ReadAll(ownerAttachment.Body)
	ownerAttachment.Body.Close()
	if ownerAttachment.StatusCode != http.StatusOK || !strings.Contains(string(ownerAttachmentResult), "temporary-attachment-marker") {
		t.Errorf("owner attachment render = %d and bodyContainsPrivate=%t, want authorized content", ownerAttachment.StatusCode, strings.Contains(string(ownerAttachmentResult), "temporary-attachment-marker"))
	}
	if err := os.WriteFile(filepath.Join(owner.CWD, "go.mod"), []byte("module temporary-private\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(owner.CWD, "package.json"), []byte(`{"scripts":{"dev":"vite --port 49321"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	privateWorkspaceQuery := url.Values{"cwd": {owner.CWD}, "sessionID": {owner.ID}}
	for _, route := range []string{"/api/v1/setup", "/api/v1/preview"} {
		foreignMetadata := request(http.MethodGet, route+"?"+privateWorkspaceQuery.Encode(), "other-token", nil)
		foreignMetadataBody, _ := io.ReadAll(foreignMetadata.Body)
		foreignMetadata.Body.Close()
		if foreignMetadata.StatusCode != http.StatusForbidden {
			t.Errorf("other subject workspace metadata %s = %d (%s), want 403", route, foreignMetadata.StatusCode, foreignMetadataBody)
		}
		for _, invalidSessionID := range []string{"", "missing-session"} {
			query := url.Values{"cwd": {owner.CWD}}
			if invalidSessionID != "" {
				query.Set("sessionID", invalidSessionID)
			}
			invalidOwner := request(http.MethodGet, route+"?"+query.Encode(), "owner-token", nil)
			invalidOwnerBody, _ := io.ReadAll(invalidOwner.Body)
			invalidOwner.Body.Close()
			if invalidOwner.StatusCode != http.StatusConflict || strings.Contains(string(invalidOwnerBody), owner.CWD) {
				t.Errorf("owner workspace metadata %s with sessionID %q = %d, bodyContainsPath=%t; want denied without workspace data", route, invalidSessionID, invalidOwner.StatusCode, strings.Contains(string(invalidOwnerBody), owner.CWD))
			}
		}
		ownerMetadata := request(http.MethodGet, route+"?"+privateWorkspaceQuery.Encode(), "owner-token", nil)
		ownerMetadataBody, _ := io.ReadAll(ownerMetadata.Body)
		ownerMetadata.Body.Close()
		if ownerMetadata.StatusCode != http.StatusOK {
			t.Errorf("owner workspace metadata %s = %d, want 200", route, ownerMetadata.StatusCode)
			continue
		}
		if route == "/api/v1/setup" {
			var result struct {
				Items []struct {
					Name string `json:"name"`
				} `json:"items"`
			}
			if err := json.Unmarshal(ownerMetadataBody, &result); err != nil || len(result.Items) != 2 || result.Items[0].Name != "install node dependencies" || result.Items[1].Name != "download go modules" {
				t.Errorf("owner setup metadata = %s, want the node and go setup steps", ownerMetadataBody)
			}
		} else {
			var result struct {
				Detected bool   `json:"detected"`
				URL      string `json:"url"`
			}
			if err := json.Unmarshal(ownerMetadataBody, &result); err != nil || !result.Detected || !strings.Contains(result.URL, ":49321") {
				t.Errorf("owner preview metadata = %s, want detected URL on port 49321", ownerMetadataBody)
			}
		}
	}
	runID, err := s.ledger.AdmitRun(t.Context(), owner.ID, "temporary-run-marker", "plan", owner.CWD, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/v1/runs",
		"/api/v1/runs/" + runID,
		"/api/v1/runs/" + runID + "/detail",
		"/api/v1/runs/" + runID + "/intents",
		"/api/v1/audit?run=" + url.QueryEscape(runID),
		"/api/v1/audit?session=" + url.QueryEscape(owner.ID),
		"/api/v1/logs?session=" + url.QueryEscape(owner.ID),
	} {
		resp := request(http.MethodGet, path, "other-token", nil)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if path == "/api/v1/runs" {
			if strings.Contains(string(body), runID) || strings.Contains(string(body), "temporary-run-marker") {
				t.Errorf("other subject run listing %s contains private temporary-session run", path)
			}
		} else if resp.StatusCode != http.StatusNotFound {
			t.Errorf("other subject run read %s = %d, want 404", path, resp.StatusCode)
		}
	}
	otherLogs := request(http.MethodGet, "/api/v1/logs", "other-token", nil)
	otherLogsBody, _ := io.ReadAll(otherLogs.Body)
	otherLogs.Body.Close()
	if strings.Contains(string(otherLogsBody), runID) || strings.Contains(string(otherLogsBody), "temporary-run-marker") {
		t.Error("unfiltered logs contain a private temporary-session run")
	}
	for _, path := range []string{"/api/v1/runs/" + runID + "/cancel", "/api/v1/runs/" + runID + "/stop", "/api/v1/runs/" + runID + "/resume"} {
		resp := request(http.MethodPost, path, "other-token", []byte(`{}`))
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("other subject run control %s = %d, want 404", path, resp.StatusCode)
		}
	}
	runCancelPath := "/api/v1/runs/" + runID + "/cancel"
	ownerCancel := requestWithKey(http.MethodPost, runCancelPath, "owner-token", []byte(`{}`), "private-run-cancel-replay")
	ownerCancel.Body.Close()
	foreignCancelReplay := requestWithKey(http.MethodPost, runCancelPath, "other-token", []byte(`{}`), "private-run-cancel-replay")
	foreignCancelReplay.Body.Close()
	if foreignCancelReplay.StatusCode != http.StatusNotFound {
		t.Errorf("other subject cached run-cancel replay = %d, want 404", foreignCancelReplay.StatusCode)
	}
	runResumePath := "/api/v1/runs/" + runID + "/resume"
	ownerResumeReplay := requestWithKey(http.MethodPost, runResumePath, "owner-token", []byte(`{}`), "private-run-resume-replay")
	ownerResumeBody, _ := io.ReadAll(ownerResumeReplay.Body)
	ownerResumeReplay.Body.Close()
	if ownerResumeReplay.StatusCode != http.StatusConflict {
		t.Errorf("owner ineligible run-resume status = %d body=%s, want 409", ownerResumeReplay.StatusCode, ownerResumeBody)
	}
	foreignResumeReplay := requestWithKey(http.MethodPost, runResumePath, "other-token", []byte(`{}`), "private-run-resume-replay")
	foreignResumeBody, _ := io.ReadAll(foreignResumeReplay.Body)
	foreignResumeReplay.Body.Close()
	if foreignResumeReplay.StatusCode != http.StatusNotFound {
		t.Errorf("other subject cached run-resume replay = %d body=%s, want 404", foreignResumeReplay.StatusCode, foreignResumeBody)
	}
	if strings.Contains(string(foreignResumeBody), "temporary-run-marker") {
		t.Error("other subject cached run-resume response contains private Run details")
	}
	s.emitSession(owner.ID, "private-test-event", map[string]string{"content": "temporary-event-marker"})
	eventHistory := request(http.MethodGet, "/api/v1/events/history?session="+url.QueryEscape(owner.ID), "other-token", nil)
	eventHistoryBody, _ := io.ReadAll(eventHistory.Body)
	eventHistory.Body.Close()
	if eventHistory.StatusCode != http.StatusNotFound {
		t.Errorf("other subject event-history read = %d, want 404", eventHistory.StatusCode)
	}
	if strings.Contains(string(eventHistoryBody), "temporary-event-marker") {
		t.Error("other subject event-history response contains a private temporary-session event")
	}
	allEventHistory := request(http.MethodGet, "/api/v1/events/history", "other-token", nil)
	allEventHistoryBody, _ := io.ReadAll(allEventHistory.Body)
	allEventHistory.Body.Close()
	if strings.Contains(string(allEventHistoryBody), "temporary-event-marker") {
		t.Error("unfiltered event-history response contains a private temporary-session event")
	}
	streamContext, cancelStream := context.WithCancel(context.Background())
	streamRequest, err := http.NewRequestWithContext(streamContext, http.MethodGet, ts.URL+"/api/v1/events?session="+url.QueryEscape(owner.ID), nil)
	if err != nil {
		t.Fatal(err)
	}
	streamRequest.Header.Set("Authorization", "Bearer other-token")
	streamResponse, err := ts.Client().Do(streamRequest)
	if err != nil {
		cancelStream()
		t.Fatal(err)
	}
	cancelStream()
	streamResponse.Body.Close()
	if streamResponse.StatusCode != http.StatusNotFound {
		t.Errorf("other subject SSE subscription = %d, want 404", streamResponse.StatusCode)
	}
	globalStreamContext, cancelGlobalStream := context.WithTimeout(context.Background(), 100*time.Millisecond)
	globalStreamRequest, err := http.NewRequestWithContext(globalStreamContext, http.MethodGet, ts.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	globalStreamRequest.Header.Set("Authorization", "Bearer other-token")
	globalStreamResponse, err := ts.Client().Do(globalStreamRequest)
	if err != nil {
		cancelGlobalStream()
		t.Fatal(err)
	}
	globalStreamBody, _ := io.ReadAll(globalStreamResponse.Body)
	globalStreamResponse.Body.Close()
	cancelGlobalStream()
	if strings.Contains(string(globalStreamBody), "temporary-event-marker") {
		t.Error("unfiltered SSE stream contains a private temporary-session event")
	}
	sharedSessionID, err := s.st.CreateSession(t.Context(), "shared session", "", "model")
	if err != nil {
		t.Fatal(err)
	}
	sharedRunID, err := s.ledger.AdmitRun(t.Context(), sharedSessionID, "shared-run-marker", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	privateJobID, err := s.ledger.EnqueueJob(t.Context(), owner.ID, "temporary-job-marker", "plan", owner.CWD)
	if err != nil {
		t.Fatal(err)
	}
	sharedJobID, err := s.ledger.EnqueueJob(t.Context(), sharedSessionID, "shared-job-marker", "plan", "")
	if err != nil {
		t.Fatal(err)
	}
	otherLogs = request(http.MethodGet, "/api/v1/logs", "other-token", nil)
	otherLogsBody, _ = io.ReadAll(otherLogs.Body)
	otherLogs.Body.Close()
	if strings.Contains(string(otherLogsBody), privateJobID) || strings.Contains(string(otherLogsBody), "temporary-job-marker") || !strings.Contains(string(otherLogsBody), sharedJobID) {
		t.Error("unfiltered logs did not preserve shared work while isolating temporary-session jobs")
	}
	sharedRuns := request(http.MethodGet, "/api/v1/runs", "other-token", nil)
	sharedRunsBody, _ := io.ReadAll(sharedRuns.Body)
	sharedRuns.Body.Close()
	if !strings.Contains(string(sharedRunsBody), sharedRunID) || strings.Contains(string(sharedRunsBody), runID) {
		t.Error("other subject run listing did not preserve shared runs while isolating temporary-session runs")
	}
	for _, path := range []string{"/api/v1/jobs", "/api/v1/queue"} {
		jobList := request(http.MethodGet, path, "other-token", nil)
		jobListBody, _ := io.ReadAll(jobList.Body)
		jobList.Body.Close()
		if strings.Contains(string(jobListBody), privateJobID) || !strings.Contains(string(jobListBody), sharedJobID) || strings.Contains(string(jobListBody), "temporary-job-marker") {
			t.Errorf("other subject job listing %s did not isolate temporary-session work while preserving shared work", path)
		}
	}
	foreignJobCancel := request(http.MethodPost, "/api/v1/queue/"+privateJobID+"/cancel", "other-token", []byte(`{}`))
	foreignJobCancel.Body.Close()
	if foreignJobCancel.StatusCode != http.StatusNotFound {
		t.Errorf("other subject queued-job cancellation = %d, want 404", foreignJobCancel.StatusCode)
	}
	foreignQueueRun := request(http.MethodPost, "/api/v1/queue/run", "other-token", []byte(`{}`))
	foreignQueueRun.Body.Close()
	if foreignQueueRun.StatusCode != http.StatusForbidden {
		t.Errorf("non-admin global queue execution = %d, want 403", foreignQueueRun.StatusCode)
	}
	privateJob, err := s.ledger.GetRun(t.Context(), privateJobID)
	if err != nil || privateJob == nil || privateJob.Status != run.StatusPending {
		t.Errorf("unauthorized global queue execution changed private job state: run=%v err=%v", privateJob, err)
	}
	ownerList := request(http.MethodGet, "/api/v1/sessions", "owner-token", nil)
	ownerListBody, _ := io.ReadAll(ownerList.Body)
	ownerList.Body.Close()
	if !strings.Contains(string(ownerListBody), owner.ID) {
		t.Error("owner session listing omitted its temporary session")
	}
	otherList := request(http.MethodGet, "/api/v1/sessions", "other-token", nil)
	otherListBody, _ := io.ReadAll(otherList.Body)
	otherList.Body.Close()
	if strings.Contains(string(otherListBody), owner.ID) || !strings.Contains(string(otherListBody), sharedSessionID) {
		t.Error("subject session listing did not isolate temporary sessions while preserving shared sessions")
	}
	for _, path := range []string{
		"/api/v1/sessions",
		"/api/v1/sessions/" + owner.ID,
		"/api/v1/sessions/" + owner.ID + "/messages",
		"/api/v1/sessions/" + owner.ID + "/export",
		"/api/v1/session?id=" + url.QueryEscape(owner.ID),
	} {
		resp := request(http.MethodGet, path, "other-token", nil)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound && strings.Contains(string(body), owner.ID) {
			t.Errorf("other subject session read %s leaked owner session: status=%d bodyContainsID=true", path, resp.StatusCode)
		}
		if path == "/api/v1/sessions" {
			if strings.Contains(string(body), owner.ID) || strings.Contains(string(body), "temporary-private-marker") {
				t.Errorf("other subject session listing %s contains private temporary session data", path)
			}
		} else if resp.StatusCode != http.StatusNotFound {
			t.Errorf("other subject session read %s = %d, want 404", path, resp.StatusCode)
		}
	}
	if err := s.st.SetArchived(t.Context(), owner.ID, true); err != nil {
		t.Fatal(err)
	}
	archived := request(http.MethodGet, "/api/v1/sessions/archived", "other-token", nil)
	archivedBody, _ := io.ReadAll(archived.Body)
	archived.Body.Close()
	if strings.Contains(string(archivedBody), owner.ID) {
		t.Error("other subject archived-session listing contains private temporary session")
	}
	if err := s.st.SetArchived(t.Context(), owner.ID, false); err != nil {
		t.Fatal(err)
	}
	// SetTrashed refuses a running session, and this one still has a run.
	if _, err := s.st.DB().Exec(`INSERT INTO trashed_sessions(session_id,trashed_at) VALUES(?,1)`, owner.ID); err != nil {
		t.Fatal(err)
	}
	trash := request(http.MethodGet, "/api/v1/trash", "other-token", nil)
	trashBody, _ := io.ReadAll(trash.Body)
	trash.Body.Close()
	if strings.Contains(string(trashBody), owner.ID) {
		t.Error("other subject trash listing contains private temporary session")
	}
	if _, err := s.st.Untrash(t.Context(), owner.ID); err != nil {
		t.Fatal(err)
	}
	sharedKey := "same-key-different-subject"
	firstReplay := requestWithKey(http.MethodPost, "/api/v1/sessions", "owner-token", createBody, sharedKey)
	firstReplay.Body.Close()
	secondReplay := requestWithKey(http.MethodPost, "/api/v1/sessions", "other-token", createBody, sharedKey)
	if secondReplay.StatusCode != http.StatusForbidden {
		t.Errorf("temporary-session replay from another subject = %d, want 403", secondReplay.StatusCode)
	}
	secondReplay.Body.Close()
	if err := os.WriteFile(filepath.Join(owner.CWD, "marker.txt"), []byte("isolated-marker"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = owner.CWD
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@example.invalid")
	runGit("config", "user.name", "Workspace test")
	if err := os.WriteFile(filepath.Join(owner.CWD, "tracked.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "tracked.txt")
	runGit("commit", "-m", "base")
	if err := os.WriteFile(filepath.Join(owner.CWD, "tracked.txt"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	query := func(sessionID string) string {
		return "cwd=" + url.QueryEscape(owner.CWD) + "&sessionID=" + url.QueryEscape(sessionID)
	}
	paths := []string{
		"/api/v1/fs?" + query(owner.ID) + "&path=marker.txt",
		"/api/v1/fs/tree?" + query(owner.ID),
		"/api/v1/changes?" + query(owner.ID),
		"/api/v1/diff?" + query(owner.ID),
		"/api/v1/git/status?" + query(owner.ID),
		"/api/v1/git/branches?" + query(owner.ID),
		"/api/v1/git/history?" + query(owner.ID),
		"/api/v1/git/branch-admin?" + query(owner.ID),
		"/api/v1/git/show?" + query(owner.ID) + "&revision=HEAD&path=tracked.txt",
	}
	for _, path := range paths {
		resp := request(http.MethodGet, path, "owner-token", nil)
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("owner request %s = %d: %s", path, resp.StatusCode, body)
		}
		resp.Body.Close()
	}
	for _, path := range paths {
		resp := request(http.MethodGet, path, "other-token", nil)
		if resp.StatusCode != http.StatusForbidden {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Errorf("other subject request %s = %d: %s, want 403", path, resp.StatusCode, body)
			continue
		}
		resp.Body.Close()
	}
	resp := request(http.MethodGet, "/api/v1/fs?"+query("ses_not_owner")+"&path=marker.txt", "owner-token", nil)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("wrong session request = %d, want 409", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(http.MethodGet, "/api/v1/fs?cwd="+url.QueryEscape(owner.CWD)+"&path=marker.txt", "owner-token", nil)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("missing session request = %d, want 409", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(http.MethodPut, "/api/v1/fs?"+query(owner.ID)+"&path=marker.txt", "other-token", []byte("changed"))
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("other subject write = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
	marker, err := os.ReadFile(filepath.Join(owner.CWD, "marker.txt"))
	if err != nil || string(marker) != "isolated-marker" {
		t.Fatalf("unauthorized write changed marker: content-present=%t err=%v", string(marker) == "isolated-marker", err)
	}
	for _, operation := range []struct {
		path string
		body []byte
	}{
		{"/api/v1/prompt", []byte(fmt.Sprintf(`{"sessionID":%q,"cwd":%q,"prompt":"must not run","mode":"ask"}`, owner.ID, owner.CWD))},
		{"/api/v1/terminals", []byte(fmt.Sprintf(`{"sessionID":%q,"cwd":%q,"cols":80,"rows":24}`, owner.ID, owner.CWD))},
	} {
		resp := request(http.MethodPost, operation.path, "other-token", operation.body)
		if resp.StatusCode != http.StatusForbidden {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Errorf("other subject operation %s = %d: %s, want 403", operation.path, resp.StatusCode, body)
			continue
		}
		resp.Body.Close()
	}
	statusResponse := request(http.MethodGet, "/api/v1/git/status?"+query(owner.ID), "owner-token", nil)
	var gitStatus struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(statusResponse.Body).Decode(&gitStatus); err != nil {
		t.Fatal(err)
	}
	statusResponse.Body.Close()
	gitAction, err := json.Marshal(map[string]any{
		"cwd": owner.CWD, "sessionID": owner.ID, "action": "fetch", "expectedState": gitStatus.State, "confirmed": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	firstAction := requestWithKey(http.MethodPost, "/api/v1/git/action", "owner-token", gitAction, "cross-subject-git-replay")
	if firstAction.StatusCode >= http.StatusInternalServerError {
		body, _ := io.ReadAll(firstAction.Body)
		firstAction.Body.Close()
		t.Fatalf("owner git action = %d: %s", firstAction.StatusCode, body)
	}
	firstAction.Body.Close()
	foreignReplay := requestWithKey(http.MethodPost, "/api/v1/git/action", "other-token", gitAction, "cross-subject-git-replay")
	if foreignReplay.StatusCode != http.StatusForbidden {
		body, _ := io.ReadAll(foreignReplay.Body)
		foreignReplay.Body.Close()
		t.Errorf("other subject idempotent Git replay = %d: %s, want 403", foreignReplay.StatusCode, body)
	} else {
		foreignReplay.Body.Close()
	}
	resp = request(http.MethodGet, "/api/v1/fs?cwd="+url.QueryEscape(t.TempDir())+"&path=project.txt", "other-token", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("non-temporary workspace read = %d, want normal file-not-found response", resp.StatusCode)
	}
	resp.Body.Close()
	notificationID, err := s.st.AddNotification(t.Context(), owner.ID, "private", "temporary-notification-marker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.AddError(t.Context(), owner.ID, runID, "temporary-error-marker"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/v1/notifications",
		"/api/v1/notifications?session=" + url.QueryEscape(owner.ID),
		"/api/v1/errors",
		"/api/v1/errors?session=" + url.QueryEscape(owner.ID),
	} {
		response := request(http.MethodGet, path, "other-token", nil)
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if strings.Contains(path, "?session=") && response.StatusCode != http.StatusNotFound {
			t.Errorf("other subject filtered list %s = %d, want 404", path, response.StatusCode)
		}
		if strings.Contains(string(body), "temporary-notification-marker") || strings.Contains(string(body), "temporary-error-marker") {
			t.Errorf("other subject %s contains private temporary-session record", path)
		}
	}
	replayNotificationID, err := s.st.AddNotification(t.Context(), owner.ID, "private", "temporary-notification-replay-marker")
	if err != nil {
		t.Fatal(err)
	}
	replayNotificationPath := "/api/v1/notifications/" + strconv.FormatInt(replayNotificationID, 10) + "/read"
	ownerReadReplay := requestWithKey(http.MethodPost, replayNotificationPath, "owner-token", []byte(`{}`), "private-notification-read-replay")
	ownerReadReplay.Body.Close()
	foreignReadReplay := requestWithKey(http.MethodPost, replayNotificationPath, "other-token", []byte(`{}`), "private-notification-read-replay")
	foreignReadReplay.Body.Close()
	if foreignReadReplay.StatusCode != http.StatusNotFound {
		t.Errorf("other subject cached notification-read replay = %d, want 404", foreignReadReplay.StatusCode)
	}
	for _, path := range []string{
		"/api/v1/notifications/" + strconv.FormatInt(notificationID, 10) + "/read",
		"/api/v1/notifications/" + strconv.FormatInt(notificationID, 10) + "/resolve",
		"/api/v1/notifications/" + strconv.FormatInt(notificationID, 10),
	} {
		method := http.MethodPost
		if strings.HasSuffix(path, "/read") {
			method = http.MethodPost
		} else if strings.HasSuffix(path, "/resolve") {
			method = http.MethodPost
		} else {
			method = http.MethodDelete
		}
		response := request(method, path, "other-token", []byte(`{}`))
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("other subject notification mutation %s = %d, want 404", path, response.StatusCode)
		}
	}
	for _, path := range []string{"/api/v1/notifications/read-all", "/api/v1/reconcile"} {
		response := request(http.MethodPost, path, "other-token", []byte(`{}`))
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Errorf("non-admin global operation %s = %d, want 403", path, response.StatusCode)
		}
	}
	unknownRunID, err := s.ledger.AdmitRun(t.Context(), owner.ID, "temporary-recovery-marker", "plan", owner.CWD, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Finish(t.Context(), unknownRunID, run.StatusInterrupted); err != nil {
		t.Fatal(err)
	}
	recoveryList := request(http.MethodGet, "/api/v1/recovery", "other-token", nil)
	recoveryBody, _ := io.ReadAll(recoveryList.Body)
	recoveryList.Body.Close()
	if strings.Contains(string(recoveryBody), unknownRunID) || strings.Contains(string(recoveryBody), "temporary-recovery-marker") {
		t.Error("other subject recovery list contains a private temporary-session run")
	}
	for _, path := range []string{"/api/v1/recovery", "/api/v1/admin/summary"} {
		method := http.MethodGet
		body := []byte(nil)
		if path == "/api/v1/recovery" {
			method = http.MethodPost
			body = []byte(`{}`)
		}
		response := request(method, path, "other-token", body)
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Errorf("non-admin global recovery operation %s = %d, want 403", path, response.StatusCode)
		}
	}
	scheduledPrompt := []byte(fmt.Sprintf(`{"session":%q,"cwd":%q,"prompt":"private-scheduled-prompt-marker","mode":"plan","run_at":%d}`, owner.ID, owner.CWD, time.Now().Add(time.Hour).UnixMilli()))
	scheduleResponse := requestWithKey(http.MethodPost, "/api/v1/schedules", "owner-token", scheduledPrompt, "owner-schedule-create")
	var scheduled struct {
		ID string `json:"id"`
	}
	if scheduleResponse.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(scheduleResponse.Body)
		scheduleResponse.Body.Close()
		t.Fatalf("owner schedule create = %d: %s", scheduleResponse.StatusCode, body)
	}
	if err := json.NewDecoder(scheduleResponse.Body).Decode(&scheduled); err != nil {
		t.Fatal(err)
	}
	scheduleResponse.Body.Close()
	scheduleStore, err := schedule.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	legacyScheduleID, err := scheduleStore.Add(t.Context(), schedule.Item{
		Cwd: owner.CWD, Prompt: "legacy-private-schedule-marker", Mode: "plan", RunAt: time.Now().Add(time.Hour).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	scheduleList := request(http.MethodGet, "/api/v1/schedules", "other-token", nil)
	scheduleListBody, _ := io.ReadAll(scheduleList.Body)
	scheduleList.Body.Close()
	if strings.Contains(string(scheduleListBody), "private-scheduled-prompt-marker") || strings.Contains(string(scheduleListBody), "legacy-private-schedule-marker") || strings.Contains(string(scheduleListBody), scheduled.ID) || strings.Contains(string(scheduleListBody), legacyScheduleID) {
		t.Error("other subject schedule listing contains a private temporary-session prompt")
	}
	foreignCreate := requestWithKey(http.MethodPost, "/api/v1/schedules", "other-token", scheduledPrompt, "foreign-schedule-create")
	foreignCreate.Body.Close()
	if foreignCreate.StatusCode != http.StatusNotFound {
		t.Errorf("other subject schedule create = %d, want 404", foreignCreate.StatusCode)
	}
	foreignCreateReplay := requestWithKey(http.MethodPost, "/api/v1/schedules", "other-token", scheduledPrompt, "owner-schedule-create")
	foreignCreateReplay.Body.Close()
	if foreignCreateReplay.StatusCode != http.StatusNotFound {
		t.Errorf("other subject cached schedule create replay = %d, want 404", foreignCreateReplay.StatusCode)
	}
	for _, path := range []string{"/api/v1/schedules/" + scheduled.ID, "/api/v1/schedules/" + legacyScheduleID} {
		response := request(http.MethodGet, path, "other-token", nil)
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("other subject schedule read %s = %d, want 404", path, response.StatusCode)
		}
	}
	triggerPath := "/api/v1/schedules/" + scheduled.ID + "/trigger"
	ownerTrigger := requestWithKey(http.MethodPost, triggerPath, "owner-token", []byte(`{}`), "owner-schedule-trigger")
	ownerTrigger.Body.Close()
	if ownerTrigger.StatusCode != http.StatusCreated {
		t.Errorf("owner schedule trigger = %d, want 201", ownerTrigger.StatusCode)
	}
	foreignTriggerReplay := requestWithKey(http.MethodPost, triggerPath, "other-token", []byte(`{}`), "owner-schedule-trigger")
	foreignTriggerReplay.Body.Close()
	if foreignTriggerReplay.StatusCode != http.StatusNotFound {
		t.Errorf("other subject cached schedule-trigger replay = %d, want 404", foreignTriggerReplay.StatusCode)
	}
	jobs, err := s.ledger.ListJobs(t.Context(), run.JobQueued)
	if err != nil {
		t.Fatal(err)
	}
	queuedPromptCount := 0
	for _, job := range jobs {
		if job.Prompt == "private-scheduled-prompt-marker" {
			queuedPromptCount++
		}
	}
	if queuedPromptCount != 1 {
		t.Errorf("owner schedule trigger queued %d jobs, want one", queuedPromptCount)
	}
	for _, path := range []string{triggerPath, "/api/v1/schedules/" + scheduled.ID + "/cancel", "/api/v1/schedules/" + legacyScheduleID + "/trigger", "/api/v1/schedules/" + legacyScheduleID + "/cancel"} {
		response := request(http.MethodPost, path, "other-token", []byte(`{}`))
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("other subject schedule mutation %s = %d, want 404", path, response.StatusCode)
		}
	}
	checkSchedule := request(http.MethodGet, "/api/v1/schedules/"+scheduled.ID, "owner-token", nil)
	checkSchedule.Body.Close()
	if checkSchedule.StatusCode != http.StatusOK {
		t.Errorf("foreign schedule cancel changed owner record, follow-up read = %d, want 200", checkSchedule.StatusCode)
	}
	cancelPath := "/api/v1/schedules/" + scheduled.ID + "/cancel"
	ownerScheduleCancel := requestWithKey(http.MethodPost, cancelPath, "owner-token", []byte(`{}`), "owner-schedule-cancel-replay")
	ownerScheduleCancel.Body.Close()
	foreignScheduleCancelReplay := requestWithKey(http.MethodPost, cancelPath, "other-token", []byte(`{}`), "owner-schedule-cancel-replay")
	foreignScheduleCancelReplay.Body.Close()
	if foreignScheduleCancelReplay.StatusCode != http.StatusNotFound {
		t.Errorf("other subject cached cancel after deletion = %d, want 404", foreignScheduleCancelReplay.StatusCode)
	}
}
