package tool

import (
	"context"
	"net/http"
	"net/url"

	"github.com/nemuio-o/createcode/internal/netguard"
)

func GuardURL(ctx context.Context, raw string, allowDomains []string, allowPrivate bool) (*url.URL, error) {
	return netguard.GuardURL(ctx, raw, allowDomains, allowPrivate)
}

func SafeHTTPClient(allowPrivate bool) *http.Client {
	return netguard.SafeHTTPClient(allowPrivate)
}
