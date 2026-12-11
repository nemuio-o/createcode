package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRunAuditsEndpointReturnsOnlySelectedRedactedEvidence(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "audit session", t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	otherSession, err := s.st.CreateSession(ctx, "other session", t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"run_id":"run_sensitive","goal":"secret-goal","passed":true,"checks":[{"name":"unit\n tests","command":["secret-command"],"exit_code":0,"expected_exit":0,"passed":true,"stdout":"secret-output","duration_ms":42}]}`
	if _, err := s.st.AppendEvent(ctx, sessionID, "audit", payload); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.AppendEvent(ctx, otherSession, "audit", payload); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.AppendEvent(ctx, sessionID, "tool", `{"name":"not an audit"}`); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/run-audits?session="+sessionID, nil)
	s.handleRunAudits(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var response runAuditResultsResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Truncated || len(response.Items) != 1 {
		t.Fatalf("response = %+v", response)
	}
	item := response.Items[0]
	if item.Session != sessionID || !item.Passed || !item.EvidenceAvailable || len(item.Checks) != 1 || item.Checks[0].Name != "unit tests" {
		t.Fatalf("audit summary = %+v", item)
	}
	for _, secret := range []string{"secret-command", "secret-output", "secret-goal", "run_sensitive"} {
		if strings.Contains(recorder.Body.String(), secret) {
			t.Fatalf("response leaked %q: %s", secret, recorder.Body.String())
		}
	}
}

func TestRunAuditsRouteRequiresBearerAuthWhenTokenConfigured(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "read-token"
	sessionID, err := s.st.CreateSession(context.Background(), "audit session", t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s.handler())
	defer server.Close()

	request, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/run-audits?session="+sessionID, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want %d", response.StatusCode, http.StatusUnauthorized)
	}

	request, err = http.NewRequest(http.MethodGet, server.URL+"/api/v1/run-audits?session="+sessionID, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer read-token")
	response, err = server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("authenticated status = %d, want %d", response.StatusCode, http.StatusOK)
	}
}

func TestRunAuditsUsesSessionTypePartialIndex(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	rows, err := s.st.DB().Query(`EXPLAIN QUERY PLAN SELECT id, payload, ts FROM events WHERE session = ? AND type = 'audit' ORDER BY id DESC LIMIT ?`, "selected", maxRunAuditEvents+1)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var usesAuditIndex bool
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		usesAuditIndex = usesAuditIndex || strings.Contains(detail, "events_audit_session_id")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !usesAuditIndex {
		t.Fatal("latest session audit query does not use the partial audit index")
	}
}

func TestValidRunAuditPayloadRejectsContradictionsAndOversizedChecks(t *testing.T) {
	if validRunAuditPayload(runAuditEventPayload{Passed: true, Checks: []runAuditCheckData{{Name: "failing check", Passed: false}}}) {
		t.Fatal("aggregate success contradicting a failed check was accepted")
	}
	checks := make([]runAuditCheckData, maxRunAuditChecks+1)
	for index := range checks {
		checks[index] = runAuditCheckData{Name: "check", Passed: true}
	}
	if validRunAuditPayload(runAuditEventPayload{Passed: true, Checks: checks}) {
		t.Fatal("audit with more than the per-event check limit was accepted")
	}
}

func TestRunAuditsEndpointRequiresExistingSessionAndBoundsResults(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "audit session", t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.AppendEvent(ctx, sessionID, "audit", strings.Repeat("x", maxRunAuditPayloadBytes+1)); err != nil {
		t.Fatal(err)
	}
	invalidAggregate, err := json.Marshal(runAuditEventPayload{
		Passed: true, Checks: []runAuditCheckData{{Name: "failed check", Passed: false}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.AppendEvent(ctx, sessionID, "audit", string(invalidAggregate)); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 3; index++ {
		payload, err := json.Marshal(runAuditEventPayload{
			Passed: true,
			Checks: []runAuditCheckData{{Name: "check", Passed: true}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.st.AppendEvent(ctx, sessionID, "audit", string(payload)); err != nil {
			t.Fatal(err)
		}
	}
	missing := httptest.NewRecorder()
	s.handleRunAudits(missing, httptest.NewRequest(http.MethodGet, "/api/v1/run-audits", nil))
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing session status = %d", missing.Code)
	}
	unknown := httptest.NewRecorder()
	s.handleRunAudits(unknown, httptest.NewRequest(http.MethodGet, "/api/v1/run-audits?session=missing", nil))
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown session status = %d", unknown.Code)
	}

	recorder := httptest.NewRecorder()
	s.handleRunAudits(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/run-audits?session="+sessionID+"&limit=2", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var response runAuditResultsResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Truncated || len(response.Items) != 2 || !response.Items[0].EvidenceAvailable || !response.Items[1].EvidenceAvailable {
		t.Fatalf("bounded results = %+v", response)
	}
	if response.Items[0].Ts <= 0 || !response.Items[0].EvidenceAvailable {
		t.Fatalf("newest evidence was not returned: %+v", response.Items[0])
	}
	full := httptest.NewRecorder()
	s.handleRunAudits(full, httptest.NewRequest(http.MethodGet, "/api/v1/run-audits?session="+sessionID+"&limit=10", nil))
	if full.Code != http.StatusOK {
		t.Fatalf("full status = %d, body = %s", full.Code, full.Body.String())
	}
	var fullResponse runAuditResultsResponse
	if err := json.Unmarshal(full.Body.Bytes(), &fullResponse); err != nil {
		t.Fatal(err)
	}
	if fullResponse.Truncated || len(fullResponse.Items) != 5 || fullResponse.Items[3].EvidenceAvailable || fullResponse.Items[4].EvidenceAvailable || len(full.Body.Bytes()) > 4000 {
		t.Fatalf("oversized evidence was not safely omitted: len=%d response=%+v", full.Body.Len(), fullResponse)
	}
}
