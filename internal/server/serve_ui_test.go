package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func postLogin(t *testing.T, baseURL, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/v1/ui/login", strings.NewReader(`{"token":"`+token+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", baseURL)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestUICookieAuth(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// /ui page is public.
	resp, err := http.Get(ts.URL + "/ui")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/ui = %d, want 200", resp.StatusCode)
	}

	// Missing Origin is rejected on the login endpoint.
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/ui/login", strings.NewReader(`{"token":"root"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("login without origin = %d, want 403", resp.StatusCode)
	}

	// Wrong token cannot log in.
	resp = postLogin(t, ts.URL, "nope")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad login = %d, want 401", resp.StatusCode)
	}

	// Correct token sets a session cookie that is never the raw token.
	resp = postLogin(t, ts.URL, "root")
	var session string
	for _, c := range resp.Cookies() {
		switch c.Name {
		case webSessionCookiePlain:
			session = c.Value
		case "createcode_ui":
			t.Fatalf("legacy createcode_ui cookie is still set")
		}
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("login = %d, want 204", resp.StatusCode)
	}
	if session == "" {
		t.Fatal("login did not set a session cookie")
	}
	if session == "root" {
		t.Fatal("session cookie carries the raw token")
	}

	// With the session cookie (no Authorization header) the API is accessible.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/sessions", nil)
	req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: session})
	jj, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, jj.Body)
	jj.Body.Close()
	if jj.StatusCode != http.StatusOK {
		t.Fatalf("cookie auth = %d, want 200", jj.StatusCode)
	}
}

func TestTokenFromRequestIgnoresLegacyCookie(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions", nil)
	req.AddCookie(&http.Cookie{Name: "createcode_ui", Value: "root"})
	if got := tokenFromRequest(req); got != "" {
		t.Fatalf("tokenFromRequest read the legacy cookie: %q", got)
	}
	req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: "session-id"})
	if got := tokenFromRequest(req); got != "" {
		t.Fatalf("tokenFromRequest read a session cookie as a bearer token: %q", got)
	}
}

func TestUILoginThrottle(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	for i := 0; i < 10; i++ {
		resp := postLogin(t, ts.URL, "nope")
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d, want 401", i, resp.StatusCode)
		}
	}
	resp := postLogin(t, ts.URL, "root")
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("after 10 failed attempts = %d, want 429", resp.StatusCode)
	}
}
