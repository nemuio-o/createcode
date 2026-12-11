package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	desktopMaxEnvelopeBytes = 32 << 20
	desktopMaxRequestBody   = 8 << 20
	desktopMaxResponseBytes = 16 << 20
)

const desktopApprovalConflict = "The server connection changed. Refresh or reconnect before deciding approvals."

// handleDesktopAPI implements the desktop bridge protocol in-process for the
// web surface. It never proxies over the network.
func (s *server) handleDesktopAPI(w http.ResponseWriter, r *http.Request, api http.Handler) {
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host != r.Host || (u.Scheme != "http" && u.Scheme != "https") {
			http.Error(w, "origin rejected", http.StatusForbidden)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	if (r.Method == http.MethodPost || r.Method == http.MethodPut) &&
		!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		switch r.URL.Path {
		case "/desktop-api/backup/export", "/desktop-api/backup/verify", "/desktop-api/backup/restore":
		default:
			http.Error(w, "JSON content type required", http.StatusUnsupportedMediaType)
			return
		}
	}
	switch r.URL.Path {
	case "/desktop-api/connection":
		s.desktopConnection(w, r)
	case "/desktop-api/request":
		s.desktopRequest(w, r, api)
	case "/desktop-api/events":
		s.desktopEvents(w, r, api)
	case "/desktop-api/diagnostics":
		s.desktopDiagnostics(w, r)
	case "/desktop-api/pair":
		s.desktopPair(w, r)
	case "/desktop-api/logout":
		s.desktopLogout(w, r)
	case "/desktop-api/drafts", "/desktop-api/new-sections", "/desktop-api/live-injections":
		http.Error(w, "browser secure recovery storage is unavailable", http.StatusNotImplemented)
	case "/desktop-api/backup/export", "/desktop-api/backup/verify", "/desktop-api/backup/restore":
		http.Error(w, "backup is unavailable in web mode", http.StatusNotImplemented)
	default:
		http.NotFound(w, r)
	}
}

func webRecoveryScope(origin string) string {
	return origin + "#web-session"
}

func webConnectionBody(origin string, view webSessionView) map[string]any {
	return map[string]any{
		"connected":          true,
		"configured":         true,
		"baseURL":            origin,
		"web":                true,
		"localPipe":          false,
		"localPipeAvailable": false,
		"recoveryScope":      webRecoveryScope(origin),
		"csrfToken":          view.csrf,
		"via":                view.via,
	}
}

func webConnectionRequired(origin string) map[string]any {
	return map[string]any{
		"connected":          false,
		"configured":         false,
		"baseURL":            origin,
		"web":                true,
		"localPipe":          false,
		"localPipeAvailable": false,
		"recoveryScope":      webRecoveryScope(origin),
		"errorCode":          "authentication_required",
		"error":              "Authentication required",
	}
}

type idempotencyCallerCtxKey struct{}

// withIdempotencyCaller records the caller identity used to scope the
// Idempotency-Key cache for an in-process request (see idempotencyCaller).
func withIdempotencyCaller(ctx context.Context, caller string) context.Context {
	return context.WithValue(ctx, idempotencyCallerCtxKey{}, caller)
}

func idempotencyCallerFrom(ctx context.Context) string {
	caller, _ := ctx.Value(idempotencyCallerCtxKey{}).(string)
	return caller
}

// webSessionCaller names a browser session by the identifier the session store
// keeps (a hash of the cookie, never the cookie itself) and the tailnet login
// it is bound to.
func webSessionCaller(r *http.Request, view webSessionView) string {
	caller := "session:" + sessionKey(sessionCookieValue(r))
	if view.tailnetLogin != "" {
		caller += ":tailnet:" + view.tailnetLogin
	}
	return caller
}

// desktopSession resolves the session cookie for the current listener.
func (s *server) desktopSession(r *http.Request) (webSessionView, bool) {
	if s.sessions == nil {
		return webSessionView{}, false
	}
	id := sessionCookieValue(r)
	if id == "" {
		return webSessionView{}, false
	}
	return s.sessions.Lookup(id, listenerKindFrom(r.Context()), tailnetLoginFrom(r.Context()))
}

func (s *server) desktopConnection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		s.desktopConnectionPut(w, r)
		return
	default:
		w.Header().Set("Allow", "GET, PUT")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	origin := requestOrigin(r)
	view, ok := s.desktopSession(r)
	if !ok && listenerKindFrom(r.Context()) == listenerTailnet {
		if identity, has := tailnetIdentityFrom(r.Context()); has {
			id, csrf, err := s.sessions.Mint(operatorAuthInfo(), "tailscale", listenerTailnet, identity.LoginName)
			if err == nil {
				s.setSessionCookie(w, r, id)
				view = webSessionView{info: operatorAuthInfo(), csrf: csrf, via: "tailscale", tailnetLogin: identity.LoginName, listener: listenerTailnet}
				ok = true
			}
		}
	}
	if !ok {
		writeJSON(w, http.StatusOK, webConnectionRequired(origin))
		return
	}
	writeJSON(w, http.StatusOK, webConnectionBody(origin, view))
}

