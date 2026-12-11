package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/share"
)

const (
	defaultLogTail = 100
	maxAuditLine   = 1 << 20
)

type logEntry struct {
	Time      int64  `json:"time"`
	Kind      string `json:"kind"`
	SessionID string `json:"session_id"`
	Detail    string `json:"detail"`

	// key identifies one source row so follow mode can print it once.
	key string
}

type logOptions struct {
	SessionID string
	Since     time.Time
	Tail      int
	JSON      bool
	Follow    bool
}

func logsCmd(args []string) error {
	opts, err := parseLogArgs(args)
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	rs, err := run.New(st.DB())
	if err != nil {
		return err
	}
	if opts.Follow {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return followLogs(ctx, rs, opts, os.Stdout)
	}
	entries, err := collectLogEntries(context.Background(), rs, opts.SessionID, opts.Since, opts.Tail)
	if err != nil {
		return err
	}
	return writeLogEntries(os.Stdout, entries, opts.JSON)
}

func parseLogArgs(args []string) (logOptions, error) {
	opts := logOptions{Tail: defaultLogTail}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--tail" || arg == "--limit":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("%s requires a value", arg)
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return opts, fmt.Errorf("invalid %s %q", arg, args[i])
			}
			opts.Tail = n
		case strings.HasPrefix(arg, "--tail="):
			n, err := strconv.Atoi(strings.TrimPrefix(arg, "--tail="))
			if err != nil || n < 1 {
				return opts, fmt.Errorf("invalid --tail %q", arg)
			}
			opts.Tail = n
		case strings.HasPrefix(arg, "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(arg, "--limit="))
			if err != nil || n < 1 {
				return opts, fmt.Errorf("invalid --limit %q", arg)
			}
			opts.Tail = n
		case arg == "--session":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--session requires a value")
			}
			i++
			opts.SessionID = args[i]
		case strings.HasPrefix(arg, "--session="):
			opts.SessionID = strings.TrimPrefix(arg, "--session=")
		case arg == "--since":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--since requires a value")
			}
			i++
			since, err := parseLogSince(args[i])
			if err != nil {
				return opts, err
			}
			opts.Since = since
		case strings.HasPrefix(arg, "--since="):
			since, err := parseLogSince(strings.TrimPrefix(arg, "--since="))
			if err != nil {
				return opts, err
			}
			opts.Since = since
		case arg == "--json":
			opts.JSON = true
		case arg == "--follow":
			opts.Follow = true
		default:
			return opts, fmt.Errorf("usage: createcode logs [--session ID] [--tail N] [--since 1h] [--json] [--follow]")
		}
	}
	return opts, nil
}

// parseLogSince accepts the same duration/date forms as the search command
// (for example 1h, 7d, 2026-10-01 or an RFC3339 timestamp).
func parseLogSince(raw string) (time.Time, error) {
	ms, err := parseSince(raw, time.Now())
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(ms), nil
}

// collectLogs merges recent runs, tool intents, jobs and approval audit events
// into one time-ordered list.
func collectLogs(ctx context.Context, st *session.Store, sessionID string, limit int) ([]logEntry, error) {
	rs, err := run.New(st.DB())
	if err != nil {
		return nil, err
	}
	return collectLogEntries(ctx, rs, sessionID, time.Time{}, limit)
}

func collectLogEntries(ctx context.Context, rs *run.Store, sessionID string, since time.Time, limit int) ([]logEntry, error) {
	if limit <= 0 {
		limit = defaultLogTail
	}
	var sinceMS int64
	if !since.IsZero() {
		sinceMS = since.UnixMilli()
	}
	runs, err := rs.ListRunsSince(ctx, sessionID, sinceMS, limit)
	if err != nil {
		return nil, err
	}
	intents, err := rs.ListIntentsSince(ctx, sessionID, sinceMS, limit)
	if err != nil {
		return nil, err
	}
	jobs, err := rs.ListJobs(ctx, "")
	if err != nil {
		return nil, err
	}
	filteredJobs := make([]run.Job, 0, len(jobs))
	for _, j := range jobs {
		if sessionID != "" && j.SessionID != sessionID {
			continue
		}
		if sinceMS > 0 && j.CreatedAt < sinceMS {
			continue
		}
		filteredJobs = append(filteredJobs, j)
	}
	out := ledgerEntriesFrom(runs, intents, filteredJobs)
	audit, err := readAuditEntries(sessionID, sinceMS)
	if err != nil {
		return nil, err
	}
	out = append(out, audit...)
	return sortAndTrimLogEntries(out, limit), nil
}

// ledgerEntriesFrom converts ledger rows into display events. Callers are
// responsible for filtering by session and time.
func ledgerEntriesFrom(runs []run.Run, intents []run.Intent, jobs []run.Job) []logEntry {
	out := make([]logEntry, 0, len(runs)+len(intents)+len(jobs))
	for _, r := range runs {
		out = append(out, logEntry{
			Time:      r.CreatedAt,
			Kind:      "run",
			SessionID: r.SessionID,
			Detail: logDetail(fmt.Sprintf("status=%s turns=%d goal=%s",
				r.Status, r.Turns, truncateRunes(nonEmpty(r.Goal, "(none)"), 60)), 160),
			key: "run:" + r.ID,
		})
	}
	for _, it := range intents {
		out = append(out, logEntry{
			Time:      it.StartedAt,
			Kind:      "intent",
			SessionID: it.SessionID,
			Detail:    logDetail(fmt.Sprintf("tool=%s outcome=%s", it.Tool, it.Outcome), 160),
			key:       "intent:" + it.ID,
		})
	}
	for _, j := range jobs {
		out = append(out, logEntry{
			Time:      j.CreatedAt,
			Kind:      "job",
			SessionID: j.SessionID,
			Detail:    logDetail(fmt.Sprintf("status=%s prompt=%s", j.Status, truncateRunes(j.Prompt, 60)), 160),
			key:       "job:" + j.ID,
		})
	}
	return out
}

