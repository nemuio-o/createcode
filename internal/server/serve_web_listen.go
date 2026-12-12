package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/tailnet"
)

const certificateTransparencyNotice = "Tailscale HTTPS certificates are published in public Certificate Transparency logs, so the machine and tailnet names in the certificate domain become public. Do not use a hostname that contains a person's name, a client, a project, or anything secret."

type tailscaleOptions struct {
	enabled  bool
	hostname string
	allow    string
	dir      string
}

func defaultTailscaleDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, "CreateCode", "tsnet")
}

func validateTailnetHostname(host string) error {
	if host == "" {
		return errors.New("--tailscale-hostname must not be empty")
	}
	if len(host) > 63 {
		return errors.New("--tailscale-hostname must be at most 63 characters")
	}
	if host[0] == '-' || host[len(host)-1] == '-' {
		return errors.New("--tailscale-hostname must not start or end with a hyphen")
	}
	for _, r := range host {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return fmt.Errorf("--tailscale-hostname %q must contain only lowercase letters, digits and hyphens", host)
	}
	return nil
}

func parseTailnetAllow(raw string) map[string]bool {
	allow := map[string]bool{}
	for _, login := range strings.Split(raw, ",") {
		if login = strings.TrimSpace(login); login != "" {
			allow[login] = true
		}
	}
	return allow
}

func resolveTailnetAllow(raw, selfLogin string, tagged bool) (map[string]bool, error) {
	allow := parseTailnetAllow(raw)
	if len(allow) > 0 {
		return allow, nil
	}
	if tagged {
		return nil, errors.New("--tailscale on a tagged node requires --tailscale-allow (a tagged node has no user login to default to)")
	}
	if strings.TrimSpace(selfLogin) == "" {
		return nil, errors.New("--tailscale could not determine the tailnet owner login; set --tailscale-allow")
	}
	return map[string]bool{selfLogin: true}, nil
}

type tsnetWhoIs struct {
	node *tailnet.Node
}

func (a tsnetWhoIs) WhoIs(ctx context.Context, remoteAddr string) (tailnetIdentity, error) {
	identity, err := a.node.WhoIs(ctx, remoteAddr)
	if err != nil {
		return tailnetIdentity{}, err
	}
	return tailnetIdentity{
		LoginName:   identity.LoginName,
		DisplayName: identity.DisplayName,
		NodeName:    identity.NodeName,
		Tagged:      identity.Tagged,
		SharedIn:    identity.SharedIn,
	}, nil
}

type shutdownGroup []shutdownable

func (g shutdownGroup) Shutdown(ctx context.Context) error {
	var errs []error
	for _, srv := range g {
		if err := srv.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (g shutdownGroup) Close() error {
	var errs []error
	for _, srv := range g {
		if err := srv.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *server) tailnetListenerHandler(api http.Handler, allow map[string]bool, whois tailnetWhoIs, domains []string) http.Handler {
	return tailnetGate(allow, whois, domains)(s.webCoreHandler(api))
}

func tailnetUserLogf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, strings.TrimRight(format, "\n")+"\n", args...)
}
