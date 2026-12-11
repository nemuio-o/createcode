package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxDesktopAPIRequestBytes = 32 << 20
	maxDesktopAPIRequestBody  = 8 << 20
	localPipeBaseURL          = "http://createcode.local"
)

func contextTimeout(r *http.Request, duration time.Duration) (*http.Request, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(r.Context(), duration)
	return r.WithContext(ctx), cancel
}

type bridge struct {
	mu              sync.RWMutex
	baseURL         string
	token           string
	pipePath        string
	pipeErr         error
	connected       bool
	configured      bool
	eventsChanged   chan struct{}
	eventGeneration uint64
	client          *http.Client
	drafts          *draftStore
	diag            *bridgeDiagnostics
}

func newBridge(base, token string) *bridge {
	return newBridgeWithPipe(base, token, "")
}

func localStoredToken() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".createcode", "serve-token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func newBridgeWithPipe(base, token, pipePath string) *bridge {
	if base == "" {
		if pipePath != "" {
			base = localPipeBaseURL
			token = ""
		} else {
			base = "http://127.0.0.1:8090"
		}
	}
	localPipeBase := pipePath != "" && base == localPipeBaseURL
	if !localPipeBase {
		if _, err := validateBase(base); err != nil {
			base = "http://127.0.0.1:8090"
			token = ""
		}
		if strings.TrimSpace(token) == "" {
			token = localStoredToken()
		}
	}
	client, pipeErr := newBridgeHTTPClient(pipePath)
	if client == nil {
		client = &http.Client{}
	}
	configured := localPipeBase
	return &bridge{baseURL: strings.TrimRight(base, "/"), token: token, pipePath: pipePath, pipeErr: pipeErr, configured: configured, eventsChanged: make(chan struct{}), client: client, diag: newBridgeDiagnostics()}
}

func (b *bridge) usesLocalPipe() bool {
	return b.pipePath != "" && b.baseURL == localPipeBaseURL
}

func (b *bridge) resetNativeEventsLocked() {
	close(b.eventsChanged)
	b.eventsChanged = make(chan struct{})
	b.eventGeneration++
}

func (b *bridge) enableRecoveryStorage() {
	b.drafts, _ = newNativeDraftStore()
}

func validateBase(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("use an HTTP loopback server URL")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsLoopback() {
		return nil, errors.New("server must use a loopback IP address")
	}
	return u, nil
}

func approvalHTTPOrigin(raw string) (string, error) {
	u, err := validateBase(raw)
	if err != nil {
		return "", err
	}
	address, err := netip.ParseAddr(u.Hostname())
	if err != nil {
		return "", err
	}
	host := address.String()
	if address.Is6() {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 0 || number > 65535 {
			return "", errors.New("invalid server port")
		}
		if number != 80 {
			host += ":" + strconv.Itoa(number)
		}
	}
	return "http://" + host, nil
}

func validPath(path string) bool {
	u, err := url.ParseRequestURI(path)
	return err == nil && u.Scheme == "" && u.Host == "" && u.Fragment == "" && (u.Path == "/api/v1" || strings.HasPrefix(u.Path, "/api/v1/")) && !strings.Contains(u.Path, "..") && !strings.ContainsAny(u.Path, "\\\r\n")
}

func (b *bridge) handler(assets http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/desktop-api/") {
			assets.ServeHTTP(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "wails") {
				http.Error(w, "origin rejected", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		if (r.Method == http.MethodPost || r.Method == http.MethodPut) && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") && r.URL.Path != "/desktop-api/backup/export" && r.URL.Path != "/desktop-api/backup/verify" && r.URL.Path != "/desktop-api/backup/restore" {
			http.Error(w, "JSON content type required", http.StatusUnsupportedMediaType)
			return
		}
		switch r.URL.Path {
		case "/desktop-api/connection":
			b.connection(w, r)
		case "/desktop-api/request":
			b.request(w, r)
		case "/desktop-api/backup/export":
			b.backupExport(w, r)
		case "/desktop-api/backup/verify":
			b.backupVerify(w, r)
		case "/desktop-api/backup/restore":
			b.backupRestore(w, r)
		case "/desktop-api/events":
			b.events(w, r)
		case "/desktop-api/diagnostics":
			b.diagnostics(w, r)
		case "/desktop-api/drafts":
			b.recoveryDrafts(w, r, "workspace")
		case "/desktop-api/new-sections":
			b.recoveryDrafts(w, r, "new-section")
		case "/desktop-api/live-injections":
			b.recoveryDrafts(w, r, "live-injection")
		default:
			http.NotFound(w, r)
		}
	})
}

