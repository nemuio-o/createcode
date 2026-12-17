package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
)

func customProvider(t *testing.T, c config.CustomSearch, key string) Provider {
	t.Helper()
	normalized, err := config.NormalizeCustomSearch(c)
	if err != nil {
		t.Fatalf("NormalizeCustomSearch: %v", err)
	}
	p, err := newCustomProvider(normalized, normalized.Name, key, "", "")
	if err != nil {
		t.Fatalf("newCustomProvider: %v", err)
	}
	return p
}

func TestCustomCompatibleFormatsWithAndWithoutKey(t *testing.T) {
	cases := []struct {
		format   string
		path     string
		response string
		check    func(t *testing.T, r *http.Request, key string)
	}{
		{
			format:   "brave",
			path:     "/",
			response: `{"web":{"results":[{"title":"T","url":"https://x.example","description":"S"}]}}`,
			check: func(t *testing.T, r *http.Request, key string) {
				if got := r.Header.Get("X-Subscription-Token"); got != key {
					t.Errorf("X-Subscription-Token = %q, want %q", got, key)
				}
			},
		},
		{
			format:   "tavily",
			path:     "/",
			response: `{"results":[{"title":"T","url":"https://x.example","content":"S"}]}`,
			check: func(t *testing.T, r *http.Request, key string) {
				data, _ := io.ReadAll(r.Body)
				var body map[string]any
				_ = json.Unmarshal(data, &body)
				if key == "" {
					if _, ok := body["api_key"]; ok {
						t.Errorf("body = %v, want no api_key", body)
					}
					return
				}
				if body["api_key"] != key {
					t.Errorf("api_key = %v, want %q", body["api_key"], key)
				}
			},
		},
		{
			format:   "exa",
			path:     "/",
			response: `{"results":[{"title":"T","url":"https://x.example","text":"S"}]}`,
			check: func(t *testing.T, r *http.Request, key string) {
				if got := r.Header.Get("x-api-key"); got != key {
					t.Errorf("x-api-key = %q, want %q", got, key)
				}
			},
		},
		{
			format:   "serper",
			path:     "/",
			response: `{"organic":[{"title":"T","link":"https://x.example","snippet":"S"}]}`,
			check: func(t *testing.T, r *http.Request, key string) {
				if got := r.Header.Get("X-API-KEY"); got != key {
					t.Errorf("X-API-KEY = %q, want %q", got, key)
				}
			},
		},
		{
			format:   "searxng",
			path:     "/search",
			response: `{"results":[{"title":"T","url":"https://x.example","content":"S"}]}`,
			check: func(t *testing.T, r *http.Request, key string) {
				if r.URL.Query().Get("q") == "" || r.URL.Query().Get("format") != "json" {
					t.Errorf("query = %q", r.URL.RawQuery)
				}
				if key == "" && r.Header.Get("Authorization") != "" {
					t.Errorf("Authorization sent without a key")
				}
			},
		},
	}
	for _, c := range cases {
		for _, key := range []string{"", "secret-key"} {
			label := "no-key"
			if key != "" {
				label = "key"
			}
			t.Run(c.format+"/"+label, func(t *testing.T) {
				name := "My " + c.format
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != c.path {
						t.Errorf("path = %q, want %q", r.URL.Path, c.path)
					}
					c.check(t, r, key)
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(c.response))
				}))
				defer srv.Close()

				p := customProvider(t, config.CustomSearch{Name: name, URL: srv.URL, Format: c.format}, key)
				got, err := p.Search(context.Background(), "go search", 3)
				if err != nil {
					t.Fatalf("Search: %v", err)
				}
				if len(got) != 1 || got[0].Title != "T" || got[0].URL != "https://x.example" {
					t.Fatalf("results = %+v", got)
				}
				if p.Name() != name {
					t.Fatalf("Name = %q, want %q", p.Name(), name)
				}
			})
		}
	}
}

func TestCustomJSONGetHeaderKey(t *testing.T) {
	type request struct {
		method string
		query  string
		auth   string
	}
	ch := make(chan request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ch <- request{method: r.Method, query: r.URL.RawQuery, auth: r.Header.Get("Authorization")}
		_, _ = w.Write([]byte(`{"results":[{"title":"T","url":"https://x.example/1","snippet":"S"}]}`))
	}))
	defer srv.Close()

	p := customProvider(t, config.CustomSearch{
		Name: "JSON", URL: srv.URL + "/search?engine=1", Format: "json",
	}, "secret-key")
	got, err := p.Search(context.Background(), "go search", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	req := <-ch
	if req.method != http.MethodGet {
		t.Fatalf("method = %q, want GET", req.method)
	}
	if !strings.Contains(req.query, "engine=1") || !strings.Contains(req.query, "q=go+search") {
		t.Fatalf("query = %q, want the existing parameter and q", req.query)
	}
	if req.auth != "Bearer secret-key" {
		t.Fatalf("Authorization = %q, want Bearer secret-key", req.auth)
	}
	if len(got) != 1 || got[0].Snippet != "S" {
		t.Fatalf("results = %+v", got)
	}
}

