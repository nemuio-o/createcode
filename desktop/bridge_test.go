package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRecoveryScopeSeparatesCredentialIdentityWithoutExposingToken(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" && r.Header.Get("Authorization") == "Bearer secret-a" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer upstream.Close()
	b := newBridge(upstream.URL, "secret-a")
	r := httptest.NewRequest(http.MethodGet, "/desktop-api/connection", nil)
	r.Host = strings.TrimPrefix(upstream.URL, "http://")
	r.Header.Set("Origin", "http://"+r.Host)
	w := httptest.NewRecorder()
	b.handler(http.NotFoundHandler()).ServeHTTP(w, r)
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("secret-a"))
	want := fmt.Sprintf("%s#credential:%x", upstream.URL, hash)
	if got["recoveryScope"] != want {
		t.Fatalf("recovery scope = %v, want %v", got["recoveryScope"], want)
	}
	if strings.Contains(w.Body.String(), "secret-a") {
		t.Fatal("connection response exposed credential")
	}
}

func TestPathBoundary(t *testing.T) {
	for _, path := range []string{"https://example.com/api/v1", "//example.com/api/v1", "/api/v10/files", "/api/v1/%2e%2e/secrets", "/api/v1/a\\b"} {
		if validPath(path) {
			t.Errorf("accepted unsafe path %q", path)
		}
	}
	if !validPath("/api/v1/files?path=src%2Fmain.go") {
		t.Fatal("rejected file API")
	}
	for _, base := range []string{"http://localhost:8080", "https://127.0.0.1", "http://192.168.0.2", "http://127.0.0.1/a", "http://user:pass@127.0.0.1"} {
		if _, err := validateBase(base); err == nil {
			t.Errorf("accepted base %q", base)
		}
	}
}

func TestBridgePreservesShellIdempotencyAndUnknownOutcome(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.URL.Path != "/api/v1/terminals/term-test/input" || r.Header.Get("Idempotency-Key") != "operation-123" || r.Header.Get("X-Request-Id") != "request-123" {
			t.Errorf("shell request path/keys = %q/%q/%q", r.URL.Path, r.Header.Get("Idempotency-Key"), r.Header.Get("X-Request-Id"))
		}
		w.Header().Set("X-Request-Id", r.Header.Get("X-Request-Id"))
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"title":"input outcome unknown"}`))
	}))
	defer server.Close()
	b := newBridge(server.URL, "secret")
	handler := b.handler(http.NotFoundHandler())
	requestBody := `{"method":"POST","path":"/api/v1/terminals/term-test/input","body":"{\"text\":\"marker\"}","headers":{"Content-Type":"application/json","Idempotency-Key":"operation-123","X-Request-Id":"request-123"}}`
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9147/desktop-api/request", strings.NewReader(requestBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":503`) || !strings.Contains(response.Body.String(), `"X-Request-Id":"request-123"`) {
		t.Fatalf("bridge did not preserve upstream unknown outcome: %d %s", response.Code, response.Body.String())
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("bridge sent request %d times, want one attempt", calls)
	}
}

func TestBridgeDoesNotReplayShellInputAfterLostResponse(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/warm" {
			w.WriteHeader(http.StatusOK)
			return
		}
		calls.Add(1)
		if r.Header.Get("Idempotency-Key") != "operation-lost" {
			t.Errorf("idempotency key = %q", r.Header.Get("Idempotency-Key"))
		}
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Errorf("read body: %v", err)
		}
		connection, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("hijack response: %v", err)
			return
		}
		_ = connection.Close()
	}))
	defer server.Close()
	b := newBridge(server.URL, "secret")
	warm, err := b.client.Get(server.URL + "/warm")
	if err != nil {
		t.Fatal(err)
	}
	_ = warm.Body.Close()
	handler := b.handler(http.NotFoundHandler())
	requestBody := `{"method":"POST","path":"/api/v1/terminals/term-test/input","body":"{\"text\":\"marker\"}","headers":{"Content-Type":"application/json","Idempotency-Key":"operation-lost"}}`
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9147/desktop-api/request", strings.NewReader(requestBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("lost upstream response status = %d, want 502: %s", response.Code, response.Body.String())
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("bridge replayed ambiguous Shell input %d times, want one attempt", got)
	}
}

