package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CFLogsTool reads a deployed Cloudflare Worker's live logs for a bounded time
// with `wrangler tail --format json`. It is read-only and every call needs
// approval. Output values that look like credentials are redacted.
type CFLogsTool struct {
	WS   *Workspace
	Exec wranglerExec // nil runs the real wrangler; tests use a fake
}

func (CFLogsTool) Name() string { return "cf_logs" }
func (CFLogsTool) Description() string {
	return "Read a deployed Cloudflare Worker's live logs for a bounded time via `wrangler tail <worker> --format json` (default 15s, max 120s, at most 500 lines). Optional status and search filters. Read-only; needs approval."
}
func (CFLogsTool) RequiresApproval() bool { return true }
func (CFLogsTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"worker":{"type":"string","description":"Worker (script) name; omit to use the config's worker"},"seconds":{"type":"integer","description":"How long to tail in seconds (default 15, max 120)"},"status":{"type":"string","description":"Keep only this outcome or HTTP status code"},"search":{"type":"string","description":"Keep only lines containing this text (case-insensitive)"}}}`)
}

func (t CFLogsTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Worker  string `json:"worker"`
		Seconds int    `json:"seconds"`
		Status  string `json:"status"`
		Search  string `json:"search"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	worker := strings.TrimSpace(a.Worker)
	if leadingFlag(worker) {
		return Result{}, fmt.Errorf("worker must be a name, not a flag: %q", worker)
	}
	if err := requireWrangler(t.Exec); err != nil {
		return Result{}, err
	}
	seconds := clampSeconds(a.Seconds)

	run := t.Exec
	if run == nil {
		run = runWrangler
	}
	dir := ""
	if t.WS != nil {
		dir = t.WS.Root
	}
	tctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	stdout, stderr, err := run(tctx, dir, cfLogsArgs(worker, cfLogsMaxLines))
	interrupted := tctx.Err() == context.DeadlineExceeded
	if err != nil && !interrupted && strings.TrimSpace(stdout) == "" {
		return Result{}, fmt.Errorf("wrangler tail failed: %v: %s", err, scrubSecrets(strings.TrimSpace(stderr)))
	}
	lines := filterTail(stdout, a.Status, a.Search)
	title := "cf_logs"
	if worker != "" {
		title += " " + worker
	}
	if len(lines) == 0 {
		msg := "no log lines during " + strconv.Itoa(seconds) + "s"
		if s := strings.TrimSpace(stderr); s != "" && !interrupted {
			msg += "\n" + scrubSecrets(s)
		}
		return Result{Title: title, Output: msg, Metadata: map[string]any{"worker": worker, "seconds": seconds}}, nil
	}
	out := scrubSecrets(strings.Join(lines, "\n"))
	if len(lines) >= cfLogsMaxLines {
		out += fmt.Sprintf("\n... (kept the first %d lines)", cfLogsMaxLines)
	}
	return Result{
		Title:    title,
		Output:   out,
		Metadata: map[string]any{"worker": worker, "seconds": seconds, "lines": len(lines)},
	}, nil
}

// tailRecord is the part of one `wrangler tail --format json` object the tool
// reads.
type tailRecord struct {
	Outcome        string `json:"outcome"`
	ScriptName     string `json:"scriptName"`
	EventTimestamp int64  `json:"eventTimestamp"`
	Logs           []struct {
		Message []any  `json:"message"`
		Level   string `json:"level"`
	} `json:"logs"`
	Exceptions []struct {
		Name    string `json:"name"`
		Message string `json:"message"`
	} `json:"exceptions"`
	Event struct {
		Request struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
		Response struct {
			Status int `json:"status"`
		} `json:"response"`
	} `json:"event"`
}

// filterTail turns raw tail output into readable lines and keeps the ones a
// status (outcome or HTTP status) and search text select. A line that is not a
// tail record is kept as text so a startup error is not dropped.
func filterTail(stdout, status, search string) []string {
	status = strings.TrimSpace(status)
	search = strings.ToLower(strings.TrimSpace(search))
	var out []string
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		rec, ok := parseTailLine(line)
		text, httpStatus := line, ""
		if ok {
			text, httpStatus = renderTail(rec), strconv.Itoa(rec.Event.Response.Status)
		}
		if status != "" && !tailStatusMatch(rec, ok, status, httpStatus, text) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(text), search) {
			continue
		}
		out = append(out, text)
		if len(out) >= cfLogsMaxLines {
			break
		}
	}
	return out
}

func parseTailLine(line string) (tailRecord, bool) {
	var rec tailRecord
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		return tailRecord{}, false
	}
	if rec.Outcome == "" && rec.Event.Request.URL == "" && len(rec.Logs) == 0 && len(rec.Exceptions) == 0 {
		return tailRecord{}, false
	}
	return rec, true
}

func tailStatusMatch(rec tailRecord, ok bool, status, httpStatus, text string) bool {
	if !ok {
		return strings.Contains(strings.ToLower(text), strings.ToLower(status))
	}
	return strings.EqualFold(rec.Outcome, status) || httpStatus == status ||
		strings.Contains(strings.ToLower(text), strings.ToLower(status))
}

// renderTail turns one tail record into a readable line.
func renderTail(rec tailRecord) string {
	var b strings.Builder
	if rec.EventTimestamp > 0 {
		b.WriteString(time.UnixMilli(rec.EventTimestamp).UTC().Format("15:04:05"))
		b.WriteString(" ")
	}
	if m := rec.Event.Request.Method; m != "" {
		b.WriteString(m + " ")
	}
	if u := rec.Event.Request.URL; u != "" {
		b.WriteString(u + " ")
	}
	if st := rec.Event.Response.Status; st > 0 {
		fmt.Fprintf(&b, "%d ", st)
	}
	if rec.Outcome != "" {
		b.WriteString("[" + rec.Outcome + "] ")
	}
	var msgs []string
	for _, lg := range rec.Logs {
		if m := tailMessage(lg.Message); m != "" {
			msgs = append(msgs, m)
		}
	}
	for _, ex := range rec.Exceptions {
		if m := strings.TrimSpace(ex.Name + ": " + ex.Message); m != "" {
			msgs = append(msgs, m)
		}
	}
	if len(msgs) > 0 {
		b.WriteString(strings.Join(msgs, " | "))
	}
	return strings.TrimSpace(b.String())
}

// tailMessage joins a console log message, whose parts may be strings, numbers,
// or nested JSON, into one string.
func tailMessage(parts []any) string {
	var b strings.Builder
	for _, p := range parts {
		switch v := p.(type) {
		case string:
			b.WriteString(v)
		case nil:
		default:
			if data, err := json.Marshal(v); err == nil {
				b.Write(data)
			}
		}
	}
	return strings.TrimSpace(b.String())
}