func TestCustomJSONPostQueryKeyAndRawHeader(t *testing.T) {
	type request struct {
		method string
		body   map[string]any
		query  string
		header string
	}
	ch := make(chan request, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		ch <- request{method: r.Method, body: body, query: r.URL.RawQuery, header: r.Header.Get("X-Api-Key")}
		_, _ = w.Write([]byte(`{"results":[{"title":"T","url":"https://x.example/1"}]}`))
	}))
	defer srv.Close()

	post := customProvider(t, config.CustomSearch{
		Name: "Post", URL: srv.URL, Format: "json",
		Method: "POST", QueryParam: "query", KeyIn: "query", KeyName: "api_key",
	}, "raw-key")
	if _, err := post.Search(context.Background(), "go search", 3); err != nil {
		t.Fatalf("POST Search: %v", err)
	}
	req := <-ch
	if req.method != http.MethodPost || req.body["query"] != "go search" {
		t.Fatalf("request = %+v, want POST with query in the body", req)
	}
	if !strings.Contains(req.query, "api_key=raw-key") {
		t.Fatalf("query = %q, want the key parameter", req.query)
	}

	header := customProvider(t, config.CustomSearch{
		Name: "Header", URL: srv.URL, Format: "json", KeyName: "X-Api-Key",
	}, "raw-key")
	if _, err := header.Search(context.Background(), "go search", 3); err != nil {
		t.Fatalf("header Search: %v", err)
	}
	req = <-ch
	if req.header != "raw-key" {
		t.Fatalf("X-Api-Key = %q, want the raw key", req.header)
	}
}

func TestCustomJSONNestedAndTopLevelResults(t *testing.T) {
	ch := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case response := <-ch:
			_, _ = w.Write([]byte(response))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	nested := customProvider(t, config.CustomSearch{
		Name: "Nested", URL: srv.URL, Format: "json",
		ResultsPath: "payload.hits", TitleField: "name", URLField: "href", SnippetField: "desc",
	}, "")
	ch <- `{"payload":{"hits":[{"name":"T","href":"https://x.example/1","desc":"S"},{"name":"No link"}]}}`
	got, err := nested.Search(context.Background(), "q", 5)
	if err != nil {
		t.Fatalf("nested Search: %v", err)
	}
	if len(got) != 1 || got[0].URL != "https://x.example/1" || got[0].Snippet != "S" {
		t.Fatalf("nested results = %+v", got)
	}

	top := customProvider(t, config.CustomSearch{
		Name: "Top", URL: srv.URL, Format: "json", ResultsPath: ".",
	}, "")
	ch <- `[{"title":"A","url":"https://a.example"},{"title":"B"},{"title":"C","url":"https://c.example"}]`
	got, err = top.Search(context.Background(), "q", 1)
	if err != nil {
		t.Fatalf("top-level Search: %v", err)
	}
	if len(got) != 1 || got[0].URL != "https://a.example" {
		t.Fatalf("top-level results = %+v, want one and the first URL", got)
	}
}

func TestCustomSearchRefusesCrossHostRedirect(t *testing.T) {
	var hits int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.Header.Get("Authorization") != "" {
			t.Errorf("the key was sent to the redirect target")
		}
	}))
	defer other.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/search", http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	p := customProvider(t, config.CustomSearch{Name: "Redirect", URL: origin.URL, Format: "json"}, "secret-key")
	_, err := p.Search(context.Background(), "q", 3)
	if err == nil {
		t.Fatal("Search = nil error, want the redirect refused")
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("error leaks the key: %q", err)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("redirect target was contacted %d times", hits)
	}
}

func TestCustomSearchKeyNeverInErrors(t *testing.T) {
	// Reserve a port, then close it so the dial fails straight away.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()

	const key = "query-secret-key"
	p := customProvider(t, config.CustomSearch{
		Name: "Closed", URL: "http://" + addr + "/search?engine=1", Format: "json",
		KeyIn: "query", KeyName: "api_key",
	}, key)
	_, err = p.Search(context.Background(), "q", 3)
	if err == nil {
		t.Fatal("Search = nil error, want a connection failure")
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("error leaks the key: %q", err)
	}
	if strings.Contains(err.Error(), "engine=1") || strings.Contains(err.Error(), "/search") {
		t.Fatalf("error leaks the request URL: %q", err)
	}
}

func TestCustomSearchKeepsDeadlineDetectable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
	}))
	defer srv.Close()

	p := customProvider(t, config.CustomSearch{Name: "Slow", URL: srv.URL, Format: "json"}, "")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := p.Search(ctx, "q", 3)
	if err == nil {
		t.Fatal("Search = nil error, want a timeout")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded detectable", err)
	}
}

func TestCustomSearchIgnoresEnvironmentKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	t.Setenv("CREATECODE_USER_CONFIG", path)
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	t.Setenv("EXA_API_KEY", "env-key")
	settings := `search.custom = [{"id":"custom-local","name":"Local","url":"https://local.example","format":"json"}]` + "\n"
	if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	svc, ok := FindService("custom-local")
	if !ok || svc.Custom == nil || svc.Name != "Local" || svc.KeyName() != "search-custom-local" {
		t.Fatalf("FindService = %+v, %v", svc, ok)
	}
	if got := ServiceKey("custom-local"); got != "" {
		t.Fatalf("ServiceKey = %q, want empty despite the exa environment key", got)
	}
	if got := ServiceKeySource("custom-local"); got != "" {
		t.Fatalf("ServiceKeySource = %q, want empty", got)
	}
}