type auditRecord struct {
	Time      string `json:"time"`
	SessionID string `json:"session_id"`
	Session   string `json:"session"`
	Mode      string `json:"mode"`
	Tool      string `json:"tool"`
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
	Command   string `json:"command"`
}

// readAuditEntries reads the approval audit JSONL (including the rotated .N
// siblings) and returns matching events. Missing files are not an error.
func readAuditEntries(sessionID string, sinceMS int64) ([]logEntry, error) {
	var out []logEntry
	for _, path := range auditLogPaths() {
		entries, err := readAuditFile(path, sessionID, sinceMS)
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
	}
	return out, nil
}

func auditLogPaths() []string {
	log := approval.DefaultAuditLog()
	if log == nil || strings.TrimSpace(log.Path) == "" {
		return nil
	}
	base := log.Path
	paths := []string{base}
	for i := 1; i <= 9; i++ {
		paths = append(paths, fmt.Sprintf("%s.%d", base, i))
	}
	return paths
}

func readAuditFile(path, sessionID string, sinceMS int64) ([]logEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []logEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), maxAuditLine)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec auditRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		sid := rec.SessionID
		if sid == "" {
			sid = rec.Session
		}
		if sessionID != "" && sid != sessionID {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, rec.Time)
		var ms int64
		if err == nil {
			ms = ts.UnixMilli()
		}
		if sinceMS > 0 && ms < sinceMS {
			continue
		}
		detail := fmt.Sprintf("mode=%s tool=%s decision=%s reason=%s",
			rec.Mode, rec.Tool, rec.Decision, rec.Reason)
		if strings.TrimSpace(rec.Command) != "" {
			detail += " command=" + truncateRunes(rec.Command, 80)
		}
		out = append(out, logEntry{
			Time:      ms,
			Kind:      "audit",
			SessionID: sid,
			Detail:    logDetail(detail, 200),
			key:       fmt.Sprintf("audit:%s:%d", filepath.Clean(path), lineNo),
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func sortAndTrimLogEntries(entries []logEntry, limit int) []logEntry {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Time == entries[j].Time {
			return entries[i].key < entries[j].key
		}
		return entries[i].Time > entries[j].Time
	})
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	if entries == nil {
		return []logEntry{}
	}
	return entries
}

// followLogs prints the current window, then polls for new rows until ctx is
// cancelled. It never leaves a goroutine behind: the only timer is stopped by
// the deferred call and the loop itself owns the wait.
func followLogs(ctx context.Context, rs *run.Store, opts logOptions, w io.Writer) error {
	if opts.Tail <= 0 {
		opts.Tail = defaultLogTail
	}
	entries, err := collectLogEntries(ctx, rs, opts.SessionID, opts.Since, opts.Tail)
	if err != nil {
		return err
	}
	if err := writeLogEntries(w, entries, opts.JSON); err != nil {
		return err
	}
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		seen[e.key] = true
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			more, err := collectLogEntries(ctx, rs, opts.SessionID, opts.Since, opts.Tail)
			if err != nil {
				return err
			}
			fresh := make([]logEntry, 0)
			for _, e := range more {
				if seen[e.key] {
					continue
				}
				seen[e.key] = true
				fresh = append(fresh, e)
			}
			if len(fresh) == 0 {
				continue
			}
			fresh = sortAndTrimLogEntries(fresh, opts.Tail)
			if err := writeLogEntries(w, fresh, opts.JSON); err != nil {
				return err
			}
		}
	}
}

func writeLogEntries(w io.Writer, entries []logEntry, jsonOut bool) error {
	if jsonOut {
		for _, e := range entries {
			b, err := json.Marshal(e)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(w, string(b)); err != nil {
				return err
			}
		}
		return nil
	}
	if len(entries) == 0 {
		fmt.Fprintln(os.Stderr, "no activity")
		return nil
	}
	for _, e := range entries {
		if _, err := fmt.Fprintf(w, "%s  %-6s  %s  %s\n",
			time.UnixMilli(e.Time).Format("2006-01-02 15:04:05"), e.Kind, e.SessionID, e.Detail); err != nil {
			return err
		}
	}
	return nil
}

// logDetail redacts likely credentials and known environment secret values
// before truncating. Masking happens first so a cut can never expose part of a
// longer secret.
func logDetail(s string, max int) string {
	for _, secret := range logSecretValues() {
		if len(secret) < 4 || !strings.Contains(s, secret) {
			continue
		}
		s = strings.ReplaceAll(s, secret, mask(secret))
	}
	s = share.MaskText(s)
	return truncateRunes(s, max)
}

// logSecretValues mirrors the audit package's environment heuristic: values of
// *_KEY, TOKEN, PASSWORD and SECRET variables must never reach a log line.
func logSecretValues() []string {
	seen := map[string]bool{}
	values := make([]string, 0)
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || value == "" || seen[value] {
			continue
		}
		if len(value) < 4 {
			continue
		}
		up := strings.ToUpper(name)
		if strings.Contains(up, "_KEY") || strings.Contains(up, "TOKEN") ||
			strings.Contains(up, "PASSWORD") || strings.Contains(up, "SECRET") {
			seen[value] = true
			values = append(values, value)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return values
}

func nonEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
