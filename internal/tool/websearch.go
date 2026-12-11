package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nemuio-o/createcode/internal/search"
)

const webSearchSnippetMax = 300

type SearchTool struct {
	WS       *Workspace
	Provider search.Provider
}

func (SearchTool) Name() string { return "websearch" }
func (SearchTool) Description() string {
	return "Search the web for a query and return numbered results with title, URL, and snippet: {query, limit}. limit is clamped to 1..10 and defaults to 5."
}
func (SearchTool) RequiresApproval() bool { return false }
func (SearchTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}},"required":["query"]}`)
}

func (t SearchTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	query := strings.TrimSpace(a.Query)
	if query == "" {
		return Result{}, fmt.Errorf("query is required")
	}
	if t.Provider == nil {
		return Result{}, fmt.Errorf("web search is not configured")
	}
	results, err := t.Provider.Search(ctx, query, a.Limit)
	if err != nil {
		return Result{}, err
	}
	var b strings.Builder
	for i, r := range results {
		fmt.Fprintf(&b, "%d. %s — %s\n", i+1, r.Title, r.URL)
		if snippet := truncateRunes(normalizeSnippet(r.Snippet), webSearchSnippetMax); snippet != "" {
			fmt.Fprintf(&b, "  %s\n", snippet)
		}
	}
	output := strings.TrimRight(b.String(), "\n")
	if output == "" {
		output = "No results."
	}
	return Result{Title: t.Provider.Name() + " search", Output: output}, nil
}

func normalizeSnippet(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
