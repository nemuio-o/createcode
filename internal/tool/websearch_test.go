package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/search"
)

type stubSearchProvider struct {
	name    string
	results []search.Result
	query   string
	limit   int
}

func (s *stubSearchProvider) Name() string { return s.name }

func (s *stubSearchProvider) Search(_ context.Context, query string, limit int) ([]search.Result, error) {
	s.query = query
	s.limit = limit
	return s.results, nil
}

func runSearch(t *testing.T, st *SearchTool, args string) (Result, error) {
	t.Helper()
	return st.Run(context.Background(), json.RawMessage(args))
}

func TestSearchToolFormatting(t *testing.T) {
	p := &stubSearchProvider{
		name: "stub",
		results: []search.Result{
			{Title: "First", URL: "https://a.example", Snippet: "alpha snippet"},
			{Title: "Second", URL: "https://b.example"},
		},
	}
	st := &SearchTool{Provider: p}
	if st.Name() != "websearch" {
		t.Errorf("Name = %q, want websearch", st.Name())
	}
	if st.RequiresApproval() {
		t.Error("RequiresApproval = true, want false")
	}

	res, err := runSearch(t, st, `{"query":" hello ","limit":4}`)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Title != "stub search" {
		t.Errorf("Title = %q, want stub search", res.Title)
	}
	want := "1. First — https://a.example\n  alpha snippet\n2. Second — https://b.example"
	if res.Output != want {
		t.Errorf("Output = %q, want %q", res.Output, want)
	}
	if p.query != "hello" || p.limit != 4 {
		t.Errorf("provider got query=%q limit=%d, want hello and 4", p.query, p.limit)
	}
}

func TestSearchToolEmptyQuery(t *testing.T) {
	st := &SearchTool{Provider: &stubSearchProvider{name: "stub"}}
	if _, err := runSearch(t, st, `{"query":"   "}`); err == nil {
		t.Fatal("Run = nil error, want empty query rejection")
	}
	if _, err := runSearch(t, st, `{}`); err == nil {
		t.Fatal("Run = nil error, want missing query rejection")
	}
}

func TestSearchToolNilProvider(t *testing.T) {
	st := &SearchTool{}
	_, err := runSearch(t, st, `{"query":"hello"}`)
	if err == nil {
		t.Fatal("Run = nil error, want not configured error")
	}
	if !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("Run error = %q, want not configured", err)
	}
}

func TestSearchToolSnippetTruncation(t *testing.T) {
	p := &stubSearchProvider{
		name:    "stub",
		results: []search.Result{{Title: "Long", URL: "https://a.example", Snippet: strings.Repeat("あ", 350)}},
	}
	res, err := runSearch(t, &SearchTool{Provider: p}, `{"query":"hello"}`)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(res.Output, strings.Repeat("あ", 300)) {
		t.Error("Output is missing the first 300 snippet characters")
	}
	if strings.Contains(res.Output, strings.Repeat("あ", 301)) {
		t.Error("Output contains more than 300 snippet characters")
	}
}

func TestSearchToolEmptyResults(t *testing.T) {
	res, err := runSearch(t, &SearchTool{Provider: &stubSearchProvider{name: "stub"}}, `{"query":"hello"}`)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Output != "No results." {
		t.Errorf("Output = %q, want No results.", res.Output)
	}
}