func (s *server) desktopConnectionPut(w http.ResponseWriter, r *http.Request) {
	origin := requestOrigin(r)
	if !requireSameOrigin(r) {
		writeProblem(w, http.StatusForbidden, "origin not allowed", "a same-origin login request is required")
		return
	}
	var input struct {
		BaseURL      string `json:"baseURL"`
		Token        string `json:"token"`
		UseLocalPipe bool   `json:"useLocalPipe"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, desktopMaxRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if input.UseLocalPipe {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"connected": false, "error": "local Windows connection is unavailable"})
		return
	}
	if input.BaseURL != "" {
		got, gotErr := normalizeHTTPOrigin(input.BaseURL)
		want, wantErr := normalizeHTTPOrigin(origin)
		if gotErr != nil || wantErr != nil || got != want {
			writeJSON(w, http.StatusBadRequest, map[string]any{"connected": false, "baseURL": input.BaseURL, "error": "use the current server URL"})
			return
		}
	}
	if strings.ContainsAny(input.Token, "\r\n") {
		http.Error(w, "invalid token", http.StatusBadRequest)
		return
	}
	ip := clientIP(r)
	if s.login.blocked(ip, time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeProblem(w, http.StatusTooManyRequests, "too many attempts", "too many failed logins; try again later")
		return
	}
	info, ok := s.identityForToken(r, strings.TrimSpace(input.Token))
	if !ok {
		s.login.allow(ip, time.Now())
		w.Header().Set("WWW-Authenticate", `Bearer realm="createcode"`)
		writeJSON(w, http.StatusOK, webConnectionRequired(origin))
		return
	}
	if s.sessions == nil {
		writeProblem(w, http.StatusInternalServerError, "sessions unavailable", "browser sessions are not configured")
		return
	}
	id, csrf, err := s.sessions.Mint(info, "token", listenerKindFrom(r.Context()), tailnetLoginFrom(r.Context()))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "sessions unavailable", "a browser session could not be created")
		return
	}
	s.setSessionCookie(w, r, id)
	body := webConnectionBody(origin, webSessionView{csrf: csrf, via: "token"})
	writeJSON(w, http.StatusOK, body)
}

// parseDesktopAPIPath validates the bridge path and splits off the query.
func parseDesktopAPIPath(raw string) (string, string, bool) {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Fragment != "" || u.User != nil {
		return "", "", false
	}
	path := u.Path
	if path != "/api/v1" && !strings.HasPrefix(path, "/api/v1/") {
		return "", "", false
	}
	if strings.Contains(path, "..") || strings.ContainsAny(path, "\\\r\n") {
		return "", "", false
	}
	return path, u.RawQuery, true
}

func (s *server) desktopRequest(w http.ResponseWriter, r *http.Request, api http.Handler) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Method         string            `json:"method"`
		Path           string            `json:"path"`
		Body           string            `json:"body"`
		Headers        map[string]string `json:"headers"`
		ExpectedOrigin string            `json:"expectedOrigin"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, desktopMaxEnvelopeBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	switch input.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		http.Error(w, "invalid method", http.StatusBadRequest)
		return
	}
	requestPath, rawQuery, ok := parseDesktopAPIPath(input.Path)
	if !ok {
		http.Error(w, "invalid API path", http.StatusBadRequest)
		return
	}
	if requestPath != "/api/v1/prompt" && len(input.Body) > desktopMaxRequestBody {
		http.Error(w, "request body exceeds desktop limit", http.StatusRequestEntityTooLarge)
		return
	}
	origin := requestOrigin(r)
	if input.ExpectedOrigin != "" || requestPath == "/api/v1/approvals" || strings.HasPrefix(requestPath, "/api/v1/approvals/") {
		expected, expectedErr := normalizeHTTPOrigin(input.ExpectedOrigin)
		current, currentErr := normalizeHTTPOrigin(origin)
		if expectedErr != nil || currentErr != nil || expected != current {
			writeJSON(w, http.StatusConflict, map[string]string{"detail": desktopApprovalConflict})
			return
		}
	}
	view, hasSession := s.desktopSession(r)
	if hasSession && !csrfValid(r, view.csrf) {
		writeProblem(w, http.StatusForbidden, "csrf check failed", "the request origin or CSRF token is invalid")
		return
	}
	target := requestPath
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	internal, err := http.NewRequestWithContext(ctx, input.Method, target, strings.NewReader(input.Body))
	if err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	internal.Host = r.Host
	// Keep the transport so requestOrigin sees https on the tailnet listener.
	internal.TLS = r.TLS
	internal.RemoteAddr = r.RemoteAddr
	for key, value := range input.Headers {
		switch http.CanonicalHeaderKey(key) {
		case "Content-Type", "If-Match", "If-None-Match", "Idempotency-Key", "X-Request-Id":
			internal.Header.Set(key, value)
		default:
			http.Error(w, "unsupported header", http.StatusBadRequest)
			return
		}
	}
	if hasSession {
		internal = internal.WithContext(withInternalAuth(internal.Context(), view.info))
		// The internal request carries no cookie and every browser session
		// authenticates as the operator, so name the browser session for the
		// Idempotency-Key cache: two browsers that send the same key (the
		// approval keys are deterministic) must not replay each other's result.
		internal = internal.WithContext(withIdempotencyCaller(internal.Context(), webSessionCaller(r, view)))
	}
	captured := newDesktopResponseBuffer(desktopMaxResponseBytes)
	api.ServeHTTP(captured, internal)
	if captured.overflow {
		http.Error(w, "response exceeds desktop limit", http.StatusBadGateway)
		return
	}
	headers := map[string]string{}
	for _, key := range []string{"Content-Type", "ETag", "Location", "Retry-After", "X-Request-Id"} {
		if value := captured.header.Get(key); value != "" {
			headers[key] = value
		}
	}
	status := captured.status
	if status == 0 {
		status = http.StatusOK
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "body": captured.body.String(), "headers": headers})
}

