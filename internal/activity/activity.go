// Package activity merges recent runs, tool intents and jobs into one
// time-ordered list, for the CLI log view and the server's session log API.
package activity

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

// Entry is one line of activity.
type Entry struct {
	Time      int64  `json:"time"`
	Kind      string `json:"kind"`
	SessionID string `json:"session_id"`
	Detail    string `json:"detail"`
}

// Collect merges recent runs, tool intents, and jobs into one time-ordered
// list, newest first, capped at limit.
func Collect(ctx context.Context, st *session.Store, sessionID string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 20
	}
	rs, err := run.New(st.DB())
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	runs, err := rs.ListRunsBySession(ctx, sessionID, limit)
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		out = append(out, Entry{r.CreatedAt, "run", r.SessionID,
			fmt.Sprintf("status=%s turns=%d goal=%s", r.Status, r.Turns, core.TruncateRunes(nonEmpty(r.Goal, "(none)"), 60))})
	}
	intents, err := rs.ListIntents(ctx, sessionID, limit)
	if err != nil {
		return nil, err
	}
	for _, it := range intents {
		out = append(out, Entry{it.StartedAt, "intent", it.SessionID,
			fmt.Sprintf("tool=%s outcome=%s", it.Tool, it.Outcome)})
	}
	jobs, err := rs.ListJobs(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		if sessionID != "" && j.SessionID != sessionID {
			continue
		}
		out = append(out, Entry{j.CreatedAt, "job", j.SessionID,
			fmt.Sprintf("status=%s prompt=%s", j.Status, core.TruncateRunes(j.Prompt, 60))})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func nonEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
