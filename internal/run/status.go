package run

import (
	"context"
	"database/sql"
)

// runColumns is the shared SELECT list for the run table; it must match scanRun.
const runColumns = `id,session_id,COALESCE(parent_run_id,''),status,COALESCE(kind,'agent'),COALESCE(prompt,''),COALESCE(mode,''),COALESCE(cwd,''),COALESCE(agent_name,''),COALESCE(error,''),COALESCE(response,''),COALESCE(goal,''),COALESCE(done_cmd,''),COALESCE(max_turns,0),COALESCE(turns,0),COALESCE(stop_reason,''),COALESCE(timeout_ms,0),time_created,time_updated,COALESCE(time_ended,0)`

// rowScanner is satisfied by both *sql.Row and *sql.Rows.
type rowScanner interface{ Scan(dest ...any) error }

func scanRun(sc rowScanner) (Run, error) {
	var r Run
	err := sc.Scan(&r.ID, &r.SessionID, &r.ParentRunID, &r.Status, &r.Kind, &r.Prompt, &r.Mode, &r.CWD, &r.AgentName, &r.Error, &r.Response, &r.Goal, &r.DoneCmd, &r.MaxTurns, &r.Turns, &r.StopReason, &r.TimeoutMS, &r.CreatedAt, &r.UpdatedAt, &r.EndedAt)
	return r, err
}

// GetRun returns one run by id, or (nil, nil) when it does not exist.
func (s *Store) GetRun(ctx context.Context, runID string) (*Run, error) {
	r, err := scanRun(s.db.QueryRowContext(ctx, `SELECT `+runColumns+` FROM run WHERE id=?`, runID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// RunDetail is a single run with its operation log and derived fields, for a
// detailed execution-status display.
type RunDetail struct {
	Run               Run               `json:"run"`
	Intents           []Intent          `json:"intents"`
	Duration          int64             `json:"duration_ms"` // 0 while running or when unknown
	Pending           int               `json:"pending"`     // intents with no recorded outcome
	ToolCounts        map[string]int    `json:"tool_counts"`
	Children          []ChildRunSummary `json:"children"`
	ChildrenTruncated bool              `json:"children_truncated"`
	Resume            *ResumeInfo       `json:"resume,omitempty"`
	Retry             *RetryInfo        `json:"retry,omitempty"`
}

const (
	runDetailChildrenLimit      = 50
	runDetailChildPromptRunes   = 4000
	runDetailChildResponseRunes = 4000
	runDetailChildErrorRunes    = 2000
)

// ChildRunSummary exposes the useful delegated-work state without returning
// the child's full run record or an unbounded response body.
type ChildRunSummary struct {
	ID                string `json:"id"`
	AgentName         string `json:"agent_name,omitempty"`
	Status            string `json:"status"`
	Prompt            string `json:"prompt,omitempty"`
	PromptTruncated   bool   `json:"prompt_truncated,omitempty"`
	Error             string `json:"error,omitempty"`
	ErrorTruncated    bool   `json:"error_truncated,omitempty"`
	Response          string `json:"response,omitempty"`
	ResponseTruncated bool   `json:"response_truncated,omitempty"`
	CreatedAt         int64  `json:"created_at"`
	UpdatedAt         int64  `json:"updated_at"`
	EndedAt           int64  `json:"ended_at,omitempty"`
}

func truncateRunDetailText(value string, maxRunes int) (string, bool) {
	count := 0
	for index := range value {
		if count == maxRunes {
			return value[:index], true
		}
		count++
	}
	return value, false
}

func summarizeChildRun(r Run) ChildRunSummary {
	prompt, promptTruncated := truncateRunDetailText(r.Prompt, runDetailChildPromptRunes)
	errText, errorTruncated := truncateRunDetailText(r.Error, runDetailChildErrorRunes)
	response, responseTruncated := truncateRunDetailText(r.Response, runDetailChildResponseRunes)
	return ChildRunSummary{
		ID: r.ID, AgentName: r.AgentName, Status: r.Status, Prompt: prompt, PromptTruncated: promptTruncated,
		Error: errText, ErrorTruncated: errorTruncated, Response: response, ResponseTruncated: responseTruncated,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, EndedAt: r.EndedAt,
	}
}

// RunDetail returns a run with its tool intents, elapsed time and pending count.
// It returns (nil, nil) when the run does not exist.
func (s *Store) RunDetail(ctx context.Context, runID string) (*RunDetail, error) {
	r, err := s.GetRun(ctx, runID)
	if err != nil || r == nil {
		return nil, err
	}
	intents, err := s.ListIntentsByRun(ctx, runID, 0)
	if err != nil {
		return nil, err
	}
	children, err := s.ListChildRuns(ctx, runID, runDetailChildrenLimit+1)
	if err != nil {
		return nil, err
	}
	truncated := len(children) > runDetailChildrenLimit
	if truncated {
		children = children[:runDetailChildrenLimit]
	}
	d := &RunDetail{Run: *r, Intents: intents, ToolCounts: map[string]int{}, Children: make([]ChildRunSummary, 0, len(children)), ChildrenTruncated: truncated}
	for _, child := range children {
		d.Children = append(d.Children, summarizeChildRun(child))
	}
	if r.EndedAt > 0 && r.EndedAt >= r.CreatedAt {
		d.Duration = r.EndedAt - r.CreatedAt
	}
	for _, it := range intents {
		d.ToolCounts[it.Tool]++
		if it.Outcome == "" {
			d.Pending++
		}
	}
	return d, nil
}
