package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// listenerKind distinguishes the loopback web listener from the tailnet
// listener. The kind is carried in the request context by http.Server's
// ConnContext so sessions can be bound to the listener that minted them.
type listenerKind int

const (
	listenerLoopback listenerKind = iota
	listenerTailnet
)

type listenerKindKey struct{}

func withListenerKind(ctx context.Context, kind listenerKind) context.Context {
	return context.WithValue(ctx, listenerKindKey{}, kind)
}

func listenerKindFrom(ctx context.Context) listenerKind {
	if kind, ok := ctx.Value(listenerKindKey{}).(listenerKind); ok {
		return kind
	}
	return listenerLoopback
}

// listenerKindConnContext returns the ConnContext hook for one listener.
func listenerKindConnContext(kind listenerKind) func(context.Context, net.Conn) context.Context {
	return func(ctx context.Context, _ net.Conn) context.Context {
		return withListenerKind(ctx, kind)
	}
}

// internalAuthKey marks an in-process dispatch from /desktop-api/* that already
// resolved the session. It is unexported so clients cannot forge it.
type internalAuthKey struct{}

func withInternalAuth(ctx context.Context, info authInfo) context.Context {
	return context.WithValue(ctx, internalAuthKey{}, info)
}

func internalAuthFrom(ctx context.Context) (authInfo, bool) {
	info, ok := ctx.Value(internalAuthKey{}).(authInfo)
	return info, ok
}

// webConfig is the state of a server started with --web.
type webConfig struct {
	static     http.Handler
	baseURL    string
	middleware []func(http.Handler) http.Handler
}

// webHandler wraps the API handler with the host allowlist and the web router.
func (s *server) webHandler() http.Handler {
	return s.webHandlerFor(s.handler())
}

func (s *server) webHandlerFor(api http.Handler) http.Handler {
	if s.web == nil {
		return api
	}
	handler := s.webCoreHandler(api)
	for i := len(s.web.middleware) - 1; i >= 0; i-- {
		handler = s.web.middleware[i](handler)
	}
	return handler
}

// webCoreHandler routes desktop-API, API and static requests without applying
// the loopback Host allowlist. The tailnet listener supplies its own gate
// instead, because its accepted hosts are the certificate domains.
func (s *server) webCoreHandler(api http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(path, "/desktop-api/") {
			s.handleDesktopAPI(w, r, api)
			return
		}
		if apiPath(path) {
			api.ServeHTTP(w, r)
			return
		}
		s.web.static.ServeHTTP(w, r)
	})
}

func apiPath(path string) bool {
	switch path {
	case "/api", "/mcp", "/health", "/ui", "/share":
		return true
	}
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/share/")
}

// hostAllowlist rejects requests whose Host is not one of the accepted values.
// It is the DNS-rebinding defence required for every web-enabled listener.
func hostAllowlist(hosts []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(hosts))
	for _, host := range hosts {
		if host = strings.ToLower(strings.TrimSpace(host)); host != "" {
			allowed[host] = true
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allowed[strings.ToLower(strings.TrimSpace(r.Host))] {
				http.Error(w, "misdirected request", http.StatusMisdirectedRequest)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// loopbackWebHosts builds the Host allowlist for a loopback listener.
func loopbackWebHosts(addr string) []string {
	_, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return nil
	}
	hosts := []string{
		net.JoinHostPort("127.0.0.1", port),
		net.JoinHostPort("localhost", port),
		net.JoinHostPort("::1", port),
	}
	if port == "80" {
		hosts = append(hosts, "127.0.0.1", "localhost", "[::1]")
	}
	return hosts
}

// loopbackWebBaseURL is the configured public origin of the loopback listener.
func loopbackWebBaseURL(addr string) string {
	_, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "http://127.0.0.1"
	}
	return "http://" + net.JoinHostPort("127.0.0.1", port)
}

func unsafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

func requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

func requestOrigin(r *http.Request) string {
	return requestScheme(r) + "://" + r.Host
}

// normalizeHTTPOrigin canonicalises an http(s) origin for comparison. It
// rejects paths, credentials, queries and fragments, and drops default ports.
func normalizeHTTPOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("invalid origin")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("invalid origin")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", errors.New("invalid origin")
	}
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	return u.Scheme + "://" + host, nil
}

// requireSameOrigin enforces rule 1 of the CSRF contract: an Origin header must
// be present, equal the request's own origin, and Sec-Fetch-Site (when sent)
// must be same-origin.
func requireSameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return false
	}
	if site := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); site != "" && site != "same-origin" {
		return false
	}
	got, err := normalizeHTTPOrigin(origin)
	if err != nil {
		return false
	}
	want, err := normalizeHTTPOrigin(requestOrigin(r))
	if err != nil {
		return false
	}
	return got == want
}

// csrfValid enforces both CSRF rules for a cookie-authenticated request.
func csrfValid(r *http.Request, expected string) bool {
	if !requireSameOrigin(r) || expected == "" {
		return false
	}
	got := strings.TrimSpace(r.Header.Get("X-CreateCode-CSRF"))
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

// handleWebPairings issues one single-use pairing link. Only the operator may
// call it.
func (s *server) handleWebPairings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if info, ok := authFrom(r.Context()); ok && !info.operator {
		writeProblem(w, http.StatusForbidden, "operator required", "pairing links can only be issued by the operator")
		return
	}
	if s.web == nil || s.pairings == nil {
		writeProblem(w, http.StatusConflict, "web mode disabled", "start createcode serve --web to issue pairing links")
		return
	}
	token, expires, err := s.pairings.Issue()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "pairing unavailable", "a pairing link could not be created")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"url":       strings.TrimRight(s.web.baseURL, "/") + "/?pair=" + token,
		"expiresAt": expires.UnixMilli(),
	})
}