func TestRecoveryDraftBridgeScopesIdentityAndRequiresOriginForWrites(t *testing.T) {
	b := newBridge("", "")
	b.drafts = newDraftStore(t.TempDir(), testDraftProtector{})
	handler := b.handler(http.NotFoundHandler())
	body := `{"server":"http://127.0.0.1:8090","workspace":"C:/work/a","path":"main.go","base":"base","etag":"etag-1","draft":"edited"}`
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9147/desktop-api/drafts", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:9147")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("save failed: %d %s", response.Code, response.Body.String())
	}
	query := url.Values{"server": {"http://127.0.0.1:8090"}, "workspace": {"C:/work/a"}}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9147/desktop-api/drafts?"+query.Encode(), nil)
	request.Header.Set("Origin", "http://127.0.0.1:9147")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var records []draftRecord
	if err := json.Unmarshal(response.Body.Bytes(), &records); err != nil || response.Code != http.StatusOK || len(records) != 1 || records[0].Draft != "edited" {
		t.Fatalf("draft lookup failed: %d %#v %v", response.Code, records, err)
	}
	query.Set("workspace", "C:/work/other")
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9147/desktop-api/drafts?"+query.Encode(), nil)
	request.Header.Set("Origin", "http://127.0.0.1:9147")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "[]\n" {
		t.Fatalf("draft leaked across workspaces: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9147/desktop-api/drafts?"+query.Encode(), nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("same-origin GET without Origin (as WebView2 sends) failed: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9147/desktop-api/drafts", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("recovery endpoint accepted a write without Origin: %d", response.Code)
	}
}

func TestNewSectionRecoveryBridgeIsEncryptedAndSeparateFromWorkspaceDrafts(t *testing.T) {
	root := t.TempDir()
	b := newBridge("", "")
	b.drafts = newDraftStore(root, testDraftProtector{})
	handler := b.handler(http.NotFoundHandler())
	body := `{"kind":"new-section","server":"http://127.0.0.1:8090","workspace":"C:/work/one","path":"new-sections/one.json","base":"","etag":"new-section-v1","draft":"private prompt sentinel"}`
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9147/desktop-api/new-sections", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:9147")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("save new-section: %d %s", response.Code, response.Body.String())
	}
	query := url.Values{"server": {"http://127.0.0.1:8090"}}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9147/desktop-api/new-sections?"+query.Encode(), nil)
	request.Header.Set("Origin", "http://127.0.0.1:9147")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var records []draftRecord
	if err := json.Unmarshal(response.Body.Bytes(), &records); err != nil || response.Code != http.StatusOK || len(records) != 1 || records[0].Workspace != "C:/work/one" {
		t.Fatalf("new-section list: %d %#v %v", response.Code, records, err)
	}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9147/desktop-api/drafts?"+query.Encode(), nil)
	request.Header.Set("Origin", "http://127.0.0.1:9147")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "[]\n" {
		t.Fatalf("workspace file recovery leaked new-section: %d %s", response.Code, response.Body.String())
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("encrypted store entries = %d, %v", len(entries), err)
	}
	ciphertext, err := os.ReadFile(filepath.Join(root, entries[0].Name()))
	if err != nil || strings.Contains(string(ciphertext), "private prompt sentinel") {
		t.Fatal("new-section plaintext appeared in recovery storage")
	}
}

func TestLiveInjectionRecoveryBridgeUsesSeparateEncryptedStore(t *testing.T) {
	root := t.TempDir()
	b := newBridge("", "")
	b.drafts = newDraftStore(root, testDraftProtector{})
	handler := b.handler(http.NotFoundHandler())
	body := `{"kind":"live-injection","server":"http://127.0.0.1:8090","workspace":"session:ses-1","path":"live-injections/request-1.json","base":"","etag":"live-injection-v1","draft":"private instruction sentinel"}`
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9147/desktop-api/live-injections", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:9147")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("save live-injection: %d %s", response.Code, response.Body.String())
	}
	query := url.Values{"server": {"http://127.0.0.1:8090"}}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9147/desktop-api/live-injections?"+query.Encode(), nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var records []draftRecord
	if err := json.Unmarshal(response.Body.Bytes(), &records); err != nil || response.Code != http.StatusOK || len(records) != 1 || records[0].Workspace != "session:ses-1" {
		t.Fatalf("live-injection list: %d %#v %v", response.Code, records, err)
	}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9147/desktop-api/new-sections?"+query.Encode(), nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "[]\n" {
		t.Fatalf("live-injection recovery leaked into New section drafts: %d %s", response.Code, response.Body.String())
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("encrypted store entries = %d, %v", len(entries), err)
	}
	ciphertext, err := os.ReadFile(filepath.Join(root, entries[0].Name()))
	if err != nil || strings.Contains(string(ciphertext), "private instruction sentinel") {
		t.Fatal("live-injection plaintext appeared in recovery storage")
	}
}

