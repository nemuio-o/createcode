package retention

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type knowledgeIndex struct {
	UpdatedAt  json.RawMessage `json:"updated_at"`
	UpdatedAtC json.RawMessage `json:"updatedAt"`
}

type knowledgeEntry struct {
	path string
	at   time.Time
	size int64
}

func (s *Sweeper) SweepKnowledge(ctx context.Context, policy Policy, dryRun bool) (Report, error) {
	report := newReport(TargetKnowledge, dryRun)
	entries, err := s.dir(s.Roots.Knowledge)
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return report, err
	}
	now := s.now()
	indexes := make([]knowledgeEntry, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			report.Skipped++
			continue
		}
		dir := filepath.Join(s.Roots.Knowledge, entry.Name())
		raw, readErr := s.file(filepath.Join(dir, "index.json"))
		if readErr != nil {
			report.Skipped++
			continue
		}
		var index knowledgeIndex
		if err := json.Unmarshal(raw, &index); err != nil {
			report.Skipped++
			continue
		}
		updated, ok := parseTimeValue(index.UpdatedAt, index.UpdatedAtC)
		if !ok || updated.IsZero() {
			report.Skipped++
			continue
		}
		indexes = append(indexes, knowledgeEntry{path: dir, at: updated, size: pathSize(dir, nil)})
	}
	sort.Slice(indexes, func(i, j int) bool {
		if indexes[i].at.Equal(indexes[j].at) {
			return indexes[i].path < indexes[j].path
		}
		return indexes[i].at.Before(indexes[j].at)
	})

	selected := map[string]string{}
	if cutoff, ok := ageCutoff(now, policy.MaxAgeDays); ok {
		for _, index := range indexes {
			if index.at.Before(cutoff) {
				selected[index.path] = "age"
			}
		}
	}
	if policy.MaxItems > 0 && len(indexes) > policy.MaxItems {
		for _, index := range indexes[:len(indexes)-policy.MaxItems] {
			selected[index.path] = "count"
		}
	}

	paths := make([]string, 0, len(selected))
	for path := range selected {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		size := int64(0)
		for _, index := range indexes {
			if index.path == path {
				size = index.size
				break
			}
		}
		entry := Entry{Path: path, Action: ActionDelete, Reason: selected[path], Bytes: size}
		if !dryRun {
			if err := s.removeTree(path); err != nil {
				entry.Error = err.Error()
			} else {
				entry.Removed = true
			}
		}
		report.add(entry)
	}
	return report, nil
}
