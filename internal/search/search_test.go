package search

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/toolsconf"
)

type capturedRequest struct {
	method string
	path   string
	header string
	body   map[string]any
}

func TestExaSearch(t *testing.T) {
	ch := make(chan capturedRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		ch <- capturedRequest{method: r.Method, path: r.URL.Path, header: r.Header.Get("x-api-key"), body: body}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"Exa Result","url":"https://ex.example/a","text":"exa snippet"}]}`))
	}))
	defer srv.Close()

	p := &exaProvider{baseURL: srv.URL, apiKey: "exa-key"}
	got, err := p.Search(context.Background(), "go search", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	req := <-ch
	if req.method != http.MethodPost || req.path != "/" {
		t.Errorf("request = %s %s, want POST /", req.method, req.path)
	}
	if req.header != "exa-key" {
		t.Errorf("x-api-key = %q, want exa-key", req.header)
	}
	if req.body["query"] != "go search" || req.body["numResults"] != float64(3) {
		t.Errorf("body = %v, want query and numResults=3", req.body)
	}
	if len(got) != 1 || got[0].Title != "Exa Result" || got[0].URL != "https://ex.example/a" || got[0].Snippet != "exa snippet" {
		t.Fatalf("results = %+v", got)
	}
	if p.Name() != "exa" {
		t.Errorf("Name = %q, want exa", p.Name())
	}
}

func TestTavilySearch(t *testing.T) {
	ch := make(chan capturedRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		ch <- capturedRequest{method: r.Method, path: r.URL.Path, body: body}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"Tavily Result","url":"https://tv.example/b","content":"tavily snippet"}]}`))
	}))
	defer srv.Close()

	p := &tavilyProvider{baseURL: srv.URL, apiKey: "tavily-key"}
	got, err := p.Search(context.Background(), "go search", 4)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	req := <-ch
	if req.method != http.MethodPost || req.path != "/" {
		t.Errorf("request = %s %s, want POST /", req.method, req.path)
	}
	if req.body["api_key"] != "tavily-key" || req.body["query"] != "go search" || req.body["max_results"] != float64(4) {
		t.Errorf("body = %v, want api_key, query, max_results=4", req.body)
	}
	if len(got) != 1 || got[0].Title != "Tavily Result" || got[0].URL != "https://tv.example/b" || got[0].Snippet != "tavily snippet" {
		t.Fatalf("results = %+v", got)
	}
	if p.Name() != "tavily" {
		t.Errorf("Name = %q, want tavily", p.Name())
	}
}

func TestBraveSearch(t *testing.T) {
	type braveRequest struct {
		method string
		path   string
		token  string
		query  string
		count  string
	}
	ch := make(chan braveRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ch <- braveRequest{
			method: r.Method,
			path:   r.URL.Path,
			token:  r.Header.Get("X-Subscription-Token"),
			query:  r.URL.Query().Get("q"),
			count:  r.URL.Query().Get("count"),
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"web":{"results":[{"title":"Brave Result","url":"https://br.example/c","description":"brave snippet"}]}}`))
	}))
	defer srv.Close()

	p := &braveProvider{baseURL: srv.URL, apiKey: "brave-key"}
	got, err := p.Search(context.Background(), "go search", 7)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	req := <-ch
	if req.method != http.MethodGet || req.path != "/" {
		t.Errorf("request = %s %s, want GET /", req.method, req.path)
	}
	if req.token != "brave-key" {
		t.Errorf("X-Subscription-Token = %q, want brave-key", req.token)
	}
	if req.query != "go search" || req.count != "7" {
		t.Errorf("query = %q count = %q, want go search and 7", req.query, req.count)
	}
	if len(got) != 1 || got[0].Title != "Brave Result" || got[0].URL != "https://br.example/c" || got[0].Snippet != "brave snippet" {
		t.Fatalf("results = %+v", got)
	}
	if p.Name() != "brave" {
		t.Errorf("Name = %q, want brave", p.Name())
	}
}

func TestSerperSearch(t *testing.T) {
	type serperRequest struct {
		method      string
		path        string
		apiKey      string
		contentType string
		body        map[string]any
	}
	ch := make(chan serperRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		ch <- serperRequest{
			method:      r.Method,
			path:        r.URL.Path,
			apiKey:      r.Header.Get("X-API-KEY"),
			contentType: r.Header.Get("Content-Type"),
			body:        body,
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"organic":[{"title":"Serper Result","link":"https://sp.example/e","snippet":"serper snippet"}]}`))
	}))
	defer srv.Close()

	p := serperFromEnv(t, srv.URL, "ja", "JP")
	got, err := p.Search(context.Background(), "go search", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	req := <-ch
	if req.method != http.MethodPost || req.path != "/" {
		t.Errorf("request = %s %s, want POST /", req.method, req.path)
	}
	if req.apiKey != "serper-key" {
		t.Errorf("X-API-KEY = %q, want serper-key", req.apiKey)
	}
	if req.contentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", req.contentType)
	}
	if req.body["q"] != "go search" || req.body["num"] != float64(3) {
		t.Errorf("body = %v, want q and num=3", req.body)
	}
	if req.body["gl"] != "JP" || req.body["hl"] != "ja" {
		t.Errorf("body = %v, want gl=JP and hl=ja", req.body)
	}
	if len(got) != 1 || got[0].Title != "Serper Result" || got[0].URL != "https://sp.example/e" || got[0].Snippet != "serper snippet" {
		t.Fatalf("results = %+v", got)
	}
	if p.Name() != "serper" {
		t.Errorf("Name = %q, want serper", p.Name())
	}
}

