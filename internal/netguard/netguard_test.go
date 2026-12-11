package netguard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGuardURLRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"file scheme", "file:///etc/passwd"},
		{"missing host", "http:///path"},
		{"localhost", "http://localhost:8080/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := GuardURL(context.Background(), c.raw, nil, true); err == nil {
				t.Fatalf("GuardURL(%q) = nil error, want rejection", c.raw)
			}
		})
	}
}

func TestGuardURLAllowDomains(t *testing.T) {
	ctx := context.Background()
	allowed := []string{"example.com"}
	if _, err := GuardURL(ctx, "https://api.example.com/x", allowed, true); err != nil {
		t.Fatalf("subdomain should be allowed: %v", err)
	}
	if _, err := GuardURL(ctx, "https://example.com/x", allowed, true); err != nil {
		t.Fatalf("exact host should be allowed: %v", err)
	}
	if _, err := GuardURL(ctx, "https://notexample.com/x", allowed, true); err == nil {
		t.Fatal("suffix-only match should be rejected")
	}
	if _, err := GuardURL(ctx, "http://127.0.0.1/", []string{"example.com"}, true); err == nil || !strings.Contains(err.Error(), "allowDomains") {
		t.Fatalf("err = %v, want allowDomains rejection", err)
	}
}

func TestGuardURLPrivateAddresses(t *testing.T) {
	ctx := context.Background()
	for _, raw := range []string{
		"http://127.0.0.1/",
		"http://10.0.0.1/",
		"http://169.254.1.1/",
		"http://100.64.0.1/",
		"http://198.18.0.1/",
		"http://0.0.0.0/",
	} {
		if _, err := GuardURL(ctx, raw, nil, false); err == nil || !strings.Contains(err.Error(), "non-public") {
			t.Errorf("GuardURL(%q) err = %v, want non-public rejection", raw, err)
		}
	}
	if _, err := GuardURL(ctx, "http://127.0.0.1:1234/", nil, true); err != nil {
		t.Fatalf("allowPrivate should permit loopback: %v", err)
	}
}

func TestHostAllowed(t *testing.T) {
	allowed := []string{"Example.COM.", "api.test"}
	if !HostAllowed("example.com", allowed) {
		t.Error("exact host should match")
	}
	if !HostAllowed("deep.api.test", allowed) {
		t.Error("subdomain should match")
	}
	if HostAllowed("badexample.com", allowed) {
		t.Error("partial suffix should not match")
	}
}

func TestSafeHTTPClientBlocksPrivateDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	resp, err := SafeHTTPClient(false).Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("Get = nil error, want non-public dial rejection")
	}
	if !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("err = %v, want non-public rejection", err)
	}
}

func TestSafeHTTPClientRedirectLimit(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/next", http.StatusFound)
	}))
	defer srv.Close()

	_, err := SafeHTTPClient(true).Get(srv.URL)
	if err == nil || !strings.Contains(err.Error(), "stopped after 5 redirects") {
		t.Fatalf("err = %v, want redirect cap", err)
	}
}