func (b *bridge) recoveryDrafts(w http.ResponseWriter, r *http.Request, kind string) {
	if r.Method != http.MethodGet && r.Header.Get("Origin") == "" {
		http.Error(w, "origin required", http.StatusForbidden)
		return
	}
	if b.drafts == nil {
		http.Error(w, errDraftStorageUnavailable.Error(), http.StatusNotImplemented)
		return
	}
	switch r.Method {
	case http.MethodGet:
		server := r.URL.Query().Get("server")
		if server == "" {
			http.Error(w, "server identity required", http.StatusBadRequest)
			return
		}
		records, err := b.drafts.listKind(server, r.URL.Query().Get("workspace"), kind)
		if err != nil {
			http.Error(w, "secure recovery data could not be read", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, records)
	case http.MethodPost:
		var record draftRecord
		maxBytes := int64(16 << 20)
		if kind == "new-section" {
			maxBytes = 40 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&record); err != nil {
			http.Error(w, "invalid draft request", http.StatusBadRequest)
			return
		}
		if record.Kind != "" && record.Kind != kind {
			http.Error(w, "recovery record kind mismatch", http.StatusBadRequest)
			return
		}
		record.Kind = kind
		if err := b.drafts.save(record); err != nil {
			http.Error(w, "secure recovery data could not be saved", http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"id": draftRecordID(record)})
	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		if id == "" {
			server, workspace, path := r.URL.Query().Get("server"), r.URL.Query().Get("workspace"), r.URL.Query().Get("path")
			if !validDraftIdentity(server, workspace, path) {
				http.Error(w, "invalid draft identity", http.StatusBadRequest)
				return
			}
			id = draftID(server, workspace, path)
		}
		if err := b.drafts.deleteKind(id, kind); err != nil {
			http.Error(w, "secure recovery data could not be deleted", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return false
	}
	return true
}

func (b *bridge) upstream(r *http.Request, method, path, body string) (*http.Response, error) {
	b.mu.RLock()
	base, token := b.baseURL, b.token
	b.mu.RUnlock()
	if base == localPipeBaseURL && b.pipeErr != nil {
		return nil, b.pipeErr
	}
	req, err := http.NewRequestWithContext(r.Context(), method, base+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return b.client.Do(req)
}

func (b *bridge) connection(w http.ResponseWriter, r *http.Request) {
	b.mu.RLock()
	base, token := b.baseURL, b.token
	b.mu.RUnlock()
	if r.Method == http.MethodPut {
		var input struct {
			BaseURL      string `json:"baseURL"`
			Token        string `json:"token"`
			UseLocalPipe bool   `json:"useLocalPipe"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.UseLocalPipe {
			if b.pipePath == "" || b.pipeErr != nil {
				writeJSON(w, http.StatusNotImplemented, map[string]any{"connected": false, "error": "local Windows connection is unavailable"})
				return
			}
			base, token = localPipeBaseURL, ""
		} else {
			if _, err := validateBase(input.BaseURL); err != nil {
				writeJSON(w, 400, map[string]any{"connected": false, "baseURL": input.BaseURL, "error": err.Error()})
				return
			}
			if strings.ContainsAny(input.Token, "\r\n") {
				http.Error(w, "invalid token", 400)
				return
			}
			base, token = strings.TrimRight(input.BaseURL, "/"), input.Token
		}
	} else if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	ctx, cancel := contextTimeout(r, 5*time.Second)
	defer cancel()
	candidate := newBridgeWithPipe(base, token, b.pipePath)
	candidate.client = b.client
	started := time.Now()
	resp, err := candidate.upstream(ctx, http.MethodGet, "/api/v1/version", "")
	connected := err == nil && resp.StatusCode == 200
	var errorCode string
	var upstreamStatus int
	if err != nil {
		errorCode = "server_unavailable"
	} else {
		upstreamStatus = resp.StatusCode
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			errorCode = "authentication_required"
		case http.StatusOK:
		default:
			errorCode = "unexpected_response"
		}
	}
	if resp != nil {
		b.recordAPI(http.MethodGet, "/api/v1/version", resp.Header.Get("X-Request-Id"), resp.StatusCode, 0, 0, time.Since(started), errorCode)
		resp.Body.Close()
	} else {
		b.recordAPI(http.MethodGet, "/api/v1/version", "", 0, 0, 0, time.Since(started), "server unavailable")
	}
	b.mu.Lock()
	if connected && r.Method == http.MethodPut {
		b.baseURL, b.token, b.connected, b.configured = base, token, true, true
		b.resetNativeEventsLocked()
	} else if r.Method == http.MethodGet && b.baseURL == base && b.token == token {
		b.connected = connected
		if connected {
			b.configured = true
		}
	}
	configured := b.configured
	b.mu.Unlock()
	tokenHash := sha256.Sum256([]byte(token))
	recoveryIdentity := fmt.Sprintf("%s#credential:%x", strings.TrimRight(base, "/"), tokenHash)
	localPipe := b.pipePath != "" && base == localPipeBaseURL
	if localPipe {
		recoveryIdentity = fmt.Sprintf("%s#current-windows-user", base)
	}
	result := map[string]any{"connected": connected, "configured": configured, "baseURL": base, "localPipe": localPipe, "localPipeAvailable": b.pipePath != "" && b.pipeErr == nil, "recoveryScope": recoveryIdentity}
	if !connected {
		result["errorCode"] = errorCode
		result["upstreamStatus"] = upstreamStatus
		switch errorCode {
		case "authentication_required":
			result["error"] = "Authentication required"
		case "unexpected_response":
			result["error"] = fmt.Sprintf("Server returned HTTP %d", upstreamStatus)
		default:
			result["error"] = "Server unavailable"
		}
	}
	writeJSON(w, 200, result)
}

func (b *bridge) request(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var input struct {
		Method         string            `json:"method"`
		Path           string            `json:"path"`
		Body           string            `json:"body"`
		Headers        map[string]string `json:"headers"`
		ExpectedOrigin string            `json:"expectedOrigin"`
	}
	// The envelope can contain base64 browser image uploads for /prompt. Keep
	// the general API body limit unchanged for every other route.
	r.Body = http.MaxBytesReader(w, r.Body, maxDesktopAPIRequestBytes)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	switch input.Method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		http.Error(w, "invalid method", 400)
		return
	}
	if !validPath(input.Path) {
		http.Error(w, "invalid API path", 400)
		return
	}
	requestPath := strings.SplitN(input.Path, "?", 2)[0]
	if requestPath != "/api/v1/prompt" && len(input.Body) > maxDesktopAPIRequestBody {
		http.Error(w, "request body exceeds desktop limit", http.StatusRequestEntityTooLarge)
		return
	}
	b.mu.RLock()
	base, token := b.baseURL, b.token
	b.mu.RUnlock()
	if base == localPipeBaseURL && b.pipeErr != nil {
		http.Error(w, "local Windows connection unavailable", http.StatusServiceUnavailable)
		return
	}
	// Compare against the same connection snapshot used to construct the request.
	// Approval reads/writes must bind their UI owner even when the connection PUT
	// has committed but its response has not yet reached the frontend.
	apiURL, _ := url.ParseRequestURI(input.Path) // validPath already checked this URI.
	if input.ExpectedOrigin != "" || apiURL.Path == "/api/v1/approvals" || strings.HasPrefix(apiURL.Path, "/api/v1/approvals/") {
		expected, expectedErr := approvalHTTPOrigin(input.ExpectedOrigin)
		current, currentErr := approvalHTTPOrigin(base)
		if expectedErr != nil || currentErr != nil || expected != current {
			writeJSON(w, http.StatusConflict, map[string]string{"detail": "The server connection changed. Refresh or reconnect before deciding approvals."})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	started := time.Now()
	req, err := http.NewRequestWithContext(ctx, input.Method, base+input.Path, strings.NewReader(input.Body))
	if err != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	for key, value := range input.Headers {
		switch http.CanonicalHeaderKey(key) {
		case "Content-Type", "If-Match", "If-None-Match", "Idempotency-Key", "X-Request-Id":
			req.Header.Set(key, value)
		default:
			http.Error(w, "unsupported header", 400)
			return
		}
	}
	if input.Method == http.MethodPost &&
		strings.HasPrefix(input.Path, "/api/v1/terminals/") &&
		strings.HasSuffix(strings.SplitN(input.Path, "?", 2)[0], "/input") {
		// Go retries replayable requests with Idempotency-Key on reused connections; Shell must surface a lost response as unknown.
		req.GetBody = nil
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.recordAPI(input.Method, input.Path, req.Header.Get("X-Request-Id"), 0, int64(len(input.Body)), 0, time.Since(started), "transport failure")
		http.Error(w, "server unavailable", 502)
		return
	}
	defer resp.Body.Close()
	requestID := resp.Header.Get("X-Request-Id")
	if requestID == "" {
		requestID = req.Header.Get("X-Request-Id")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
	if err != nil {
		b.recordAPI(input.Method, input.Path, requestID, resp.StatusCode, int64(len(input.Body)), 0, time.Since(started), "response interrupted")
		http.Error(w, "response interrupted", 502)
		return
	}
	if len(body) > 16<<20 {
		b.recordAPI(input.Method, input.Path, requestID, resp.StatusCode, int64(len(input.Body)), int64(len(body)), time.Since(started), "response exceeds desktop limit")
		http.Error(w, "response exceeds desktop limit", 502)
		return
	}
	if resp.StatusCode >= http.StatusBadRequest {
		b.recordAPI(input.Method, input.Path, requestID, resp.StatusCode, int64(len(input.Body)), int64(len(body)), time.Since(started), "server returned an error response")
	}
	headers := map[string]string{}
	for _, key := range []string{"Content-Type", "ETag", "Location", "Retry-After", "X-Request-Id"} {
		if value := resp.Header.Get(key); value != "" {
			headers[key] = value
		}
	}
	writeJSON(w, 200, map[string]any{"status": resp.StatusCode, "body": string(body), "headers": headers})
}

func (b *bridge) events(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	path := "/api/v1/events"
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.Query().Encode()
	}
	b.mu.RLock()
	base, token := b.baseURL, b.token
	b.mu.RUnlock()
	req, _ := http.NewRequestWithContext(r.Context(), "GET", base+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Last-Event-ID", r.Header.Get("Last-Event-ID"))
	started := time.Now()
	resp, err := b.client.Do(req)
	if err != nil {
		b.recordAPI(http.MethodGet, "/api/v1/events", "", 0, 0, 0, time.Since(started), "event stream unavailable")
		http.Error(w, "event stream unavailable", 502)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		b.recordAPI(http.MethodGet, "/api/v1/events", resp.Header.Get("X-Request-Id"), resp.StatusCode, 0, 0, time.Since(started), "event stream returned an error response")
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.WriteHeader(resp.StatusCode)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	buffer := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buffer)
		if n > 0 {
			if _, e := w.Write(buffer[:n]); e != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}
