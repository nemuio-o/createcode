// Package search defines pluggable web search providers.
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/netguard"
	"github.com/nemuio-o/createcode/internal/toolsconf"
)

const (
	defaultLimit  = 5
	maxLimit      = 10
	searchTimeout = 20 * time.Second
	maxBodyBytes  = 1_000_000
)

type Result struct {
	Title   string
	URL     string
	Snippet string
}

type Provider interface {
	Name() string
	Search(ctx context.Context, query string, limit int) ([]Result, error)
}

var httpClient = &http.Client{Timeout: searchTimeout}

// SearxngBaseURL returns the SearXNG instance URL. The SEARXNG_URL environment
// variable wins; when it is empty the searxngURL setting for dir is used.
func SearxngBaseURL(dir string) string {
	if base := strings.TrimSpace(os.Getenv("SEARXNG_URL")); base != "" {
		return base
	}
	return strings.TrimSpace(config.SearxngURL(dir))
}

func FromEnv() (Provider, error) {
	kind := strings.ToLower(strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_PROVIDER")))
	lang := strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_LANG"))
	country := strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_COUNTRY"))
	switch kind {
	case "":
		return nil, nil
	case "exa":
		key := strings.TrimSpace(os.Getenv("EXA_API_KEY"))
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=exa requires EXA_API_KEY")
		}
		return &exaProvider{baseURL: "https://api.exa.ai/search", apiKey: key, lang: lang, country: country}, nil
	case "tavily":
		key := strings.TrimSpace(os.Getenv("TAVILY_API_KEY"))
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=tavily requires TAVILY_API_KEY")
		}
		return &tavilyProvider{baseURL: "https://api.tavily.com/search", apiKey: key, lang: lang, country: country}, nil
	case "brave":
		key := strings.TrimSpace(os.Getenv("BRAVE_API_KEY"))
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=brave requires BRAVE_API_KEY")
		}
		return &braveProvider{baseURL: "https://api.search.brave.com/res/v1/web/search", apiKey: key, lang: lang, country: country}, nil
	case "serper":
		key := strings.TrimSpace(os.Getenv("SERPER_API_KEY"))
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=serper requires SERPER_API_KEY")
		}
		return &serperProvider{baseURL: "https://google.serper.dev/search", apiKey: key, lang: lang, country: country}, nil
	case "searxng":
		base := SearxngBaseURL("")
		if base == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=searxng requires SEARXNG_URL or a searxngURL setting")
		}
		return &searxngProvider{baseURL: strings.TrimRight(base, "/") + "/search", lang: lang, country: country}, nil
	case "deepseek":
		key := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=deepseek requires DEEPSEEK_API_KEY")
		}
		return &deepseekProvider{baseURL: "https://api.deepseek.com/v1/tools/search", apiKey: key}, nil
	default:
		return nil, fmt.Errorf("unknown CREATECODE_SEARCH_PROVIDER %q: supported values are exa, tavily, brave, serper, searxng, deepseek", kind)
	}
}