func TestSerperLimitClamping(t *testing.T) {
	cases := []struct {
		in   int
		want float64
	}{
		{0, 5},
		{-3, 5},
		{1, 1},
		{10, 10},
		{99, 10},
	}
	for _, c := range cases {
		ch := make(chan float64, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Num float64 `json:"num"`
			}
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &body)
			ch <- body.Num
			_, _ = w.Write([]byte(`{"organic":[]}`))
		}))
		p := serperFromEnv(t, srv.URL, "", "")
		if _, err := p.Search(context.Background(), "q", c.in); err != nil {
			srv.Close()
			t.Fatalf("limit %d: %v", c.in, err)
		}
		srv.Close()
		if got := <-ch; got != c.want {
			t.Errorf("limit %d sent %v, want %v", c.in, got, c.want)
		}
	}
}

func TestSerperLocalizationUnset(t *testing.T) {
	ch := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		ch <- body
		_, _ = w.Write([]byte(`{"organic":[]}`))
	}))
	defer srv.Close()

	p := serperFromEnv(t, srv.URL, "", "")
	if _, err := p.Search(context.Background(), "go search", 3); err != nil {
		t.Fatalf("Search: %v", err)
	}
	body := <-ch
	for _, key := range []string{"gl", "hl"} {
		if _, ok := body[key]; ok {
			t.Errorf("body = %v, want no %s field", body, key)
		}
	}
}

func serperFromEnv(t *testing.T, baseURL, lang, country string) *serperProvider {
	t.Helper()
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "serper")
	t.Setenv("SERPER_API_KEY", "serper-key")
	t.Setenv("CREATECODE_SEARCH_LANG", lang)
	t.Setenv("CREATECODE_SEARCH_COUNTRY", country)
	p, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	v, ok := p.(*serperProvider)
	if !ok {
		t.Fatalf("FromEnv = %T, want *serperProvider", p)
	}
	v.baseURL = baseURL
	return v
}

func TestFromToolsConfigSerper(t *testing.T) {
	cfg := toolsconf.Config{
		Search: toolsconf.SearchConfig{Provider: "serper"},
		Providers: map[string]toolsconf.ProviderConfig{
			"serper": {Type: "serper", APIKey: "config-key", Lang: "ja", Country: "JP"},
		},
	}
	p, err := FromToolsConfig(cfg, "build")
	if err != nil {
		t.Fatalf("FromToolsConfig: %v", err)
	}
	v, ok := p.(*serperProvider)
	if !ok {
		t.Fatalf("FromToolsConfig = %T, want *serperProvider", p)
	}
	if v.apiKey != "config-key" || v.lang != "ja" || v.country != "JP" {
		t.Errorf("provider = %+v, want apiKey, lang and country from config", v)
	}
	if v.baseURL != "https://google.serper.dev/search" {
		t.Errorf("baseURL = %q, want serper default", v.baseURL)
	}
}

