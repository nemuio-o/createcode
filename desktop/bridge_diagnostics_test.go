package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBridgeDiagnosticsRemainAvailableAndRedactFailedConnection(t *testing.T) {
	const token = "fixture-never-return-this-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/version" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer accepted" {
			w.Header().Set("Content-Type", "application/problem+json")
			http.Error(w, `{"title":"unauthorized","detail":"credential rejected"}`, http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	b := newBridge(server.URL, "")
	handler := b.handler(http.NotFoundHandler())
	set := httptest.NewRequest(http.MethodPut, "/desktop-api/diagnostics", strings.NewReader(`{"enabled":true}`))
	set.Header.Set("Content-Type", "application/json")
	setResponse := httptest.NewRecorder()
	handler.ServeHTTP(setResponse, set)
	if setResponse.Code != http.StatusOK {
		t.Fatalf("enable local diagnostics = %d %s", setResponse.Code, setResponse.Body.String())
	}

	connect := httptest.NewRequest(http.MethodPut, "/desktop-api/connection", strings.NewReader(`{"baseURL":"`+server.URL+`","token":"`+token+`"}`))
	connect.Header.Set("Content-Type", "application/json")
	connectResponse := httptest.NewRecorder()
	handler.ServeHTTP(connectResponse, connect)
	if connectResponse.Code != http.StatusOK || !strings.Contains(connectResponse.Body.String(), `"errorCode":"authentication_required"`) {
		t.Fatalf("failed connection response = %d %s", connectResponse.Code, connectResponse.Body.String())
	}

	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/desktop-api/diagnostics", nil))
	if get.Code != http.StatusOK {
		t.Fatalf("read local diagnostics = %d %s", get.Code, get.Body.String())
	}
	var snapshot bridgeDiagnosticsSnapshot
	if err := json.Unmarshal(get.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if !snapshot.Enabled || len(snapshot.Entries) != 1 {
		t.Fatalf("local diagnostic snapshot = %+v", snapshot)
	}
	entry := snapshot.Entries[0]
	if entry.Source != "desktop" || entry.Method != http.MethodGet || entry.Path != "/api/v1/version" || entry.Status != http.StatusUnauthorized || entry.Message != "authentication_required" {
		t.Fatalf("connection diagnostic = %+v", entry)
	}
	if strings.Contains(get.Body.String(), token) || strings.Contains(get.Body.String(), "credential rejected") || strings.Contains(get.Body.String(), server.URL) {
		t.Fatalf("local diagnostics exposed credential, response body, or server address: %s", get.Body.String())
	}
}

func TestBridgeDiagnosticsBoundAndClearOnEnable(t *testing.T) {
	diag := newBridgeDiagnostics()
	diag.setEnabled(true)
	for i := 0; i < maxBridgeDiagnosticEntries+1; i++ {
		diag.add(bridgeDiagnosticEntry{Path: "/api/v1/status", Message: "server unavailable"})
	}
	snapshot := diag.snapshot()
	if len(snapshot.Entries) != maxBridgeDiagnosticEntries {
		t.Fatalf("entry count = %d, want %d", len(snapshot.Entries), maxBridgeDiagnosticEntries)
	}
	diag.setEnabled(false)
	if got := diag.setEnabled(true); len(got.Entries) != 0 {
		t.Fatalf("re-enabling diagnostics retained stale entries: %d", len(got.Entries))
	}
	if snapshot.Entries[0].Source != "desktop" || snapshot.Entries[0].Kind != "api" {
		t.Fatalf("entry source/kind = %+v", snapshot.Entries[0])
	}
}

func TestBridgeDiagnosticsEmptyEntriesSerializeAsArray(t *testing.T) {
	b := newBridge("", "")
	handler := b.handler(http.NotFoundHandler())
	for _, tc := range []struct {
		method string
		body   string
	}{
		{method: http.MethodGet},
		{method: http.MethodPut, body: `{"enabled":true}`},
	} {
		t.Run(tc.method, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/desktop-api/diagnostics", strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, req)
			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			var snapshot struct {
				Entries []json.RawMessage `json:"entries"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &snapshot); err != nil {
				t.Fatal(err)
			}
			if snapshot.Entries == nil {
				t.Fatalf("empty entries must serialize as an array, got %s", recorder.Body.String())
			}
		})
	}
}

func TestBridgeDiagnosticsRecordAPIErrorWithoutBodiesOrQuery(t *testing.T) {
	const bodySecret = "body-must-not-be-recorded"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/sessions" || r.URL.Query().Get("q") != "private-query" {
			t.Errorf("upstream request = %s", r.URL.RequestURI())
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"detail":"` + bodySecret + `"}`))
	}))
	defer server.Close()
	b := newBridge(server.URL, "fixture-token")
	handler := b.handler(http.NotFoundHandler())
	set := httptest.NewRequest(http.MethodPut, "/desktop-api/diagnostics", strings.NewReader(`{"enabled":true}`))
	set.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(httptest.NewRecorder(), set)

	apiRequest := httptest.NewRequest(http.MethodPost, "/desktop-api/request", strings.NewReader(`{"method":"GET","path":"/api/v1/sessions?q=private-query","headers":{"X-Request-Id":"request-1"}}`))
	apiRequest.Header.Set("Content-Type", "application/json")
	apiResponse := httptest.NewRecorder()
	handler.ServeHTTP(apiResponse, apiRequest)
	if apiResponse.Code != http.StatusOK || !strings.Contains(apiResponse.Body.String(), `"status":500`) {
		t.Fatalf("bridge API response = %d %s", apiResponse.Code, apiResponse.Body.String())
	}

	diagnosticsResponse := httptest.NewRecorder()
	handler.ServeHTTP(diagnosticsResponse, httptest.NewRequest(http.MethodGet, "/desktop-api/diagnostics", nil))
	var snapshot bridgeDiagnosticsSnapshot
	if err := json.Unmarshal(diagnosticsResponse.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Entries) != 1 {
		t.Fatalf("diagnostic entries = %+v", snapshot.Entries)
	}
	entry := snapshot.Entries[0]
	if entry.Path != "/api/v1/sessions" || entry.Status != http.StatusInternalServerError || entry.RequestID != "request-1" || entry.ResponseBytes == 0 {
		t.Fatalf("API error diagnostic = %+v", entry)
	}
	if strings.Contains(diagnosticsResponse.Body.String(), bodySecret) || strings.Contains(diagnosticsResponse.Body.String(), "private-query") || strings.Contains(diagnosticsResponse.Body.String(), server.URL) {
		t.Fatalf("local diagnostic exposed payload, query, or server URL: %s", diagnosticsResponse.Body.String())
	}
}