func (s *server) desktopEvents(w http.ResponseWriter, r *http.Request, api http.Handler) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	target := "/api/v1/events"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	internal, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "event stream unavailable", http.StatusBadGateway)
		return
	}
	internal.Host = r.Host
	// Keep the transport so requestOrigin sees https on the tailnet listener.
	internal.TLS = r.TLS
	internal.RemoteAddr = r.RemoteAddr
	internal.Header.Set("Last-Event-ID", r.Header.Get("Last-Event-ID"))
	if view, ok := s.desktopSession(r); ok {
		internal = internal.WithContext(withInternalAuth(internal.Context(), view.info))
	}
	api.ServeHTTP(w, internal)
}

func (s *server) desktopDiagnostics(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodPut:
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "entries": []any{}})
	default:
		w.Header().Set("Allow", "GET, PUT")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *server) desktopPair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !requireSameOrigin(r) {
		writeProblem(w, http.StatusForbidden, "origin not allowed", "a same-origin pairing request is required")
		return
	}
	if listenerKindFrom(r.Context()) == listenerTailnet {
		if _, ok := tailnetIdentityFrom(r.Context()); !ok {
			http.Error(w, "tailnet identity not allowed", http.StatusForbidden)
			return
		}
	}
	var input struct {
		Token string `json:"token"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	ip := clientIP(r)
	if s.login.blocked(ip, time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeProblem(w, http.StatusTooManyRequests, "too many attempts", "too many failed logins; try again later")
		return
	}
	if s.pairings == nil || !s.pairings.Consume(strings.TrimSpace(input.Token)) {
		s.login.allow(ip, time.Now())
		w.Header().Set("WWW-Authenticate", `Bearer realm="createcode"`)
		writeProblem(w, http.StatusUnauthorized, "unauthorized", "invalid or expired pairing token")
		return
	}
	if s.sessions == nil {
		writeProblem(w, http.StatusInternalServerError, "sessions unavailable", "browser sessions are not configured")
		return
	}
	kind := listenerKindFrom(r.Context())
	login := ""
	if kind == listenerTailnet {
		if identity, ok := tailnetIdentityFrom(r.Context()); ok {
			login = identity.LoginName
		}
	}
	id, _, err := s.sessions.Mint(operatorAuthInfo(), "pair", kind, login)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "sessions unavailable", "a browser session could not be created")
		return
	}
	s.setSessionCookie(w, r, id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) desktopLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !requireSameOrigin(r) {
		writeProblem(w, http.StatusForbidden, "origin not allowed", "a same-origin logout request is required")
		return
	}
	if view, ok := s.desktopSession(r); ok && !csrfValid(r, view.csrf) {
		writeProblem(w, http.StatusForbidden, "csrf check failed", "the request origin or CSRF token is invalid")
		return
	}
	if id := sessionCookieValue(r); id != "" && s.sessions != nil {
		s.sessions.Delete(id)
	}
	s.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// desktopResponseBuffer captures an API response so it can be wrapped in the
// bridge envelope while enforcing the same size limit as the desktop client.
type desktopResponseBuffer struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	limit    int
	overflow bool
}

func newDesktopResponseBuffer(limit int) *desktopResponseBuffer {
	return &desktopResponseBuffer{header: make(http.Header), limit: limit}
}

func (b *desktopResponseBuffer) Header() http.Header { return b.header }

// Flush lets handlers that probe for http.Flusher keep working; the envelope is
// buffered in full before it is written.
func (b *desktopResponseBuffer) Flush() {}

func (b *desktopResponseBuffer) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *desktopResponseBuffer) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	if b.limit > 0 {
		remaining := b.limit - b.body.Len()
		if remaining <= 0 {
			b.overflow = true
			return len(p), nil
		}
		if len(p) > remaining {
			b.overflow = true
			_, _ = b.body.Write(p[:remaining])
			return len(p), nil
		}
	}
	return b.body.Write(p)
}
