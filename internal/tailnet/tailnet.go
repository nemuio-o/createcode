// Package tailnet owns the embedded Tailscale (tsnet) node used by
// `createcode serve --tailscale`. It keeps tsnet types out of the server's API:
// callers see an Identity, a TLS listener and a close method.
package tailnet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"

	"tailscale.com/client/local"
	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/tsnet"
)

// Config configures the embedded node. Logf receives user-facing log lines such
// as the interactive login URL; the auth key is never logged.
type Config struct {
	Hostname string
	Dir      string
	Logf     func(string, ...any)
}

// Identity is the WhoIs result for one tailnet request. It never comes from
// request headers.
type Identity struct {
	LoginName   string
	DisplayName string
	NodeName    string
	Tagged      bool
	SharedIn    bool
}

// Node is a running tsnet node.
type Node struct {
	srv *tsnet.Server
	lc  *local.Client
}

// Start brings up the embedded node and returns it ready to listen. The auth
// key is read from TS_AUTHKEY and never logged; without it tsnet prints the
// interactive login URL through cfg.Logf.
func Start(ctx context.Context, cfg Config) (*Node, error) {
	srv := &tsnet.Server{
		Hostname: cfg.Hostname,
		Dir:      cfg.Dir,
		AuthKey:  os.Getenv("TS_AUTHKEY"),
		// Verbose backend logs are discarded; only user-facing lines reach the
		// operator.
		Logf:     func(string, ...any) {},
		UserLogf: cfg.Logf,
	}
	lc, err := srv.LocalClient()
	if err != nil {
		_ = srv.Close()
		return nil, fmt.Errorf("tailnet local client: %w", err)
	}
	if _, err := srv.Up(ctx); err != nil {
		_ = srv.Close()
		return nil, fmt.Errorf("tailnet up: %w", err)
	}
	return &Node{srv: srv, lc: lc}, nil
}

// ListenTLS returns the tailnet HTTPS listener.
func (n *Node) ListenTLS() (net.Listener, error) {
	return n.srv.ListenTLS("tcp", ":443")
}

// CertDomains returns the DNS names for which the tailnet can serve a
// certificate.
func (n *Node) CertDomains(ctx context.Context) ([]string, error) {
	st, err := n.lc.Status(ctx)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, errors.New("tailnet status unavailable")
	}
	return append([]string(nil), st.CertDomains...), nil
}

// SelfLogin returns the login that owns this node and whether it is tagged. A
// tagged node has no human owner, so the login may be empty.
func (n *Node) SelfLogin(ctx context.Context) (login string, tagged bool, err error) {
	st, err := n.lc.Status(ctx)
	if err != nil {
		return "", false, err
	}
	if st == nil || st.Self == nil {
		return "", false, errors.New("tailnet identity unavailable")
	}
	tagged = st.Self.Tags != nil && st.Self.Tags.Len() > 0
	if tagged {
		return "", true, nil
	}
	profile, ok := st.User[st.Self.UserID]
	if !ok {
		return "", false, errors.New("tailnet identity unavailable")
	}
	return profile.LoginName, false, nil
}

// WhoIs resolves the identity that owns a remote address on the tailnet.
func (n *Node) WhoIs(ctx context.Context, remoteAddr string) (Identity, error) {
	resp, err := n.lc.WhoIs(ctx, remoteAddr)
	if err != nil {
		return Identity{}, err
	}
	return identityFromWhoIs(resp)
}

// identityFromWhoIs maps a WhoIs response to an Identity. It is pure so the
// mapping rules can be unit-tested without a running tailnet.
func identityFromWhoIs(resp *apitype.WhoIsResponse) (Identity, error) {
	if resp == nil || resp.Node == nil || resp.UserProfile == nil {
		return Identity{}, errors.New("tailnet WhoIs returned no node or user profile")
	}
	name := resp.Node.Name
	if resp.Node.ComputedName != "" {
		name = resp.Node.ComputedName
	}
	return Identity{
		LoginName:   resp.UserProfile.LoginName,
		DisplayName: resp.UserProfile.DisplayName,
		NodeName:    name,
		Tagged:      len(resp.Node.Tags) > 0,
		SharedIn:    resp.Node.Sharer != 0,
	}, nil
}

// Close shuts the embedded node down.
func (n *Node) Close() error {
	if n == nil || n.srv == nil {
		return nil
	}
	return n.srv.Close()
}
