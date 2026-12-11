package run

import (
	"context"
	"sort"
)

// ToolUsage is the recorded intent count for one tool, with its error count.
type ToolUsage struct {
	Tool   string `json:"tool"`
	Count  int    `json:"count"`
	Errors int    `json:"errors"`
}

// AdminSummary is an aggregate view over the run ledger for an audit/admin
// screen: run status counts and tool usage.
type AdminSummary struct {
	RunsByStatus   map[string]int `json:"runs_by_status"`
	TotalRuns      int            `json:"total_runs"`
	Intents        int            `json:"intents"`
	IntentErrors   int            `json:"intent_errors"`
	PendingIntents int            `json:"pending_intents"`
	Tools          []ToolUsage    `json:"tools"`
}

// AdminSummary aggregates run statuses and tool intents. Tools are ordered by
// descending count, then name, so the report is deterministic.
func (s *Store) AdminSummary(ctx context.Context) (*AdminSummary, error) {
	out := &AdminSummary{RunsByStatus: map[string]int{}}

	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM run WHERE kind!='job' GROUP BY status`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.RunsByStatus[status] = n
		out.TotalRuns += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(outcome='error'),0), COALESCE(SUM(outcome IS NULL),0) FROM tool_intent`).
		Scan(&out.Intents, &out.IntentErrors, &out.PendingIntents); err != nil {
		return nil, err
	}

	trows, err := s.db.QueryContext(ctx,
		`SELECT tool, COUNT(*), COALESCE(SUM(outcome='error'),0) FROM tool_intent GROUP BY tool`)
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var u ToolUsage
		if err := trows.Scan(&u.Tool, &u.Count, &u.Errors); err != nil {
			return nil, err
		}
		out.Tools = append(out.Tools, u)
	}
	if err := trows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out.Tools, func(i, j int) bool {
		if out.Tools[i].Count != out.Tools[j].Count {
			return out.Tools[i].Count > out.Tools[j].Count
		}
		return out.Tools[i].Tool < out.Tools[j].Tool
	})
	return out, nil
}
