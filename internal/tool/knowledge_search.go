package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/knowledge"
)

// KnowledgeSearchTool searches the local knowledge index built from the
// project's documents and notes.
type KnowledgeSearchTool struct{ WS *Workspace }

func (KnowledgeSearchTool) Name() string { return "knowledge_search" }
func (KnowledgeSearchTool) Description() string {
	return "Search project documents (.md/.txt/.go/.ts/.tsx/.json/.yaml) using a local index and return the best chunks with path, line, heading and snippet: {query, path, limit, reindex}. limit defaults to 10; reindex forces a full rebuild."
}
func (KnowledgeSearchTool) RequiresApproval() bool { return false }
func (KnowledgeSearchTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"path":{"type":"string"},"limit":{"type":"integer"},"reindex":{"type":"boolean"}},"required":["query"]}`)
}

func (t KnowledgeSearchTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Query   string `json:"query"`
		Path    string `json:"path"`
		Limit   int    `json:"limit"`
		Reindex bool   `json:"reindex"`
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
	if t.WS == nil {
		return Result{}, fmt.Errorf("knowledge search requires a workspace")
	}
	root := t.WS.Root
	if strings.TrimSpace(a.Path) != "" {
		var err error
		root, err = t.WS.Resolve(a.Path)
		if err != nil {
			return Result{}, err
		}
	}
	info, err := os.Stat(root)
	if err != nil {
		return Result{}, fmt.Errorf("knowledge search root: %w", err)
	}
	if !info.IsDir() {
		return Result{}, fmt.Errorf("knowledge search root is not a directory")
	}

	indexer := knowledge.NewIndexer(root)
	index, stats, err := indexer.Build(ctx, a.Reindex)
	if err != nil {
		return Result{}, fmt.Errorf("build knowledge index: %w", err)
	}
	limit := a.Limit
	if limit <= 0 {
		limit = knowledge.DefaultLimit
	}
	if limit > 50 {
		limit = 50
	}
	results, err := index.Searcher().Search(ctx, query, limit)
	if err != nil {
		return Result{}, err
	}

	var b strings.Builder
	for i, r := range results {
		title := r.Heading
		if title == "" {
			title = r.Path
		}
		fmt.Fprintf(&b, "%d. %s:%d — %s (score %.2f)\n", i+1, r.Path, r.StartLine, title, r.Score)
		if r.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", r.Snippet)
		}
	}
	output := strings.TrimRight(b.String(), "\n")
	if output == "" {
		output = "No results."
	}
	return Result{
		Title:  "knowledge search",
		Output: output,
		Metadata: map[string]any{
			"results": results,
			"files":   stats.Files,
			"indexed": stats.Indexed,
			"skipped": stats.Skipped,
			"removed": stats.Removed,
		},
	}, nil
}
