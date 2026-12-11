package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestScopeLimit429(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	s.rate = newRateLimiter(1, time.Minute)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func() *http.Response {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/sessions", nil)
		req.Header.Set("Authorization", "Bearer root")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if r := get(); r.StatusCode != http.StatusOK {
		t.Fatalf("first = %d, want 200", r.StatusCode)
	}
	r := get()
	if r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second = %d, want 429", r.StatusCode)
	}
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("429 missing Retry-After")
	}
}

func TestRateLimiterWindow(t *testing.T) {
	r := newRateLimiter(2, time.Minute)
	now := time.Now()
	if !r.allow("a", now) || !r.allow("a", now) {
		t.Fatal("first two should be allowed")
	}
	if r.allow("a", now) {
		t.Fatal("third should be blocked")
	}
	if !r.allow("b", now) {
		t.Fatal("different subject must not be affected")
	}
	// Next window resets the count.
	if !r.allow("a", now.Add(time.Minute)) {
		t.Fatal("new window should allow")
	}
}
