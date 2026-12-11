// Package trigger watches workspace files and fires prompt rules when a path
// matching a glob changes (event-driven tasks).
package trigger

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
)

// Trigger is a path-glob to prompt rule.
type Trigger struct {
	Name   string `json:"name"`
	Glob   string `json:"glob"`
	Prompt string `json:"prompt"`
}

// Config is the parsed .createcode/triggers.json.
type Config struct {
	Triggers []Trigger `json:"triggers"`
}

// Load reads <root>/.createcode/triggers.json (missing/invalid => empty).
func Load(root string) Config {
	data, err := os.ReadFile(filepath.Join(root, ".createcode", "triggers.json"))
	if err != nil {
		return Config{}
	}
	var cfg Config
	if json.Unmarshal(data, &cfg) != nil {
		return Config{}
	}
	return cfg
}

// Save writes <root>/.createcode/triggers.json.
func Save(root string, cfg Config) error {
	dir := filepath.Join(root, ".createcode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "triggers.json"), append(data, '\n'), 0o644)
}

// Snapshot maps workspace-relative paths to their modification time.
type State map[string]int64

// Snapshot records the modification time of every file under root, skipping
// .git. A missing root is an error.
func Snapshot(root string) (State, error) {
	if _, err := os.Stat(root); err != nil {
		return nil, err
	}
	snap := State{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		snap[filepath.ToSlash(rel)] = info.ModTime().UnixNano()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return snap, nil
}

// Changes returns the sorted paths added, modified, or deleted between two
// snapshots.
func Changes(before, after State) []string {
	var out []string
	for p, t := range after {
		if bt, ok := before[p]; !ok || bt != t {
			out = append(out, p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// ValidateGlob accepts workspace-relative path patterns and verifies each
// segment with Go's path.Match syntax. A segment equal to ** is reserved for
// recursive matching by Match.
func ValidateGlob(pattern string) error {
	normalized := normalizeGlob(pattern)
	if normalized == "" {
		return fmt.Errorf("file pattern is required")
	}
	if strings.HasPrefix(normalized, "/") || (len(normalized) >= 3 && normalized[1] == ':' && normalized[2] == '/') {
		return fmt.Errorf("file pattern must be relative to the workspace")
	}
	for _, segment := range strings.Split(normalized, "/") {
		if segment == ".." {
			return fmt.Errorf("file pattern cannot leave the workspace")
		}
		if segment == "" || segment == "**" {
			continue
		}
		if _, err := path.Match(segment, ""); err != nil {
			return fmt.Errorf("invalid file pattern: %w", err)
		}
	}
	return nil
}

func normalizeGlob(value string) string {
	value = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "\\", "/"))
	for strings.HasPrefix(value, "./") {
		value = value[2:]
	}
	for strings.Contains(value, "//") {
		value = strings.ReplaceAll(value, "//", "/")
	}
	return strings.TrimSuffix(value, "/")
}

func matchGlob(pattern, candidate string) bool {
	normalized := normalizeGlob(pattern)
	if normalized == "" || candidate == "" {
		return false
	}
	if !strings.Contains(normalized, "**") {
		return approval.MatchPath(pattern, candidate)
	}
	file := strings.ToLower(filepath.ToSlash(candidate))
	file = strings.TrimPrefix(file, "./")
	patternSegments := strings.Split(normalized, "/")
	fileSegments := strings.Split(file, "/")
	type position struct{ pattern, file int }
	memo := make(map[position]bool)
	seen := make(map[position]bool)
	var match func(int, int) bool
	match = func(patternIndex, fileIndex int) bool {
		at := position{patternIndex, fileIndex}
		if seen[at] {
			return memo[at]
		}
		seen[at] = true
		result := false
		if patternIndex == len(patternSegments) {
			result = fileIndex == len(fileSegments)
		} else if patternSegments[patternIndex] == "**" {
			result = match(patternIndex+1, fileIndex) || (fileIndex < len(fileSegments) && match(patternIndex, fileIndex+1))
		} else if fileIndex < len(fileSegments) {
			if segmentMatches, err := path.Match(patternSegments[patternIndex], fileSegments[fileIndex]); err == nil && segmentMatches {
				result = match(patternIndex+1, fileIndex+1)
			}
		}
		memo[at] = result
		return result
	}
	return match(0, 0)
}

// Event is a fired trigger and the changed paths that matched it.
type Event struct {
	Trigger Trigger
	Changed []string
}

// Match returns one event per trigger whose glob matches a changed path.
func Match(cfg Config, changed []string) []Event {
	var out []Event
	for _, t := range cfg.Triggers {
		var hit []string
		for _, p := range changed {
			if matchGlob(t.Glob, p) {
				hit = append(hit, p)
			}
		}
		if len(hit) > 0 {
			out = append(out, Event{Trigger: t, Changed: hit})
		}
	}
	return out
}

// Watch polls root every interval and calls onEvent for each trigger that
// matched a change since the previous poll, until ctx is done.
func Watch(ctx context.Context, root string, cfg Config, interval time.Duration, onEvent func(Event)) error {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	prev, err := Snapshot(root)
	if err != nil {
		return err
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			cur, err := Snapshot(root)
			if err != nil {
				continue
			}
			changed := Changes(prev, cur)
			prev = cur
			if len(changed) == 0 {
				continue
			}
			for _, ev := range Match(cfg, changed) {
				onEvent(ev)
			}
			if ctx.Err() != nil {
				return nil
			}
		}
	}
}