func TestBridgeAuthorizationAndOrigin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("missing authorization")
		}
		w.Header().Set("ETag", "revision")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	b := newBridge(server.URL, "secret")
	handler := b.handler(http.NotFoundHandler())
	request := httptest.NewRequest("POST", "http://127.0.0.1:9147/desktop-api/request", strings.NewReader(`{"method":"GET","path":"/api/v1/files"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `revision`) || strings.Contains(response.Body.String(), "secret") {
		t.Fatalf("unexpected response %d %s", response.Code, response.Body.String())
	}
	request.Header.Set("Origin", "http://evil.example")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 403 {
		t.Fatal("cross origin request accepted")
	}
}

func TestDesktopBrowserBridgeRejectsUntrustedInputsOverHTTP(t *testing.T) {
	const token = "synthetic-bridge-token"
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("upstream Authorization = %q, want configured bearer", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"test"}`))
	}))
	defer upstream.Close()

	front := httptest.NewServer(newBridge(upstream.URL, token).handler(http.NotFoundHandler()))
	defer front.Close()
	request := func(origin, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, front.URL+"/desktop-api/request", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	readBody := func(resp *http.Response) string {
		t.Helper()
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}

	resp, err := http.Get(front.URL + "/desktop-api/connection")
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"connected":true`) || strings.Contains(body, token) {
		t.Fatalf("connection response = %d %s", resp.StatusCode, body)
	}
	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("connection validation made %d upstream calls, want 1", got)
	}

	for name, tc := range map[string]struct {
		origin string
		body   string
		status int
	}{
		"cross-origin":         {origin: "http://evil.example", body: `{"method":"GET","path":"/api/v1/version"}`, status: http.StatusForbidden},
		"external-url":         {origin: front.URL, body: `{"method":"GET","path":"https://example.com/api/v1/version"}`, status: http.StatusBadRequest},
		"path-traversal":       {origin: front.URL, body: `{"method":"GET","path":"/api/v1/%2e%2e/secrets"}`, status: http.StatusBadRequest},
		"auth-header-override": {origin: front.URL, body: `{"method":"GET","path":"/api/v1/version","headers":{"Authorization":"Bearer attacker"}}`, status: http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			resp := request(tc.origin, tc.body)
			responseBody := readBody(resp)
			if resp.StatusCode != tc.status || strings.Contains(responseBody, token) {
				t.Fatalf("rejected request response = %d %s, want %d and no token", resp.StatusCode, responseBody, tc.status)
			}
		})
	}
	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("untrusted requests reached upstream: got %d calls, want only connection validation", got)
	}

	resp = request(front.URL, `{"method":"GET","path":"/api/v1/version"}`)
	body = readBody(resp)
	var forwarded struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal([]byte(body), &forwarded); err != nil {
		t.Fatalf("valid request response is not bridge JSON: %v (%s)", err, body)
	}
	if resp.StatusCode != http.StatusOK || forwarded.Status != http.StatusOK || forwarded.Body != `{"version":"test"}` || strings.Contains(body, token) {
		t.Fatalf("valid request response = %d %s", resp.StatusCode, body)
	}
	if got := upstreamCalls.Load(); got != 2 {
		t.Fatalf("valid request made %d total upstream calls, want 2", got)
	}
}

func TestBackupExportStreamsAuthenticatedBinaryResponse(t *testing.T) {
	const token = "synthetic-backup-token"
	want := []byte("sqlite-snapshot-bytes")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/backup/export" || r.Method != http.MethodGet {
			t.Errorf("upstream request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("upstream Authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/vnd.sqlite3")
		w.Header().Set("Content-Disposition", `attachment; filename="createcode-backup-test.db"`)
		w.Header().Set("Content-Length", "21")
		w.Header().Set("X-Content-SHA256", "synthetic-digest")
		_, _ = w.Write(want)
	}))
	defer upstream.Close()

	front := httptest.NewServer(newBridge(upstream.URL, token).handler(http.NotFoundHandler()))
	defer front.Close()
	resp, err := http.Get(front.URL + "/desktop-api/backup/export")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !bytes.Equal(got, want) {
		t.Fatalf("download = %d %q", resp.StatusCode, got)
	}
	if resp.Header.Get("Content-Disposition") != `attachment; filename="createcode-backup-test.db"` || resp.Header.Get("X-Content-SHA256") != "synthetic-digest" {
		t.Fatalf("download headers = %#v", resp.Header)
	}
	if resp.Header.Get("Cache-Control") != "no-store, private" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers = %#v", resp.Header)
	}
	if strings.Contains(string(got), token) {
		t.Fatal("download body exposed the configured token")
	}
}

func TestBackupExportRejectsMethodAndQuery(t *testing.T) {
	b := newBridge("", "")
	for _, tc := range []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{name: "method", method: http.MethodPost, path: "/desktop-api/backup/export", want: http.StatusMethodNotAllowed},
		{name: "query", method: http.MethodGet, path: "/desktop-api/backup/export?path=../../secret", want: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			b.handler(http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestBackupExportPreservesAdminDenialWithoutAttachmentHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"title":"forbidden"}`))
	}))
	defer upstream.Close()
	front := httptest.NewServer(newBridge(upstream.URL, "synthetic-token").handler(http.NotFoundHandler()))
	defer front.Close()

	resp, err := http.Get(front.URL + "/desktop-api/backup/export")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusForbidden || string(body) != `{"title":"forbidden"}` {
		t.Fatalf("denial response = %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Content-Disposition") != "" {
		t.Fatalf("error response kept attachment headers: %#v", resp.Header)
	}
}

