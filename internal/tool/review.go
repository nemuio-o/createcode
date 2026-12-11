package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/review"
)

// ReviewTool records and lists review comments on changed files.
type ReviewTool struct{ WS *Workspace }

func (ReviewTool) Name() string { return "review" }
func (ReviewTool) Description() string {
	return "Add or list review comments on changed files: {action: add|list, path, line?, text?}. Stored in .createcode/comments.json."
}
func (ReviewTool) RequiresApproval() bool { return true }
func (ReviewTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"action":{"type":"string"},"path":{"type":"string"},"line":{"type":"integer"},"text":{"type":"string"}}}`)
}

func (t ReviewTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Action string `json:"action"`
		Path   string `json:"path"`
		Line   int    `json:"line"`
		Text   string `json:"text"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	switch strings.ToLower(strings.TrimSpace(a.Action)) {
	case "add":
		c, err := review.Add(t.WS.Root, a.Path, a.Line, a.Text, time.Now())
		if err != nil {
			return Result{}, err
		}
		return Result{Title: "review", Output: fmt.Sprintf("added comment #%d on %s:%d", c.ID, c.Path, c.Line)}, nil
	case "", "list":
		comments := review.List(t.WS.Root, a.Path)
		if len(comments) == 0 {
			return Result{Title: "review", Output: "no comments"}, nil
		}
		var lines []string
		for _, c := range comments {
			lines = append(lines, fmt.Sprintf("#%d %s:%d: %s", c.ID, c.Path, c.Line, c.Text))
		}
		return Result{Title: "review", Output: strings.Join(lines, "\n")}, nil
	default:
		return Result{}, fmt.Errorf("unknown review action %q (want add or list)", a.Action)
	}
}
