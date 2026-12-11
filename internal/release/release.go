// Package release provides version and release-note helpers for the
// update/version display.
package release

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

// Entry is one release note section of a changelog.
type Entry struct {
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Notes   []string `json:"notes"`
}

// ParseChangelog reads changelog text and returns its entries in file order.
// A section starts with a line beginning "## " followed by a version, optionally
// in brackets and optionally " - <date>". Non-empty lines until the next section
// are the notes (a leading "- " bullet marker is stripped).
func ParseChangelog(r io.Reader) ([]Entry, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var entries []Entry
	var cur *Entry
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			e := parseHeader(strings.TrimSpace(strings.TrimPrefix(trimmed, "## ")))
			entries = append(entries, e)
			cur = &entries[len(entries)-1]
			continue
		}
		if cur == nil || trimmed == "" {
			continue
		}
		cur.Notes = append(cur.Notes, strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

func parseHeader(s string) Entry {
	e := Entry{}
	if i := strings.Index(s, " - "); i >= 0 {
		e.Date = strings.TrimSpace(s[i+3:])
		s = strings.TrimSpace(s[:i])
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	}
	e.Version = strings.TrimSpace(s)
	return e
}

// CompareVersions compares two dotted numeric versions (an optional leading "v"
// and non-numeric suffixes such as "-rc1" or "+build" are ignored). Missing
// segments are treated as zero. It returns -1, 0, or 1.
func CompareVersions(a, b string) int {
	as, bs := parseVersion(a), parseVersion(b)
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		var av, bv int
		if i < len(as) {
			av = as[i]
		}
		if i < len(bs) {
			bv = bs[i]
		}
		if av != bv {
			if av < bv {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Newer reports whether candidate is a newer version than current.
func Newer(current, candidate string) bool { return CompareVersions(candidate, current) > 0 }

func parseVersion(s string) []int {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	var out []int
	for _, part := range strings.Split(s, ".") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}
