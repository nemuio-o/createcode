package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCSRFProtection(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	h := s.handler()
	id, csrf, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: webSessionCookiePlain, Value: id}

	cases := []struct {
		name    string
		method  string
		target  string
		headers map[string]string
		cookie  *http.Cookie
		want    int
	}{
		{
			name:    "missing origin",
			method:  http.MethodPost,
			target:  "/api/v1/prompt",
			headers: map[string]string{"X-CreateCode-CSRF": csrf},
			cookie:  cookie,
			want:    http.StatusForbidden,
		},
		{
			name:    "foreign origin",
			method:  http.MethodPost,
			target:  "/api/v1/prompt",
			headers: map[string]string{"Origin": "http://evil.example", "X-CreateCode-CSRF": csrf},
			cookie:  cookie,
			want:    http.StatusForbidden,
		},
		{
			name:    "other loopback port",
			method:  http.MethodPost,
			target:  "/api/v1/prompt",
			headers: map[string]string{"Origin": "http://127.0.0.1:9999", "X-CreateCode-CSRF": csrf},
			cookie:  cookie,
			want:    http.StatusForbidden,
		},
		{
			name:    "cross site fetch metadata",
			method:  http.MethodPost,
			target:  "/api/v1/prompt",
			headers: map[string]string{"Origin": "http://example.com", "Sec-Fetch-Site": "cross-site", "X-CreateCode-CSRF": csrf},
			cookie:  cookie,
			want:    http.StatusForbidden,
		},
		{
			name:    "missing token",
			method:  http.MethodPost,
			target:  "/api/v1/prompt",
			headers: map[string]string{"Origin": "http://example.com"},
			cookie:  cookie,
			want:    http.StatusForbidden,
		},
		{
			name:    "wrong token",
			method:  http.MethodPost,
			target:  "/api/v1/prompt",
			headers: map[string]string{"Origin": "http://example.com", "X-CreateCode-CSRF": "nope"},
			cookie:  cookie,
			want:    http.StatusForbidden,
		},
		{
			name:    "correct",
			method:  http.MethodPost,
			target:  "/api/v1/prompt",
			headers: map[string]string{"Origin": "http://example.com", "X-CreateCode-CSRF": csrf},
			cookie:  cookie,
			want:    http.StatusBadRequest,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}

	t.Run("bearer skips csrf", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", nil)
		req.Header.Set("Authorization", "Bearer root")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusForbidden {
			t.Fatal("bearer request was rejected for missing CSRF")
		}
	})

	t.Run("safe method accepts session without csrf", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET with session = %d, want 200", rec.Code)
		}
	})
}
