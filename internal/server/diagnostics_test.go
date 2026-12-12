package server

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiagnosticRequestsCaptureRedactedPayloads(t *testing.T) {
	diag := newDiagnostics()
	diag.enabled = true
	s := &server{diag: diag}
	handler := s.diagnosticRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "request-123")
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.ReadAll(r.Body); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, `{"ok":true,"token":"response-secret"}`)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/test?token=query-secret", strings.NewReader(`{"token":"request-secret","message":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	_, entries := diag.snapshot()
	if len(entries) != 1 {
		t.Fatalf("diagnostic entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	if entry.Status != http.StatusOK || entry.RequestID != "request-123" || entry.Path != "/api/v1/test" {
		t.Fatalf("request metadata = %+v", entry)
	}
	if !strings.Contains(entry.RequestBody, "hello") || strings.Contains(entry.RequestBody, "request-secret") {
		t.Fatalf("request body was not safely captured: %s", entry.RequestBody)
	}
	if strings.Contains(entry.ResponseBody, "response-secret") || !strings.Contains(entry.ResponseBody, "[REDACTED]") {
		t.Fatalf("response body was not safely captured: %s", entry.ResponseBody)
	}
}

func TestDiagnosticExposesLongLivedStreamBeforeItCloses(t *testing.T) {
	diag := newDiagnostics()
	diag.enabled = true
	s := &server{diag: diag}
	streamWritten := make(chan struct{})
	closeStream := make(chan struct{})
	handler := s.diagnosticRequests(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if _, err := io.WriteString(w, "event: connected\ndata: ready\n\n"); err != nil {
			t.Errorf("write stream: %v", err)
			return
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		} else {
			t.Error("diagnostic response writer lost http.Flusher")
			return
		}
		close(streamWritten)
		<-closeStream
	}))
	recorder := httptest.NewRecorder()
	recorder.Header().Set("X-Request-Id", "stream-request-1")
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/events", nil))
	}()
	<-streamWritten

	_, entries := diag.snapshot()
	if len(entries) != 1 || !entries[0].InProgress || entries[0].Path != "/api/v1/events" || entries[0].Status != http.StatusOK || entries[0].ResponseBytes == 0 {
		close(closeStream)
		<-done
		t.Fatalf("active stream diagnostic = %+v, want one visible in-progress API entry", entries)
	}

	close(closeStream)
	<-done
	_, entries = diag.snapshot()
	if len(entries) != 1 || entries[0].InProgress || !strings.Contains(entries[0].ResponseBody, "event: connected") {
		t.Fatalf("completed stream diagnostic = %+v, want one finalized entry", entries)
	}
}

func TestDiagnosticEndpointIsNotCapturedByDiagnostics(t *testing.T) {
	for _, path := range []string{"/api/v1/diagnostics", "/api/v1/diagnostics/requests"} {
		diag := newDiagnostics()
		diag.enabled = true
		s := &server{diag: diag}
		handler := s.diagnosticRequests(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"enabled":true,"entries":[]}`)
		}))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))

		_, entries := diag.snapshot()
		if recorder.Code != http.StatusOK || len(entries) != 0 {
			t.Fatalf("path=%s status=%d diagnostics=%d, want 200 and no self-capture", path, recorder.Code, len(entries))
		}
	}
}

func TestDiagnosticTextBodiesRedactTokensAndCookies(t *testing.T) {
	redacted := redactDiagnosticBody([]byte("token=body-token cookie=body-cookie"), "text/plain")
	if strings.Contains(redacted, "body-token") || strings.Contains(redacted, "body-cookie") || strings.Count(redacted, "[REDACTED]") != 2 {
		t.Fatal("text body did not redact token and cookie values")
	}

	redacted = redactDiagnosticBody([]byte("Set-Cookie: session=body-session; HttpOnly; Secure"), "text/plain")
	if strings.Contains(redacted, "body-session") || !strings.Contains(redacted, "[REDACTED]") {
		t.Fatal("text body did not redact the Set-Cookie value")
	}

	redacted = redactDiagnosticBody([]byte(`token="body-quoted-token"`), "text/plain")
	if strings.Contains(redacted, "body-quoted-token") || !strings.Contains(redacted, "[REDACTED]") {
		t.Fatal("text body did not redact a quoted token value")
	}
}

func TestDiagnosticServerLogsRedactTokensAndCookies(t *testing.T) {
	diag := newDiagnostics()
	diag.enabled = true
	_, _ = diag.Write([]byte("request token=log-token Cookie: session=log-cookie; theme=dark\n"))

	_, entries := diag.snapshot()
	if len(entries) != 1 || strings.Contains(entries[0].Message, "log-token") || strings.Contains(entries[0].Message, "log-cookie") || strings.Count(entries[0].Message, "[REDACTED]") != 2 {
		t.Fatal("server log did not redact token and cookie values")
	}
}

func TestStandardServerLoggerWritesRedactedEntryToDiagnostics(t *testing.T) {
	diag := newDiagnostics()
	diag.enabled = true
	var stderr bytes.Buffer
	logger := log.New(diagnosticLogOutput(&stderr, diag), "", 0)
	logger.Printf("api fault status=400 requestId=req-7 token=log-secret")

	if !strings.Contains(stderr.String(), "api fault status=400 requestId=req-7") {
		t.Fatalf("standard error output = %q, want original log line", stderr.String())
	}
	_, entries := diag.snapshot()
	if len(entries) != 1 || entries[0].Kind != "server" || !strings.Contains(entries[0].Message, "requestId=req-7") {
		t.Fatalf("diagnostic server entries = %+v, want one captured standard log entry", entries)
	}
	if strings.Contains(entries[0].Message, "log-secret") || !strings.Contains(entries[0].Message, "[REDACTED]") {
		t.Fatalf("diagnostic server entry did not redact token: %+v", entries[0])
	}
}

func TestDiagnosticRedactionCoversJSONStringValues(t *testing.T) {
	body := []byte(`{"metadata":{"token":"nested-secret"},"events":[{"message":"Authorization: Bearer inline-secret"}]}`)
	redacted := redactDiagnosticBody(body, "application/json")
	for _, secret := range []string{"nested-secret", "inline-secret"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("JSON string value %q was not redacted: %s", secret, redacted)
		}
	}
	if strings.Count(redacted, "[REDACTED]") < 2 {
		t.Fatalf("expected both nested secret fields to be redacted: %s", redacted)
	}
}

func TestDiagnosticRedactionCoversStructuredAndTruncatedJSON(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{name: "structured log", text: `{"level":"info","access_token":"structured-secret"}`},
		{name: "truncated body", text: `{"nested":{"api_key":"truncated-secret`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			redacted := redactDiagnosticText(tc.text)
			if strings.Contains(redacted, "structured-secret") || strings.Contains(redacted, "truncated-secret") || !strings.Contains(redacted, "[REDACTED]") {
				t.Fatalf("sensitive JSON value was not redacted: %s", redacted)
			}
		})
	}
}
