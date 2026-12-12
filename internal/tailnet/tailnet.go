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

type Config struct {
	Hostname string
	Dir      string
	Logf     func(string, ...any)
}

type Identity struct {
	LoginName   string
	DisplayName string
	NodeName    string
	Tagged      bool
	SharedIn    bool
}

type Node struct {
	srv *tsnet.Server
	lc  *local.Client
}

func Start(ctx context.Context, cfg Config) (*Node, error) {
	srv := &tsnet.Server{
		Hostname: cfg.Hostname,
		Dir:      cfg.Dir,
		AuthKey:  os.Getenv("TS_AUTHKEY"),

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

func (n *Node) ListenTLS() (net.Listener, error) {
	return n.srv.ListenTLS("tcp", ":443")
}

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

func (n *Node) WhoIs(ctx context.Context, remoteAddr string) (Identity, error) {
	resp, err := n.lc.WhoIs(ctx, remoteAddr)
	if err != nil {
		return Identity{}, err
	}
	return identityFromWhoIs(resp)
}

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

func (n *Node) Close() error {
	if n == nil || n.srv == nil {
		return nil
	}
	return n.srv.Close()
}
