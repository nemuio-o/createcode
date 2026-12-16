package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

// customHTTPClient reaches local services too, but never follows a redirect to
// another scheme or host: a key must not travel there.
var customHTTPClient = &http.Client{
	Timeout: searchTimeout,
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) == 0 {
			return nil
		}
		if len(via) >= 5 {
			return fmt.Errorf("stopped after 5 redirects")
		}
		origin := via[0].URL
		if !strings.EqualFold(req.URL.Scheme, origin.Scheme) || !strings.EqualFold(req.URL.Host, origin.Host) {
			return fmt.Errorf("refusing to follow a redirect to another host")
		}
		return nil
	},
}

// cleanCustomError strips the request URL from transport errors, which can hold
// the key when it travels as a query parameter.
func cleanCustomError(provider string, err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s search timed out: %w", provider, context.DeadlineExceeded)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%s search cancelled: %w", provider, context.Canceled)
	}
	return fmt.Errorf("%s search failed: %w", provider, err)
}

func newCustomProvider(c config.CustomSearch, name, key, lang, country string) (Provider, error) {
	switch c.Format {
	case "json":
		return &jsonProvider{custom: c, apiKey: key, lang: lang, country: country}, nil
	case "searxng":
		return &searxngProvider{baseURL: c.URL + "/search", name: name, custom: true, lang: lang, country: country}, nil
	case "brave":
		return &braveProvider{baseURL: c.URL, name: name, apiKey: key, custom: true, lang: lang, country: country}, nil
	case "tavily":
		return &tavilyProvider{baseURL: c.URL, name: name, apiKey: key, custom: true, lang: lang, country: country}, nil
	case "exa":
		return &exaProvider{baseURL: c.URL, name: name, apiKey: key, custom: true, lang: lang, country: country}, nil
	case "serper":
		return &serperProvider{baseURL: c.URL, name: name, apiKey: key, custom: true, lang: lang, country: country}, nil
	default:
		return nil, fmt.Errorf("search service %q has unknown format %q", name, c.Format)
	}
}

// jsonProvider calls any JSON search API the user described.
type jsonProvider struct {
	custom  config.CustomSearch
	apiKey  string
	lang    string
	country string
}

func (p *jsonProvider) Name() string {
	if p.custom.Name != "" {
		return p.custom.Name
	}
	return "search"
}

func (p *jsonProvider) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	limit = clampLimit(limit)
	c := p.custom
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, &FormatError{Provider: p.Name(), Err: errors.New("the URL could not be used")}
	}
	q := u.Query()
	key := effectiveKey(p.apiKey, c.URL, true)
	if c.KeyIn == "query" && key != "" {
		q.Set(c.KeyName, key)
	}
	method := strings.ToUpper(c.Method)
	if method == "" {
		method = http.MethodGet
	}
	var req *http.Request
	if method == http.MethodPost {
		u.RawQuery = q.Encode()
		body, marshalErr := json.Marshal(map[string]any{c.QueryParam: query})
		if marshalErr != nil {
			return nil, marshalErr
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	} else {
		q.Set(c.QueryParam, query)
		u.RawQuery = q.Encode()
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	}
	if err != nil {
		return nil, &FormatError{Provider: p.Name(), Err: errors.New("the request could not be built")}
	}
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.KeyIn == "header" && key != "" {
		value := key
		if strings.EqualFold(c.KeyName, "Authorization") && !strings.ContainsAny(key, " \t") {
			value = "Bearer " + key
		}
		req.Header.Set(c.KeyName, value)
	}

	resp, err := customHTTPClient.Do(req)
	if err != nil {
		return nil, cleanCustomError(p.Name(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &HTTPError{Provider: p.Name(), Status: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBodyBytes {
		return nil, fmt.Errorf("%s search response exceeded %d bytes", p.Name(), maxBodyBytes)
	}
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, &FormatError{Provider: p.Name(), Err: err}
	}
	path := c.ResultsPath
	if path == "." {
		path = ""
	}
	items, err := resultsAt(root, path)
	if err != nil {
		return nil, &FormatError{Provider: p.Name(), Err: err}
	}
	results := make([]Result, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		link := dottedField(m, c.URLField)
		if link == "" {
			continue
		}
		results = append(results, Result{
			Title:   dottedField(m, c.TitleField),
			URL:     link,
			Snippet: dottedField(m, c.SnippetField),
		})
		if len(results) >= limit {
			break
		}
	}
	return results, nil
}

func dottedField(m map[string]any, path string) string {
	if path == "" {
		return ""
	}
	var cur any = m
	for _, part := range strings.Split(path, ".") {
		next, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur, ok = next[part]
		if !ok {
			return ""
		}
	}
	s, _ := cur.(string)
	return s
}
