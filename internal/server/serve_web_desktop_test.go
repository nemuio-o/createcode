package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type webConnectionPayload struct {
	Connected          bool   `json:"connected"`
	Configured         bool   `json:"configured"`
	BaseURL            string `json:"baseURL"`
	Web                bool   `json:"web"`
	LocalPipe          bool   `json:"localPipe"`
	LocalPipeAvailable bool   `json:"localPipeAvailable"`
	RecoveryScope      string `json:"recoveryScope"`
	CSRFToken          string `json:"csrfToken"`
	Via                string `json:"via"`
	ErrorCode          string `json:"errorCode"`
	Error              string `json:"error"`
}

type desktopEnvelopePayload struct {
	Status  int               `json:"status"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers"`
}

func decodeJSON[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	defer resp.Body.Close()
	var value T
	if err := json.NewDecoder(resp.Body).Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func authenticateWeb(t *testing.T, ts *httptest.Server) (*http.Cookie, string) {
	t.Helper()
	resp := doRequest(t, http.MethodPut, ts.URL+"/desktop-api/connection", `{"baseURL":"`+ts.URL+`","token":"root"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	payload := decodeJSON[webConnectionPayload](t, resp)
	if !payload.Connected || payload.CSRFToken == "" {
		t.Fatalf("connection = %+v", payload)
	}
	cookie := sessionCookieFrom(resp)
	if cookie == nil || cookie.Value == "" {
		t.Fatal("connection did not set a session cookie")
	}
	return cookie, payload.CSRFToken
}

func TestWebDesktopConnection(t *testing.T) {
	_, ts := newWebTestServer(t)

	// Unauthenticated GET reports that authentication is required.
	resp := doRequest(t, http.MethodGet, ts.URL+"/desktop-api/connection", "", nil)
	payload := decodeJSON[webConnectionPayload](t, resp)
	if payload.Connected || payload.Configured || !payload.Web || payload.LocalPipe {
		t.Fatalf("unauthenticated connection = %+v", payload)
	}
	if payload.ErrorCode != "authentication_required" || payload.BaseURL != ts.URL {
		t.Fatalf("unauthenticated connection = %+v", payload)
	}

	// A wrong token keeps the client unauthenticated but reports HTTP 200.
	resp = doRequest(t, http.MethodPut, ts.URL+"/desktop-api/connection", `{"baseURL":"`+ts.URL+`","token":"bad"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	payload = decodeJSON[webConnectionPayload](t, resp)
	if payload.Connected || payload.ErrorCode != "authentication_required" {
		t.Fatalf("bad token connection = %+v", payload)
	}

	// useLocalPipe fails closed.
	resp = doRequest(t, http.MethodPut, ts.URL+"/desktop-api/connection", `{"useLocalPipe":true}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("useLocalPipe = %d, want 501", resp.StatusCode)
	}
	resp.Body.Close()

	// A mismatched baseURL is rejected.
	resp = doRequest(t, http.MethodPut, ts.URL+"/desktop-api/connection", `{"baseURL":"http://127.0.0.1:1","token":"root"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("mismatched baseURL = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()

	// A correct token mints a session and exposes the CSRF token.
	cookie, csrf := authenticateWeb(t, ts)
	resp = doRequest(t, http.MethodGet, ts.URL+"/desktop-api/connection", "", nil, cookie)
	payload = decodeJSON[webConnectionPayload](t, resp)
	if !payload.Connected || payload.CSRFToken != csrf || payload.Via != "token" {
		t.Fatalf("authenticated connection = %+v", payload)
	}
}

func TestWebDesktopRequestEnvelope(t *testing.T) {
	_, ts := newWebTestServer(t)

	// Unauthenticated: the upstream 401 is reported as HTTP 200 with status 401.
	resp := doRequest(t, http.MethodPost, ts.URL+"/desktop-api/request", `{"method":"GET","path":"/api/v1/sessions"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	envelope := decodeJSON[desktopEnvelopePayload](t, resp)
	if envelope.Status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated envelope status = %d, want 401", envelope.Status)
	}
	if !strings.Contains(envelope.Body, "unauthorized") {
		t.Fatalf("unauthenticated envelope body = %q", envelope.Body)
	}

	// Only the bridge header allowlist is forwarded.
	resp = doRequest(t, http.MethodPost, ts.URL+"/desktop-api/request", `{"method":"GET","path":"/api/v1/sessions","headers":{"X-Custom":"1"}}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unsupported header = %d, want 400", resp.StatusCode)
	}
	if body := readBody(t, resp); !strings.Contains(body, "unsupported header") {
		t.Fatalf("unsupported header body = %q", body)
	}

	// Only /api/v1 paths can be dispatched.
	resp = doRequest(t, http.MethodPost, ts.URL+"/desktop-api/request", `{"method":"GET","path":"/etc/passwd"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid path = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()

	// Approval decisions bind the expected origin.
	resp = doRequest(t, http.MethodPost, ts.URL+"/desktop-api/request", `{"method":"GET","path":"/api/v1/approvals","expectedOrigin":"http://127.0.0.1:1"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("approval origin mismatch = %d, want 409", resp.StatusCode)
	}
	if body := readBody(t, resp); !strings.Contains(body, desktopApprovalConflict) {
		t.Fatalf("approval conflict body = %q", body)
	}

	// Recovery storage fails closed.
	resp = doRequest(t, http.MethodGet, ts.URL+"/desktop-api/drafts", "", nil)
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("drafts = %d, want 501", resp.StatusCode)
	}
	resp.Body.Close()

	// A JSON content type is required for mutations.
	resp = doRequest(t, http.MethodPost, ts.URL+"/desktop-api/request", `{"method":"GET","path":"/api/v1/sessions"}`, nil)
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("missing JSON content type = %d, want 415", resp.StatusCode)
	}
	resp.Body.Close()

	// An authenticated request uses the session identity.
	session, token := authenticateWeb(t, ts)
	resp = doRequest(t, http.MethodPost, ts.URL+"/desktop-api/request", `{"method":"GET","path":"/api/v1/sessions"}`, map[string]string{
		"Content-Type":      "application/json",
		"Origin":            ts.URL,
		"X-CreateCode-CSRF": token,
	}, session)
	envelope = decodeJSON[desktopEnvelopePayload](t, resp)
	if envelope.Status != http.StatusOK {
		t.Fatalf("authenticated envelope status = %d, want 200 (%s)", envelope.Status, envelope.Body)
	}
	if envelope.Headers["Content-Type"] == "" || envelope.Headers["X-Request-Id"] == "" {
		t.Fatalf("authenticated envelope headers = %+v", envelope.Headers)
	}

	// A session request without the CSRF token is rejected.
	resp = doRequest(t, http.MethodPost, ts.URL+"/desktop-api/request", `{"method":"GET","path":"/api/v1/sessions"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	}, session)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing CSRF = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestWebDesktopEventsStream(t *testing.T) {
	_, ts := newWebTestServer(t)
	cookie, _ := authenticateWeb(t, ts)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/desktop-api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events = %d, want 200", resp.StatusCode)
	}
	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read initial event: %v", err)
	}
	if line != ": connected\n" {
		t.Fatalf("first event line = %q", line)
	}

	cancel()
	closed := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, reader)
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("event stream did not close after the client disconnected")
	}
}

func TestWebPairingsEndpoint(t *testing.T) {
	s, ts := newWebTestServer(t)
	resp := doRequest(t, http.MethodPost, ts.URL+"/api/v1/web/pairings", "", map[string]string{
		"Authorization": "Bearer root",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("pairings = %d, want 201", resp.StatusCode)
	}
	payload := decodeJSON[struct {
		URL       string `json:"url"`
		ExpiresAt int64  `json:"expiresAt"`
	}](t, resp)
	if !strings.HasPrefix(payload.URL, s.web.baseURL+"/?pair=") {
		t.Fatalf("pairing URL = %q", payload.URL)
	}
	if payload.ExpiresAt <= time.Now().UnixMilli() {
		t.Fatalf("expiresAt = %d", payload.ExpiresAt)
	}
	if s.pairings.Len() != 1 {
		t.Fatalf("outstanding tokens = %d, want 1", s.pairings.Len())
	}

	if err := s.st.SeedAPIToken(t.Context(), "viewer", "read write", hashToken("viewer-token")); err != nil {
		t.Fatal(err)
	}
	resp = doRequest(t, http.MethodPost, ts.URL+"/api/v1/web/pairings", "", map[string]string{
		"Authorization": "Bearer viewer-token",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-operator pairings = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestWebPairingsRequireWebMode(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp := doRequest(t, http.MethodPost, ts.URL+"/api/v1/web/pairings", "", map[string]string{
		"Authorization": "Bearer root",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("pairings without --web = %d, want 409", resp.StatusCode)
	}
	resp.Body.Close()
}
