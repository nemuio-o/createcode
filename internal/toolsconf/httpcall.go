package toolsconf

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/netguard"
)

// HTTPCall is the declarative request shape shared by configured tools and the
// generic search provider.
type HTTPCall struct {
	Method       string
	URL          string
	Body         string
	Query        map[string]string
	Headers      map[string]string
	AllowDomains []string
	AllowPrivate bool
}

var placeholderRe = regexp.MustCompile(`\{\{([A-Za-z0-9_]+)\}\}`)

// Request expands the templates and builds a guarded request. URL values are
// escaped, query values are escaped once by Encode, body values are JSON-escaped
// and header values are substituted verbatim.
func (c HTTPCall) Request(ctx context.Context, values map[string]string) (*http.Request, error) {
	method := strings.ToUpper(strings.TrimSpace(c.Method))
	if method == "" {
		method = http.MethodGet
	}
	rawURL, err := expand(c.URL, values, url.QueryEscape)
	if err != nil {
		return nil, err
	}
	u, err := netguard.GuardURL(ctx, rawURL, c.AllowDomains, c.AllowPrivate)
	if err != nil {
		return nil, err
	}
	if len(c.Query) > 0 {
		q := u.Query()
		for _, key := range sortedStringKeys(c.Query) {
			value, err := expand(c.Query[key], values, nil)
			if err != nil {
				return nil, err
			}
			q.Set(key, value)
		}
		u.RawQuery = q.Encode()
	}
	var body io.Reader
	if c.Body != "" {
		expanded, err := expand(c.Body, values, jsonEscape)
		if err != nil {
			return nil, err
		}
		body = strings.NewReader(expanded)
	}
	req, err := http.NewRequestWithContext(netguard.WithAllowDomains(ctx, c.AllowDomains), method, u.String(), body)
	if err != nil {
		return nil, err
	}
	for _, key := range sortedStringKeys(c.Headers) {
		value, err := expand(c.Headers[key], values, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set(key, value)
	}
	return req, nil
}

func expand(tmpl string, values map[string]string, escape func(string) string) (string, error) {
	var firstErr error
	out := placeholderRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		name := match[2 : len(match)-2]
		value, ok := values[name]
		if !ok {
			if firstErr == nil {
				firstErr = fmt.Errorf("missing value for %s", match)
			}
			return match
		}
		if escape == nil {
			return value
		}
		return escape(value)
	})
	return out, firstErr
}

func jsonEscape(s string) string {
	q := strconv.Quote(s)
	return q[1 : len(q)-1]
}

func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