func TestSearXNGSearch(t *testing.T) {
	type searxngRequest struct {
		method string
		path   string
		query  string
		format string
	}
	ch := make(chan searxngRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ch <- searxngRequest{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.Query().Get("q"),
			format: r.URL.Query().Get("format"),
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"SearXNG Result","url":"https://sx.example/d","content":"searxng snippet"}]}`))
	}))
	defer srv.Close()

	p := &searxngProvider{baseURL: srv.URL + "/search"}
	got, err := p.Search(context.Background(), "go search", 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	req := <-ch
	if req.method != http.MethodGet || req.path != "/search" {
		t.Errorf("request = %s %s, want GET /search", req.method, req.path)
	}
	if req.query != "go search" || req.format != "json" {
		t.Errorf("query = %q format = %q, want go search and json", req.query, req.format)
	}
	if len(got) != 1 || got[0].Title != "SearXNG Result" || got[0].URL != "https://sx.example/d" || got[0].Snippet != "searxng snippet" {
		t.Fatalf("results = %+v", got)
	}
	if p.Name() != "searxng" {
		t.Errorf("Name = %q, want searxng", p.Name())
	}
}

func TestLimitClamping(t *testing.T) {
	cases := []struct {
		in   int
		want float64
	}{
		{0, 5},
		{-3, 5},
		{1, 1},
		{3, 3},
		{10, 10},
		{99, 10},
	}
	for _, c := range cases {
		ch := make(chan float64, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				NumResults float64 `json:"numResults"`
			}
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &body)
			ch <- body.NumResults
			_, _ = w.Write([]byte(`{"results":[]}`))
		}))
		p := &exaProvider{baseURL: srv.URL, apiKey: "k"}
		if _, err := p.Search(context.Background(), "q", c.in); err != nil {
			srv.Close()
			t.Fatalf("limit %d: %v", c.in, err)
		}
		srv.Close()
		if got := <-ch; got != c.want {
			t.Errorf("limit %d sent %v, want %v", c.in, got, c.want)
		}
	}
}

func TestEmptyResultsNotError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()

	p := &exaProvider{baseURL: srv.URL, apiKey: "k"}
	got, err := p.Search(context.Background(), "q", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("results = %+v, want none", got)
	}
}

func TestNon2xxErrorRedacted(t *testing.T) {
	const bodyMarker = "response-body-marker"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(bodyMarker))
	}))
	defer srv.Close()

	providers := []Provider{
		&exaProvider{baseURL: srv.URL, apiKey: "SECRET-KEY"},
		&tavilyProvider{baseURL: srv.URL, apiKey: "SECRET-KEY"},
		&braveProvider{baseURL: srv.URL, apiKey: "SECRET-KEY"},
		&serperProvider{baseURL: srv.URL, apiKey: "SECRET-KEY"},
		&searxngProvider{baseURL: srv.URL + "/search"},
	}
	for _, p := range providers {
		_, err := p.Search(context.Background(), "q", 5)
		if err == nil {
			t.Fatalf("%s: Search = nil error, want HTTP failure", p.Name())
		}
		msg := err.Error()
		if !strings.Contains(msg, p.Name()) || !strings.Contains(msg, "500") {
			t.Errorf("%s: error = %q, want provider name and status", p.Name(), msg)
		}
		if strings.Contains(msg, "SECRET-KEY") || strings.Contains(msg, bodyMarker) {
			t.Errorf("%s: error leaks secret or body: %q", p.Name(), msg)
		}
	}
}

func TestFromEnvUnset(t *testing.T) {
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "")
	t.Setenv("SEARXNG_URL", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	p, err := FromEnv()
	if err != nil || p != nil {
		t.Fatalf("FromEnv = %v, %v, want nil, nil", p, err)
	}
}

func TestFromEnvUsesSavedSearxngAddressByDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("searxng.url=http://127.0.0.1:8890\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "")
	t.Setenv("SEARXNG_URL", "")
	t.Setenv("CREATECODE_USER_CONFIG", path)
	p, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	v, ok := p.(*searxngProvider)
	if !ok || v.baseURL != "http://127.0.0.1:8890/search" {
		t.Fatalf("FromEnv = %#v, want the saved SearXNG address", p)
	}
}

func TestFromEnvSelection(t *testing.T) {
	cases := []struct {
		kind string
		env  string
		val  string
	}{
		{"exa", "EXA_API_KEY", "k"},
		{"tavily", "TAVILY_API_KEY", "k"},
		{"brave", "BRAVE_API_KEY", "k"},
		{"serper", "SERPER_API_KEY", "k"},
		{"searxng", "SEARXNG_URL", "http://localhost:8080"},
		{"deepseek", "DEEPSEEK_API_KEY", "k"},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			t.Setenv("CREATECODE_SEARCH_PROVIDER", c.kind)
			t.Setenv(c.env, c.val)
			p, err := FromEnv()
			if err != nil {
				t.Fatalf("FromEnv: %v", err)
			}
			if p == nil || p.Name() != c.kind {
				t.Fatalf("FromEnv = %v, want provider %q", p, c.kind)
			}
		})
	}
}

func TestSearxngURLFallsBackToSettings(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(configPath, []byte("searxng.url = http://settings.example:8888\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "searxng")
	t.Setenv("SEARXNG_URL", "")

	if got := SearxngBaseURL(""); got != "http://settings.example:8888" {
		t.Fatalf("SearxngBaseURL = %q, want the settings value", got)
	}
	p, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if p == nil || p.Name() != "searxng" {
		t.Fatalf("FromEnv = %v, want the searxng provider", p)
	}
	provider, ok := p.(*searxngProvider)
	if !ok || provider.baseURL != "http://settings.example:8888/search" {
		t.Fatalf("provider = %+v, want the settings URL", p)
	}
}

func TestSearxngEnvironmentWinsOverSettings(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(configPath, []byte("searxng.url = http://settings.example:8888\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "searxng")
	t.Setenv("SEARXNG_URL", "http://env.example:9999")

	if got := SearxngBaseURL(""); got != "http://env.example:9999" {
		t.Fatalf("SearxngBaseURL = %q, want the environment value", got)
	}
	p, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	provider, ok := p.(*searxngProvider)
	if !ok || provider.baseURL != "http://env.example:9999/search" {
		t.Fatalf("provider = %+v, want the environment URL", p)
	}
}

func TestFromEnvMissingConfig(t *testing.T) {

	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	cases := []struct {
		kind string
		env  string
	}{
		{"exa", "EXA_API_KEY"},
		{"tavily", "TAVILY_API_KEY"},
		{"brave", "BRAVE_API_KEY"},
		{"serper", "SERPER_API_KEY"},
		{"searxng", "SEARXNG_URL"},
		{"deepseek", "DEEPSEEK_API_KEY"},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			t.Setenv("CREATECODE_SEARCH_PROVIDER", c.kind)
			t.Setenv(c.env, "")
			p, err := FromEnv()
			if err == nil || p != nil {
				t.Fatalf("FromEnv = %v, %v, want error", p, err)
			}
			if !strings.Contains(err.Error(), c.env) {
				t.Errorf("error = %q, want %s named", err, c.env)
			}
		})
	}
}

func TestFromEnvUnknownProvider(t *testing.T) {
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "duckduckgo")
	_, err := FromEnv()
	if err == nil {
		t.Fatal("FromEnv = nil error, want unknown provider error")
	}
	for _, want := range []string{"exa", "tavily", "brave", "serper", "searxng", "deepseek"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want %q listed", err, want)
		}
	}
}

type localizedRequest struct {
	path     string
	body     map[string]any
	rawQuery string
}

func captureLocalizedRequest(t *testing.T) (*httptest.Server, <-chan localizedRequest) {
	t.Helper()
	ch := make(chan localizedRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		ch <- localizedRequest{path: r.URL.Path, body: body, rawQuery: r.URL.RawQuery}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"t","url":"https://x.example","text":"s","content":"s"}],"web":{"results":[{"title":"t","url":"https://x.example","description":"s"}]}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, ch
}

func providerFromEnv(t *testing.T, kind, baseURL string) Provider {
	t.Helper()
	t.Setenv("CREATECODE_SEARCH_PROVIDER", kind)
	switch kind {
	case "exa":
		t.Setenv("EXA_API_KEY", "test-key")
	case "tavily":
		t.Setenv("TAVILY_API_KEY", "test-key")
	case "brave":
		t.Setenv("BRAVE_API_KEY", "test-key")
	case "searxng":
		t.Setenv("SEARXNG_URL", "http://searxng.invalid")
	default:
		t.Fatalf("unsupported kind %q", kind)
	}
	p, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv(%s): %v", kind, err)
	}
	switch v := p.(type) {
	case *exaProvider:
		v.baseURL = baseURL
	case *tavilyProvider:
		v.baseURL = baseURL
	case *braveProvider:
		v.baseURL = baseURL
	case *searxngProvider:
		v.baseURL = baseURL
	default:
		t.Fatalf("FromEnv(%s) = %T, want known provider", kind, p)
	}
	return p
}

func runLocalizedSearch(t *testing.T, kind, lang, country string) localizedRequest {
	t.Helper()
	srv, ch := captureLocalizedRequest(t)
	t.Setenv("CREATECODE_SEARCH_LANG", lang)
	t.Setenv("CREATECODE_SEARCH_COUNTRY", country)
	baseURL := srv.URL
	wantPath := "/"
	if kind == "searxng" {
		baseURL = srv.URL + "/search"
		wantPath = "/search"
	}
	p := providerFromEnv(t, kind, baseURL)
	if _, err := p.Search(context.Background(), "go search", 3); err != nil {
		t.Fatalf("%s Search: %v", kind, err)
	}
	req := <-ch
	if req.path != wantPath {
		t.Fatalf("%s path = %q, want %q", kind, req.path, wantPath)
	}
	return req
}

func TestLocalizationFromEnv(t *testing.T) {
	const lang, country = "ja", "JP"

	t.Run("exa", func(t *testing.T) {
		req := runLocalizedSearch(t, "exa", lang, country)
		if req.body["userLocation"] != country {
			t.Errorf("userLocation = %v, want %q", req.body["userLocation"], country)
		}
		if _, ok := req.body["language"]; ok {
			t.Errorf("body = %v, want no language field", req.body)
		}
	})

	t.Run("tavily", func(t *testing.T) {
		req := runLocalizedSearch(t, "tavily", lang, country)
		if req.body["country"] != country {
			t.Errorf("country = %v, want %q", req.body["country"], country)
		}
		if req.body["language"] != lang {
			t.Errorf("language = %v, want %q", req.body["language"], lang)
		}
	})

	t.Run("brave", func(t *testing.T) {
		req := runLocalizedSearch(t, "brave", lang, country)
		q, err := url.ParseQuery(req.rawQuery)
		if err != nil {
			t.Fatalf("ParseQuery: %v", err)
		}
		if q.Get("country") != country {
			t.Errorf("country = %q, want %q", q.Get("country"), country)
		}
		if q.Get("search_lang") != lang {
			t.Errorf("search_lang = %q, want %q", q.Get("search_lang"), lang)
		}
	})

	t.Run("searxng", func(t *testing.T) {
		req := runLocalizedSearch(t, "searxng", lang, country)
		q, err := url.ParseQuery(req.rawQuery)
		if err != nil {
			t.Fatalf("ParseQuery: %v", err)
		}
		if q.Get("language") != lang {
			t.Errorf("language = %q, want %q", q.Get("language"), lang)
		}
		if q.Has("country") {
			t.Errorf("raw query = %q, want no country parameter", req.rawQuery)
		}
	})
}

func TestLocalizationUnset(t *testing.T) {
	for _, kind := range []string{"exa", "tavily", "brave", "searxng"} {
		t.Run(kind, func(t *testing.T) {
			req := runLocalizedSearch(t, kind, "", "")
			for _, key := range []string{"userLocation", "country", "language", "search_lang"} {
				if _, ok := req.body[key]; ok {
					t.Errorf("body = %v, want no %s field", req.body, key)
				}
			}
			q, err := url.ParseQuery(req.rawQuery)
			if err != nil {
				t.Fatalf("ParseQuery: %v", err)
			}
			for _, key := range []string{"country", "language", "search_lang"} {
				if q.Has(key) {
					t.Errorf("raw query = %q, want no %s parameter", req.rawQuery, key)
				}
			}
		})
	}
}

func TestDeepSeekSearch(t *testing.T) {
	type deepseekRequest struct {
		method      string
		path        string
		auth        string
		contentType string
		body        map[string]any
	}
	ch := make(chan deepseekRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		ch <- deepseekRequest{
			method:      r.Method,
			path:        r.URL.Path,
			auth:        r.Header.Get("Authorization"),
			contentType: r.Header.Get("Content-Type"),
			body:        body,
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[
			{"title":"DeepSeek Result","url":"https://ds.example/a","snippet":"deepseek snippet"},
			{"title":"Summary Only","url":"https://ds.example/b","snippet":"","summary":"summary fallback"}
		]}`))
	}))
	defer srv.Close()

	p := &deepseekProvider{baseURL: srv.URL + "/v1/tools/search", apiKey: "deepseek-key"}
	got, err := p.Search(context.Background(), "go search", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	req := <-ch
	if req.method != http.MethodPost || req.path != "/v1/tools/search" {
		t.Errorf("request = %s %s, want POST /v1/tools/search", req.method, req.path)
	}
	if req.auth != "Bearer deepseek-key" {
		t.Errorf("Authorization = %q, want Bearer deepseek-key", req.auth)
	}
	if req.contentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", req.contentType)
	}
	if req.body["query"] != "go search" || req.body["count"] != float64(3) {
		t.Errorf("body = %v, want query and count=3", req.body)
	}
	want := []Result{
		{Title: "DeepSeek Result", URL: "https://ds.example/a", Snippet: "deepseek snippet"},
		{Title: "Summary Only", URL: "https://ds.example/b", Snippet: "summary fallback"},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("results = %+v, want %+v", got, want)
	}
	if p.Name() != "deepseek" {
		t.Errorf("Name = %q, want deepseek", p.Name())
	}
}

