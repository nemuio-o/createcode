package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func mintTestSession(t *testing.T, s *server) string {
	t.Helper()
	id, _, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestOriginGuard(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	h := s.handler()

	// Cross-origin is rejected.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("evil origin = %d, want 403", rec.Code)
	}

	// Loopback origin on another port is rejected without a bearer token: the
	// UI session cookie is host-scoped, so any local page could otherwise drive it.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	req.Header.Set("Origin", "http://127.0.0.1:8090")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-port loopback origin = %d, want 403", rec.Code)
	}

	// Bearer clients may use another loopback port (desktop/dev builds).
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	req.Header.Set("Origin", "http://127.0.0.1:8090")
	req.Header.Set("Authorization", "Bearer test")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bearer loopback origin = %d, want 200", rec.Code)
	}

	// No Origin is allowed (CLI/curl).
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("no origin = %d, want 200", rec.Code)
	}
}

// TestOriginGuardCookieAuth verifies that session-cookie requests are
// authenticated but still treated as non-bearer by the origin guard: a
// cross-port loopback Origin must be rejected even though the cookie is valid.
func TestOriginGuardCookieAuth(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	h := s.handler()
	session := mintTestSession(t, s)

	// The cookie authenticates the request with no Origin.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: session})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cookie auth = %d, want 200", rec.Code)
	}

	// A cookie from another loopback port is still a CSRF attempt: cookies are
	// host-scoped, so impersonating a bearer client must not be allowed.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: session})
	req.Header.Set("Origin", "http://127.0.0.1:8090")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cookie cross-port loopback origin = %d, want 403", rec.Code)
	}

	// An unknown session ID stays 401.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: "not-a-session"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad cookie = %d, want 401", rec.Code)
	}
}