func TestBackupVerifyStreamsSelectedFileToAuthenticatedEndpoint(t *testing.T) {
	const token = "synthetic-verify-token"
	want := []byte("selected backup bytes")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/backup/verify-upload" {
			t.Errorf("upstream request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Content-Type") != "application/vnd.sqlite3" {
			t.Errorf("upstream auth/content type = %q / %q", r.Header.Get("Authorization"), r.Header.Get("Content-Type"))
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if !bytes.Equal(body, want) {
			t.Errorf("uploaded bytes = %q", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"bytes":21,"sha256":"synthetic"}`))
	}))
	defer upstream.Close()
	front := httptest.NewServer(newBridge(upstream.URL, token).handler(http.NotFoundHandler()))
	defer front.Close()
	req, err := http.NewRequest(http.MethodPost, front.URL+"/desktop-api/backup/verify", bytes.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/vnd.sqlite3")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != `{"ok":true,"bytes":21,"sha256":"synthetic"}` {
		t.Fatalf("verify response = %d %s", resp.StatusCode, body)
	}
}

func TestBackupRestoreStreamsSelectedFileWithDestinationAndIdempotency(t *testing.T) {
	const token = "synthetic-restore-token"
	want := []byte("verified sqlite backup")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/restore" {
			t.Errorf("upstream request = %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("dest") != "backups/restored.db" || r.URL.Query().Get("confirm") != "true" {
			t.Errorf("restore query = %v", r.URL.Query())
		}
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Content-Type") != "application/vnd.sqlite3" || r.Header.Get("Idempotency-Key") != "restore-key-1" {
			t.Errorf("upstream auth/content/key = %q / %q / %q", r.Header.Get("Authorization"), r.Header.Get("Content-Type"), r.Header.Get("Idempotency-Key"))
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if !bytes.Equal(body, want) {
			t.Errorf("uploaded bytes = %q", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "restore-request-1")
		_, _ = w.Write([]byte(`{"restored":"backups/restored.db","bytes":23,"sha256":"synthetic"}`))
	}))
	defer upstream.Close()
	front := httptest.NewServer(newBridge(upstream.URL, token).handler(http.NotFoundHandler()))
	defer front.Close()
	query := url.Values{"dest": {"backups/restored.db"}, "confirm": {"true"}}
	req, err := http.NewRequest(http.MethodPost, front.URL+"/desktop-api/backup/restore?"+query.Encode(), bytes.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/vnd.sqlite3")
	req.Header.Set("Idempotency-Key", "restore-key-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != `{"restored":"backups/restored.db","bytes":23,"sha256":"synthetic"}` || resp.Header.Get("X-Request-Id") != "restore-request-1" {
		t.Fatalf("restore bridge response = %d headers=%v %s", resp.StatusCode, resp.Header, body)
	}
}

func TestBackupVerifyRejectsUntrustedOriginAndUnsupportedType(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	b := newBridge(upstream.URL, "synthetic-token")
	for _, tc := range []struct {
		name, origin, contentType string
		want                      int
	}{
		{name: "cross origin", origin: "http://evil.example", contentType: "application/vnd.sqlite3", want: http.StatusForbidden},
		{name: "unsupported content type", contentType: "application/json", want: http.StatusUnsupportedMediaType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/desktop-api/backup/verify", strings.NewReader("synthetic"))
			req.Header.Set("Content-Type", tc.contentType)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			b.handler(http.NotFoundHandler()).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
	if calls := upstreamCalls.Load(); calls != 0 {
		t.Fatalf("rejected uploads reached upstream %d times", calls)
	}
}

func TestConnectionAndRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://192.0.2.1/", 302) }))
	defer server.Close()
	b := newBridge(server.URL, "secret")
	handler := b.handler(http.NotFoundHandler())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/desktop-api/connection", nil))
	if !strings.Contains(response.Body.String(), `"connected":false`) || !strings.Contains(response.Body.String(), `"errorCode":"unexpected_response"`) || !strings.Contains(response.Body.String(), `"upstreamStatus":302`) {
		t.Fatalf("redirect connection response = %s", response.Body.String())
	}
}

func TestConnectionValidatesCredentialsWithoutExposingToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/version" || r.Header.Get("Authorization") != "Bearer accepted" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"version":"test"}`))
	}))
	defer server.Close()
	b := newBridge(server.URL, "rejected")
	handler := b.handler(http.NotFoundHandler())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/desktop-api/connection", nil))
	if !strings.Contains(response.Body.String(), `"connected":false`) || !strings.Contains(response.Body.String(), `"errorCode":"authentication_required"`) || !strings.Contains(response.Body.String(), `"upstreamStatus":401`) || strings.Contains(response.Body.String(), "rejected") {
		t.Fatalf("invalid credential connection response = %s", response.Body.String())
	}
	request := httptest.NewRequest("PUT", "/desktop-api/connection", strings.NewReader(`{"baseURL":"`+server.URL+`","token":"accepted"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if !strings.Contains(response.Body.String(), `"connected":true`) || strings.Contains(response.Body.String(), "accepted") {
		t.Fatal("connection did not validate or leaked credential")
	}
	request = httptest.NewRequest("PUT", "/desktop-api/connection", strings.NewReader(`{"baseURL":"`+server.URL+`","token":"rejected"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if !strings.Contains(response.Body.String(), `"connected":false`) || !strings.Contains(response.Body.String(), `"errorCode":"authentication_required"`) || b.token != "accepted" || !b.connected {
		t.Fatal("failed candidate replaced active connection")
	}
}

func TestConnectionClassifiesUnavailableAndUnexpectedUpstream(t *testing.T) {
	t.Run("server unavailable", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		baseURL := server.URL
		server.Close()
		b := newBridge(baseURL, "")
		response := httptest.NewRecorder()
		b.handler(http.NotFoundHandler()).ServeHTTP(response, httptest.NewRequest("GET", "/desktop-api/connection", nil))
		if !strings.Contains(response.Body.String(), `"errorCode":"server_unavailable"`) || !strings.Contains(response.Body.String(), `"error":"Server unavailable"`) {
			t.Fatalf("unavailable response = %s", response.Body.String())
		}
	})
	t.Run("unexpected response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
		defer server.Close()
		b := newBridge(server.URL, "")
		response := httptest.NewRecorder()
		b.handler(http.NotFoundHandler()).ServeHTTP(response, httptest.NewRequest("GET", "/desktop-api/connection", nil))
		if !strings.Contains(response.Body.String(), `"errorCode":"unexpected_response"`) || !strings.Contains(response.Body.String(), `"upstreamStatus":503`) {
			t.Fatalf("unexpected response = %s", response.Body.String())
		}
	})
}

func TestEventStreamSendsHeadersBeforeFirstEvent(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	b := newBridge(upstream.URL, "secret")
	front := httptest.NewServer(b.handler(http.NotFoundHandler()))
	defer front.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, front.URL+"/desktop-api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("event stream headers did not reach the client: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected stream response: %d %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
}