func TestDeepSeekLimitClamping(t *testing.T) {
	cases := []struct {
		in   int
		want float64
	}{
		{0, 5},
		{-3, 5},
		{1, 1},
		{10, 10},
		{99, 10},
	}
	for _, c := range cases {
		ch := make(chan float64, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Count float64 `json:"count"`
			}
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &body)
			ch <- body.Count
			_, _ = w.Write([]byte(`{"results":[]}`))
		}))
		p := &deepseekProvider{baseURL: srv.URL, apiKey: "k"}
		if _, err := p.Search(context.Background(), "q", c.in); err != nil {
			srv.Close()
			t.Fatalf("limit %d: %v", c.in, err)
		}
		srv.Close()
		if got := <-ch; got != c.want {
			t.Errorf("limit %d sent %v, want %v", c.in, got, c.want)
		}
	}
}

func TestDeepSeekTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(200 * time.Millisecond):
		}
	}))
	defer srv.Close()

	p := &deepseekProvider{baseURL: srv.URL, apiKey: "k"}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := p.Search(ctx, "q", 5); err == nil {
		t.Fatal("Search = nil error, want timeout")
	}
}

func TestDeepSeekEmptyResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()

	p := &deepseekProvider{baseURL: srv.URL, apiKey: "k"}
	got, err := p.Search(context.Background(), "q", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("results = %+v, want none", got)
	}
}

