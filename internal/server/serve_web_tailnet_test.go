package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHostAllowlist(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := hostAllowlist(loopbackWebHosts("127.0.0.1:8090"))(next)
	cases := []struct {
		host string
		want int
	}{
		{"127.0.0.1:8090", http.StatusNoContent},
		{"localhost:8090", http.StatusNoContent},
		{"[::1]:8090", http.StatusNoContent},
		{"127.0.0.1:9090", http.StatusMisdirectedRequest},
		{"evil.example", http.StatusMisdirectedRequest},
		{"localhost", http.StatusMisdirectedRequest},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = tc.host
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("Host %q = %d, want %d", tc.host, rec.Code, tc.want)
		}
	}
}

type fakeTailnetWhoIs struct {
	identity tailnetIdentity
	err      error
	calls    []string
	remote   string
}

func (f *fakeTailnetWhoIs) WhoIs(_ context.Context, remoteAddr string) (tailnetIdentity, error) {
	f.calls = append(f.calls, remoteAddr)
	f.remote = remoteAddr
	return f.identity, f.err
}

func TestTailnetGate(t *testing.T) {
	const domain = "createcode.tailnet.ts.net"
	cases := []struct {
		name       string
		host       string
		allow      map[string]bool
		identity   tailnetIdentity
		whoisErr   error
		header     string
		want       int
		wantLogin  string
		wantCalled bool
	}{
		{
			name:       "allowed user",
			host:       domain,
			allow:      map[string]bool{"alice@example.com": true},
			identity:   tailnetIdentity{LoginName: "alice@example.com", NodeName: "alice-laptop"},
			want:       http.StatusNoContent,
			wantLogin:  "alice@example.com",
			wantCalled: true,
		},
		{
			name:       "allowed user on explicit 443",
			host:       domain + ":443",
			allow:      map[string]bool{"alice@example.com": true},
			identity:   tailnetIdentity{LoginName: "alice@example.com", NodeName: "alice-laptop"},
			want:       http.StatusNoContent,
			wantLogin:  "alice@example.com",
			wantCalled: true,
		},
		{
			name:       "tagged node",
			host:       domain,
			allow:      map[string]bool{"alice@example.com": true},
			identity:   tailnetIdentity{LoginName: "alice@example.com", NodeName: "build", Tagged: true},
			want:       http.StatusForbidden,
			wantCalled: true,
		},
		{
			name:       "shared in node",
			host:       domain,
			allow:      map[string]bool{"alice@example.com": true},
			identity:   tailnetIdentity{LoginName: "alice@example.com", NodeName: "guest", SharedIn: true},
			want:       http.StatusForbidden,
			wantCalled: true,
		},
		{
			name:       "unknown login",
			host:       domain,
			allow:      map[string]bool{"alice@example.com": true},
			identity:   tailnetIdentity{LoginName: "bob@example.com", NodeName: "bob-laptop"},
			want:       http.StatusForbidden,
			wantCalled: true,
		},
		{
			name:       "whois error",
			host:       domain,
			allow:      map[string]bool{"alice@example.com": true},
			whoisErr:   errors.New("tailscaled unavailable"),
			want:       http.StatusForbidden,
			wantCalled: true,
		},
		{
			name:       "spoofed header is ignored",
			host:       domain,
			allow:      map[string]bool{"alice@example.com": true},
			identity:   tailnetIdentity{LoginName: "bob@example.com", NodeName: "bob-laptop"},
			header:     "alice@example.com",
			want:       http.StatusForbidden,
			wantCalled: true,
		},
		{
			name:       "wrong host",
			host:       "evil.example",
			allow:      map[string]bool{"alice@example.com": true},
			identity:   tailnetIdentity{LoginName: "alice@example.com", NodeName: "alice-laptop"},
			want:       http.StatusMisdirectedRequest,
			wantCalled: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			whois := &fakeTailnetWhoIs{identity: tc.identity, err: tc.whoisErr}
			var gotLogin string
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if identity, ok := tailnetIdentityFrom(r.Context()); ok {
					gotLogin = identity.LoginName
				}
				w.WriteHeader(http.StatusNoContent)
			})
			handler := tailnetGate(tc.allow, whois, []string{domain})(next)
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = tc.host
			req.RemoteAddr = "100.64.0.5:1234"
			if tc.header != "" {
				req.Header.Set("Tailscale-User-Login", tc.header)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.wantCalled && len(whois.calls) != 1 {
				t.Fatalf("WhoIs calls = %d, want 1", len(whois.calls))
			}
			if !tc.wantCalled && len(whois.calls) != 0 {
				t.Fatalf("WhoIs was called for a rejected Host")
			}
			if tc.wantLogin != "" && gotLogin != tc.wantLogin {
				t.Fatalf("context login = %q, want %q", gotLogin, tc.wantLogin)
			}
		})
	}
}