// FromToolsConfig builds the provider selected for agent, falling back to the
// global tools.json provider. A missing selection returns (nil, nil).
func FromToolsConfig(tc toolsconf.Config, agent string) (Provider, error) {
	name := ""
	if a, ok := tc.Agents[agent]; ok {
		name = strings.TrimSpace(a.Search)
	}
	if name == "" {
		name = strings.TrimSpace(tc.Search.Provider)
	}
	if name == "" {
		return nil, nil
	}
	p, ok := tc.Providers[name]
	if !ok {
		return nil, fmt.Errorf("search provider %q is not configured", name)
	}
	kind := strings.ToLower(strings.TrimSpace(p.Type))
	lang := strings.TrimSpace(p.Lang)
	country := strings.TrimSpace(p.Country)
	baseURL := strings.TrimSpace(p.URL)
	apiKey := strings.TrimSpace(p.APIKey)
	switch kind {
	case "exa":
		if apiKey == "" {
			return nil, fmt.Errorf("search provider %q requires apiKey", name)
		}
		return &exaProvider{baseURL: defaultURL(baseURL, "https://api.exa.ai/search"), apiKey: apiKey, lang: lang, country: country}, nil
	case "tavily":
		if apiKey == "" {
			return nil, fmt.Errorf("search provider %q requires apiKey", name)
		}
		return &tavilyProvider{baseURL: defaultURL(baseURL, "https://api.tavily.com/search"), apiKey: apiKey, lang: lang, country: country}, nil
	case "brave":
		if apiKey == "" {
			return nil, fmt.Errorf("search provider %q requires apiKey", name)
		}
		return &braveProvider{baseURL: defaultURL(baseURL, "https://api.search.brave.com/res/v1/web/search"), apiKey: apiKey, lang: lang, country: country}, nil
	case "serper":
		if apiKey == "" {
			return nil, fmt.Errorf("search provider %q requires apiKey", name)
		}
		return &serperProvider{baseURL: defaultURL(baseURL, "https://google.serper.dev/search"), apiKey: apiKey, lang: lang, country: country}, nil
	case "searxng":
		if baseURL == "" {
			return nil, fmt.Errorf("search provider %q requires url", name)
		}
		return &searxngProvider{baseURL: strings.TrimRight(baseURL, "/") + "/search", lang: lang, country: country}, nil
	case "deepseek":
		if apiKey == "" {
			return nil, fmt.Errorf("search provider %q requires apiKey", name)
		}
		return &deepseekProvider{baseURL: defaultURL(baseURL, "https://api.deepseek.com/v1/tools/search"), apiKey: apiKey}, nil
	case "http":
		if strings.TrimSpace(p.Results.Path) == "" || strings.TrimSpace(p.Results.Title) == "" || strings.TrimSpace(p.Results.URL) == "" {
			return nil, fmt.Errorf("search provider %q requires results.path, results.title and results.url", name)
		}
		return &httpProvider{
			name: name,
			call: toolsconf.HTTPCall{
				Method:       p.Method,
				URL:          p.URL,
				Query:        p.Query,
				Headers:      p.Headers,
				AllowDomains: p.AllowDomains,
			},
			results: p.Results,
		}, nil
	case "":
		return nil, fmt.Errorf("search provider %q requires type", name)
	default:
		return nil, fmt.Errorf("search provider %q has unknown type %q", name, p.Type)
	}
}

func defaultURL(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

type httpProvider struct {
	name    string
	call    toolsconf.HTTPCall
	results toolsconf.ResultsConfig
}

func (p *httpProvider) Name() string { return p.name }

func (p *httpProvider) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	limit = clampLimit(limit)
	req, err := p.call.Request(ctx, map[string]string{
		"query": query,
		"limit": strconv.Itoa(limit),
	})
	if err != nil {
		return nil, err
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	resp, err := netguard.SafeHTTPClient(p.call.AllowPrivate).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%s search returned HTTP %d", p.name, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBodyBytes {
		return nil, fmt.Errorf("%s search response exceeded %d bytes", p.name, maxBodyBytes)
	}
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("%s search returned invalid JSON: %w", p.name, err)
	}
	items, err := resultsAt(root, p.results.Path)
	if err != nil {
		return nil, fmt.Errorf("%s search: %w", p.name, err)
	}
	results := make([]Result, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		results = append(results, Result{
			Title:   stringField(m, p.results.Title),
			URL:     stringField(m, p.results.URL),
			Snippet: stringField(m, p.results.Snippet),
		})
	}
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func resultsAt(root any, path string) ([]any, error) {
	cur := root
	if path = strings.TrimSpace(path); path != "" {
		for _, part := range strings.Split(path, ".") {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("results.path %q not found", path)
			}
			cur, ok = m[part]
			if !ok {
				return nil, fmt.Errorf("results.path %q not found", path)
			}
		}
	}
	items, ok := cur.([]any)
	if !ok {
		return nil, fmt.Errorf("results.path %q is not an array", path)
	}
	return items, nil
}

func stringField(m map[string]any, key string) string {
	if key == "" {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func clampLimit(n int) int {
	if n <= 0 {
		return defaultLimit
	}
	if n > maxLimit {
		return maxLimit
	}
	return n
}

func doJSON(req *http.Request, provider string, out any) error {
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "createcode/1.0")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%s search returned HTTP %d", provider, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxBodyBytes {
		return fmt.Errorf("%s search response exceeded %d bytes", provider, maxBodyBytes)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s search returned invalid JSON: %w", provider, err)
	}
	return nil
}