func TestDeepSeekHTTP429(t *testing.T) {
	const bodyMarker = "rate-limit-body-marker"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(bodyMarker))
	}))
	defer srv.Close()

	p := &deepseekProvider{baseURL: srv.URL, apiKey: "SECRET-KEY"}
	_, err := p.Search(context.Background(), "q", 5)
	if err == nil {
		t.Fatal("Search = nil error, want HTTP 429")
	}
	msg := err.Error()
	if !strings.Contains(msg, "deepseek") || !strings.Contains(msg, "429") {
		t.Errorf("error = %q, want provider name and status", msg)
	}
	if strings.Contains(msg, "SECRET-KEY") || strings.Contains(msg, bodyMarker) {
		t.Errorf("error leaks secret or body: %q", msg)
	}
}

func TestDeepSeekDisabled(t *testing.T) {
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "deepseek")
	t.Setenv("DEEPSEEK_API_KEY", "")
	p, err := FromEnv()
	if err == nil || p != nil {
		t.Fatalf("FromEnv = %v, %v, want error when the API key is missing", p, err)
	}
	if !strings.Contains(err.Error(), "DEEPSEEK_API_KEY") {
		t.Errorf("error = %q, want DEEPSEEK_API_KEY named", err)
	}

	tc := toolsconf.Config{
		Version: 1,
		Search:  toolsconf.SearchConfig{Provider: "deepseek"},
		Providers: map[string]toolsconf.ProviderConfig{
			"deepseek": {Type: "deepseek"},
		},
	}
	p, err = FromToolsConfig(tc, "")
	if err == nil || p != nil {
		t.Fatalf("FromToolsConfig = %v, %v, want error when apiKey is missing", p, err)
	}
}

func TestFromToolsConfigDeepSeek(t *testing.T) {
	tc := toolsconf.Config{
		Version: 1,
		Search:  toolsconf.SearchConfig{Provider: "deepseek"},
		Providers: map[string]toolsconf.ProviderConfig{
			"deepseek": {Type: "deepseek", APIKey: "config-key"},
		},
	}
	p, err := FromToolsConfig(tc, "build")
	if err != nil {
		t.Fatalf("FromToolsConfig: %v", err)
	}
	v, ok := p.(*deepseekProvider)
	if !ok {
		t.Fatalf("FromToolsConfig = %T, want *deepseekProvider", p)
	}
	if v.apiKey != "config-key" {
		t.Errorf("apiKey = %q, want config-key", v.apiKey)
	}
	if v.baseURL != "https://api.deepseek.com/v1/tools/search" {
		t.Errorf("baseURL = %q, want deepseek default", v.baseURL)
	}
}
