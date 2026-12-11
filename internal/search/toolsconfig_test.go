package search

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/toolsconf"
)

func TestFromToolsConfigSelection(t *testing.T) {
	tc := toolsconf.Config{
		Version: 1,
		Search:  toolsconf.SearchConfig{Provider: "global"},
		Agents:  map[string]toolsconf.AgentConfig{"reviewer": {Search: "agent"}},
		Providers: map[string]toolsconf.ProviderConfig{
			"global": {Type: "brave", APIKey: "global-key"},
			"agent":  {Type: "tavily", APIKey: "agent-key"},
		},
	}

	p, err := FromToolsConfig(tc, "reviewer")
	if err != nil {
		t.Fatalf("FromToolsConfig(reviewer): %v", err)
	}
	tav, ok := p.(*tavilyProvider)
	if !ok || tav.apiKey != "agent-key" || p.Name() != "tavily" {
		t.Fatalf("agent provider = %#v, want tavily with agent-key", p)
	}

	p, err = FromToolsConfig(tc, "other")
	if err != nil {
		t.Fatalf("FromToolsConfig(other): %v", err)
	}
	brave, ok := p.(*braveProvider)
	if !ok || brave.apiKey != "global-key" || p.Name() != "brave" {
		t.Fatalf("global provider = %#v, want brave with global-key", p)
	}

	p, err = FromToolsConfig(toolsconf.Config{Version: 1}, "")
	if err != nil || p != nil {
		t.Fatalf("unconfigured = %v, %v; want nil, nil", p, err)
	}
}

func TestFromToolsConfigUnknown(t *testing.T) {
	tc := toolsconf.Config{Version: 1, Search: toolsconf.SearchConfig{Provider: "missing"}}
	if _, err := FromToolsConfig(tc, ""); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("err = %v, want unknown provider", err)
	}

	tc = toolsconf.Config{Version: 1, Search: toolsconf.SearchConfig{Provider: "odd"}, Providers: map[string]toolsconf.ProviderConfig{
		"odd": {Type: "bing"},
	}}
	if _, err := FromToolsConfig(tc, ""); err == nil || !strings.Contains(err.Error(), "unknown type") {
		t.Fatalf("err = %v, want unknown type", err)
	}

	tc = toolsconf.Config{Version: 1, Agents: map[string]toolsconf.AgentConfig{"reviewer": {Search: "missing"}}}
	if _, err := FromToolsConfig(tc, "reviewer"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("agent override err = %v, want unknown provider", err)
	}
}

func TestFromToolsConfigHTTP(t *testing.T) {
	var gotPath, gotQuery, gotLimit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("q")
		gotLimit = r.URL.Query().Get("n")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"hits":[
			{"t":"First","u":"https://example.com/1","s":"Snippet one"},
			{"t":"Second","u":"https://example.com/2","s":"Snippet two"},
			{"t":"Third","u":"https://example.com/3","s":"Snippet three"}
		]}}`))
	}))
	defer srv.Close()

	tc := toolsconf.Config{
		Version: 1,
		Search:  toolsconf.SearchConfig{Provider: "corp"},
		Providers: map[string]toolsconf.ProviderConfig{
			"corp": {
				Type:    "http",
				Method:  "GET",
				URL:     srv.URL + "/api",
				Query:   map[string]string{"q": "{{query}}", "n": "{{limit}}"},
				Results: toolsconf.ResultsConfig{Path: "data.hits", Title: "t", URL: "u", Snippet: "s"},
			},
		},
	}
	p, err := FromToolsConfig(tc, "")
	if err != nil {
		t.Fatalf("FromToolsConfig: %v", err)
	}
	hp, ok := p.(*httpProvider)
	if !ok {
		t.Fatalf("provider = %T, want *httpProvider", p)
	}
	if p.Name() != "corp" {
		t.Errorf("Name = %q, want corp", p.Name())
	}
	hp.call.AllowPrivate = true

	got, err := p.Search(context.Background(), "find me", 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/api" || gotQuery != "find me" || gotLimit != "2" {
		t.Errorf("request = path %q q %q n %q", gotPath, gotQuery, gotLimit)
	}
	want := []Result{
		{Title: "First", URL: "https://example.com/1", Snippet: "Snippet one"},
		{Title: "Second", URL: "https://example.com/2", Snippet: "Snippet two"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("results = %+v, want %+v", got, want)
	}
}
