package tool

import (
	"context"
	"net/http"
	"net/url"

	"github.com/nemuio-o/createcode/internal/netguard"
)

// GuardURL is the package-local entry point for the shared outbound URL guard.
func GuardURL(ctx context.Context, raw string, allowDomains []string, allowPrivate bool) (*url.URL, error) {
	return netguard.GuardURL(ctx, raw, allowDomains, allowPrivate)
}

// SafeHTTPClient is the package-local entry point for the shared outbound
// client.
func SafeHTTPClient(allowPrivate bool) *http.Client {
	return netguard.SafeHTTPClient(allowPrivate)
}
