// Package netguard holds the SSRF guard shared by webfetch and configured
// HTTP tools.
package netguard

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const (
	requestTimeout = 20 * time.Second
	maxRedirects   = 5
)

type allowDomainsKey struct{}

// WithAllowDomains carries the allowed host list into redirect checks, which
// only receive the request context.
func WithAllowDomains(ctx context.Context, domains []string) context.Context {
	if len(domains) == 0 {
		return ctx
	}
	return context.WithValue(ctx, allowDomainsKey{}, domains)
}

func allowDomainsFrom(ctx context.Context) []string {
	domains, _ := ctx.Value(allowDomainsKey{}).([]string)
	return domains
}

// HostAllowed reports whether host equals an allowDomains entry or is a
// subdomain of one.
func HostAllowed(host string, allowDomains []string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, entry := range allowDomains {
		entry = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(entry), "."))
		if entry == "" {
			continue
		}
		if host == entry || strings.HasSuffix(host, "."+entry) {
			return true
		}
	}
	return false
}

// GuardURL validates a URL against the scheme, domain and resolved-address
// rules used for outbound requests.
func GuardURL(ctx context.Context, raw string, allowDomains []string, allowPrivate bool) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("url is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("url scheme must be http or https, got %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("url has no host: %s", raw)
	}
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	if name == "localhost" {
		return nil, fmt.Errorf("refusing to fetch %s: localhost is not a public host", host)
	}
	if len(allowDomains) > 0 && !HostAllowed(name, allowDomains) {
		return nil, fmt.Errorf("refusing to fetch %s: host is not covered by allowDomains", host)
	}
	if allowPrivate {
		return u, nil
	}
	if err := checkResolved(ctx, name, host); err != nil {
		return nil, err
	}
	return u, nil
}

func checkResolved(ctx context.Context, name, host string) error {
	var ips []net.IP
	if ip := net.ParseIP(name); ip != nil {
		ips = []net.IP{ip}
	} else {
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, name)
		if err != nil {
			return fmt.Errorf("cannot resolve host %s: %w", host, err)
		}
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	if len(ips) == 0 {
		return fmt.Errorf("cannot resolve host %s", host)
	}
	for _, ip := range ips {
		if nonPublicIP(ip) {
			return fmt.Errorf("refusing to fetch %s: resolves to non-public address %s", host, ip)
		}
	}
	return nil
}

// SafeHTTPClient returns a client with the shared timeout and redirect guard.
// AllowPrivate exists only for tests and local use; production callers pass
// false.
func SafeHTTPClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		dialer.Control = blockNonPublicDial
	}
	return &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          4,
			IdleConnTimeout:       30 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if req.URL == nil {
				return fmt.Errorf("redirect blocked: missing target url")
			}
			_, err := GuardURL(req.Context(), req.URL.String(), allowDomainsFrom(req.Context()), allowPrivate)
			if err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}
}

func blockNonPublicDial(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("refusing to connect to %q: %w", address, err)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("refusing to connect to unresolved address %q", address)
	}
	if nonPublicIP(ip) {
		return fmt.Errorf("refusing to connect to non-public address %s", ip)
	}
	return nil
}

func nonPublicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	for _, cidr := range nonPublicCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

var nonPublicCIDRs = mustCIDRs("100.64.0.0/10", "198.18.0.0/15")

func mustCIDRs(raw ...string) []*net.IPNet {
	nets := make([]*net.IPNet, 0, len(raw))
	for _, s := range raw {
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			panic("invalid non-public cidr: " + s)
		}
		nets = append(nets, n)
	}
	return nets
}
