package server

import (
	"context"
	"net/http"
	"strings"
)

// tailnetIdentity is the WhoIs result for one tailnet request. It is read from
// the local tailscaled API, never from request headers.
type tailnetIdentity struct {
	LoginName   string
	DisplayName string
	NodeName    string
	Tagged      bool
	SharedIn    bool
}

// tailnetWhoIs resolves the identity that owns a remote address on the tailnet.
// Step B supplies a tsnet-backed implementation; tests use a fake.
type tailnetWhoIs interface {
	WhoIs(ctx context.Context, remoteAddr string) (tailnetIdentity, error)
}

type tailnetIdentityKey struct{}

func withTailnetIdentity(ctx context.Context, identity tailnetIdentity) context.Context {
	return context.WithValue(ctx, tailnetIdentityKey{}, identity)
}

func tailnetIdentityFrom(ctx context.Context) (tailnetIdentity, bool) {
	identity, ok := ctx.Value(tailnetIdentityKey{}).(tailnetIdentity)
	return identity, ok
}

func tailnetLoginFrom(ctx context.Context) string {
	if identity, ok := tailnetIdentityFrom(ctx); ok {
		return identity.LoginName
	}
	return ""
}

// tailnetGate enforces the Host allowlist and the tailnet identity rules for
// every request on the tailnet listener. Denials never explain which rule
// failed.
func tailnetGate(allow map[string]bool, whois tailnetWhoIs, certDomains []string) func(http.Handler) http.Handler {
	hosts := make(map[string]bool, len(certDomains)*2)
	for _, domain := range certDomains {
		domain = strings.ToLower(strings.TrimSpace(domain))
		if domain == "" {
			continue
		}
		hosts[domain] = true
		hosts[domain+":443"] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !hosts[strings.ToLower(strings.TrimSpace(r.Host))] {
				http.Error(w, "misdirected request", http.StatusMisdirectedRequest)
				return
			}
			if whois == nil {
				http.Error(w, "tailnet identity not allowed", http.StatusForbidden)
				return
			}
			identity, err := whois.WhoIs(r.Context(), r.RemoteAddr)
			if err != nil ||
				identity.LoginName == "" ||
				identity.NodeName == "" ||
				identity.Tagged ||
				identity.SharedIn ||
				!allow[identity.LoginName] {
				http.Error(w, "tailnet identity not allowed", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r.WithContext(withTailnetIdentity(r.Context(), identity)))
		})
	}
}
