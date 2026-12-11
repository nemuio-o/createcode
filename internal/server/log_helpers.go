package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/run"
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

	key string
}

func parseLogSince(raw string) (time.Time, error) {
	ms, err := parseSince(raw, time.Now())
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(ms), nil
}

func parseSince(s string, now time.Time) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("--since requires a value")
	}
	if n, unit := s[:len(s)-1], s[len(s)-1]; strings.IndexByte("dhms", unit) >= 0 && n != "" {
		if d, err := strconv.Atoi(n); err == nil && d >= 0 {
			var dur time.Duration
			switch unit {
			case 'd':
				dur = time.Duration(d) * 24 * time.Hour
			case 'h':
				dur = time.Duration(d) * time.Hour
			case 'm':
				dur = time.Duration(d) * time.Minute
			case 's':
				dur = time.Duration(d) * time.Second
			}
			return now.Add(-dur).UnixMilli(), nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixMilli(), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UnixMilli(), nil
	}
	return 0, fmt.Errorf("invalid --since %q", s)
}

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

func mask(s string) string {
	if s == "" {
		return "(none)"
	}
	if len(s) <= 4 {
		return "****"
	}
	return s[:2] + "****" + s[len(s)-2:]
}
