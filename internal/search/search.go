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

// HTTPError reports a non-2xx answer from a search service without carrying
// the request's key or body.
type HTTPError struct {
	Provider string
	Status   int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("%s search returned HTTP %d", e.Provider, e.Status)
}

// Service is a web search provider the user can select and give a key.
type Service struct {
	ID     string
	KeyURL string
}

func (s Service) KeyName() string { return "search-" + s.ID }

func Services() []Service {
	return []Service{
		{ID: "brave", KeyURL: "https://api-dashboard.search.brave.com/app/keys"},
		{ID: "tavily", KeyURL: "https://app.tavily.com/home"},
		{ID: "exa", KeyURL: "https://dashboard.exa.ai/api-keys"},
		{ID: "serper", KeyURL: "https://serper.dev/api-key"},
	}
}

func FindService(id string) (Service, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, s := range Services() {
		if s.ID == id {
			return s, true
		}
	}
	return Service{}, false
}

// ServiceBaseURLs holds the endpoints of the keyed services. Tests replace
// entries so checks can run against a local server.
var ServiceBaseURLs = map[string]string{
	"exa":    "https://api.exa.ai/search",
	"tavily": "https://api.tavily.com/search",
	"brave":  "https://api.search.brave.com/res/v1/web/search",
	"serper": "https://google.serper.dev/search",
}

var serviceEnvVars = map[string]string{
	"exa":    "EXA_API_KEY",
	"tavily": "TAVILY_API_KEY",
	"brave":  "BRAVE_API_KEY",
	"serper": "SERPER_API_KEY",
}

func serviceEnvKey(id string) string {
	name := serviceEnvVars[strings.ToLower(strings.TrimSpace(id))]
	if name == "" {
		return ""
	}
	return strings.TrimSpace(os.Getenv(name))
}

func savedServiceKey(id string) string {
	svc, ok := FindService(id)
	if !ok {
		return ""
	}
	keys, err := config.KeyPool(svc.KeyName())
	if err != nil || len(keys) == 0 {
		return ""
	}
	return strings.TrimSpace(keys[0])
}

func serviceKey(id string) string {
	if key := serviceEnvKey(id); key != "" {
		return key
	}
	return savedServiceKey(id)
}

func ServiceKey(id string) string { return serviceKey(id) }

func ServiceKeySource(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if serviceEnvKey(id) != "" {
		return "environment"
	}
	if savedServiceKey(id) != "" {
		return "saved"
	}
	return ""
}

func SearxngBaseURL(dir string) string {
	if base := strings.TrimSpace(os.Getenv("SEARXNG_URL")); base != "" {
		return base
	}
	return strings.TrimSpace(config.SearxngURL(dir))
}

func FromEnv() (Provider, error) {
	envKind := strings.ToLower(strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_PROVIDER")))
	lang := strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_LANG"))
	country := strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_COUNTRY"))
	if envKind == "" {
		saved := strings.ToLower(strings.TrimSpace(config.UserSearchProvider()))
		if saved == "" || saved == "searxng" {
			// SearXNG is the default: a saved address is enough to turn search on.
			base := SearxngBaseURL("")
			if base == "" {
				return nil, nil
			}
			return &searxngProvider{baseURL: strings.TrimRight(base, "/") + "/search", lang: lang, country: country}, nil
		}
		if _, ok := FindService(saved); !ok {
			return nil, fmt.Errorf("unknown search.provider %q: supported values are brave, tavily, exa, serper, searxng", saved)
		}
		key := serviceKey(saved)
		if key == "" {
			return nil, fmt.Errorf("search.provider=%s requires an API key; save its key in Settings > Web search", saved)
		}
		return newServiceProvider(saved, key, lang, country)
	}
	kind := envKind
	switch kind {
	case "exa":
		key := serviceKey(kind)
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=exa requires EXA_API_KEY")
		}
		return newServiceProvider(kind, key, lang, country)
	case "tavily":
		key := serviceKey(kind)
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=tavily requires TAVILY_API_KEY")
		}
		return newServiceProvider(kind, key, lang, country)
	case "brave":
		key := serviceKey(kind)
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=brave requires BRAVE_API_KEY")
		}
		return newServiceProvider(kind, key, lang, country)
	case "serper":
		key := serviceKey(kind)
		if key == "" {
			return nil, fmt.Errorf("CREATECODE_SEARCH_PROVIDER=serper requires SERPER_API_KEY")
		}
		return newServiceProvider(kind, key, lang, country)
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

// NewService builds one keyed service provider for checks.
func NewService(id, key string) (Provider, error) {
	svc, ok := FindService(id)
	if !ok {
		return nil, fmt.Errorf("unknown search service %q", id)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, fmt.Errorf("search service %q requires an API key; save its key in Settings > Web search", svc.ID)
	}
	lang := strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_LANG"))
	country := strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_COUNTRY"))
	return newServiceProvider(svc.ID, key, lang, country)
}

func newServiceProvider(id, key, lang, country string) (Provider, error) {
	baseURL := ServiceBaseURLs[id]
	switch id {
	case "exa":
		return &exaProvider{baseURL: baseURL, apiKey: key, lang: lang, country: country}, nil
	case "tavily":
		return &tavilyProvider{baseURL: baseURL, apiKey: key, lang: lang, country: country}, nil
	case "brave":
		return &braveProvider{baseURL: baseURL, apiKey: key, lang: lang, country: country}, nil
	case "serper":
		return &serperProvider{baseURL: baseURL, apiKey: key, lang: lang, country: country}, nil
	default:
		return nil, fmt.Errorf("unknown search service %q", id)
	}
}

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
		return &exaProvider{baseURL: defaultURL(baseURL, ServiceBaseURLs["exa"]), apiKey: apiKey, lang: lang, country: country}, nil
	case "tavily":
		if apiKey == "" {
			return nil, fmt.Errorf("search provider %q requires apiKey", name)
		}
		return &tavilyProvider{baseURL: defaultURL(baseURL, ServiceBaseURLs["tavily"]), apiKey: apiKey, lang: lang, country: country}, nil
	case "brave":
		if apiKey == "" {
			return nil, fmt.Errorf("search provider %q requires apiKey", name)
		}
		return &braveProvider{baseURL: defaultURL(baseURL, ServiceBaseURLs["brave"]), apiKey: apiKey, lang: lang, country: country}, nil
	case "serper":
		if apiKey == "" {
			return nil, fmt.Errorf("search provider %q requires apiKey", name)
		}
		return &serperProvider{baseURL: defaultURL(baseURL, ServiceBaseURLs["serper"]), apiKey: apiKey, lang: lang, country: country}, nil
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
		return nil, &HTTPError{Provider: p.name, Status: resp.StatusCode}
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
		return &HTTPError{Provider: provider, Status: resp.StatusCode}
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