type exaProvider struct {
	baseURL string
	apiKey  string
	lang    string
	country string
}

func (p *exaProvider) Name() string { return "exa" }

func (p *exaProvider) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	payload := map[string]any{"query": query, "numResults": clampLimit(limit)}
	if p.country != "" {
		payload["userLocation"] = p.country
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", p.apiKey)
	var out struct {
		Results []struct {
			Title string `json:"title"`
			URL   string `json:"url"`
			Text  string `json:"text"`
		} `json:"results"`
	}
	if err := doJSON(req, p.Name(), &out); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(out.Results))
	for _, r := range out.Results {
		results = append(results, Result{Title: r.Title, URL: r.URL, Snippet: r.Text})
	}
	return results, nil
}

type tavilyProvider struct {
	baseURL string
	apiKey  string
	lang    string
	country string
}

func (p *tavilyProvider) Name() string { return "tavily" }

func (p *tavilyProvider) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	payload := map[string]any{"api_key": p.apiKey, "query": query, "max_results": clampLimit(limit)}
	if p.country != "" {
		payload["country"] = p.country
	}
	if p.lang != "" {
		payload["language"] = p.lang
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := doJSON(req, p.Name(), &out); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(out.Results))
	for _, r := range out.Results {
		results = append(results, Result{Title: r.Title, URL: r.URL, Snippet: r.Content})
	}
	return results, nil
}

type braveProvider struct {
	baseURL string
	apiKey  string
	lang    string
	country string
}

func (p *braveProvider) Name() string { return "brave" }

func (p *braveProvider) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	u, err := url.Parse(p.baseURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("count", strconv.Itoa(clampLimit(limit)))
	if p.country != "" {
		q.Set("country", p.country)
	}
	if p.lang != "" {
		q.Set("search_lang", p.lang)
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", p.apiKey)
	var out struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := doJSON(req, p.Name(), &out); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(out.Web.Results))
	for _, r := range out.Web.Results {
		results = append(results, Result{Title: r.Title, URL: r.URL, Snippet: r.Description})
	}
	return results, nil
}

type serperProvider struct {
	baseURL string
	apiKey  string
	lang    string
	country string
}

func (p *serperProvider) Name() string { return "serper" }

func (p *serperProvider) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	payload := map[string]any{"q": query, "num": clampLimit(limit)}
	if p.country != "" {
		payload["gl"] = p.country
	}
	if p.lang != "" {
		payload["hl"] = p.lang
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-KEY", p.apiKey)
	var out struct {
		Organic []struct {
			Title   string `json:"title"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
		} `json:"organic"`
	}
	if err := doJSON(req, p.Name(), &out); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(out.Organic))
	for _, r := range out.Organic {
		results = append(results, Result{Title: r.Title, URL: r.Link, Snippet: r.Snippet})
	}
	return results, nil
}

type searxngProvider struct {
	baseURL string
	lang    string
	country string
}

func (p *searxngProvider) Name() string { return "searxng" }

func (p *searxngProvider) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	u, err := url.Parse(p.baseURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("format", "json")
	if p.lang != "" {
		q.Set("language", p.lang)
	}
	limit = clampLimit(limit)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	var out struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := doJSON(req, p.Name(), &out); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(out.Results))
	for _, r := range out.Results {
		results = append(results, Result{Title: r.Title, URL: r.URL, Snippet: r.Content})
	}
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

type deepseekProvider struct {
	baseURL string
	apiKey  string
}

func (p *deepseekProvider) Name() string { return "deepseek" }

func (p *deepseekProvider) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	limit = clampLimit(limit)
	payload := map[string]any{"query": query, "count": limit}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	var out struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Snippet string `json:"snippet"`
			Summary string `json:"summary"`
		} `json:"results"`
	}
	if err := doJSON(req, p.Name(), &out); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(out.Results))
	for _, r := range out.Results {
		snippet := r.Snippet
		if snippet == "" {
			snippet = r.Summary
		}
		results = append(results, Result{Title: r.Title, URL: r.URL, Snippet: snippet})
	}
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}
