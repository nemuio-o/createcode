package retention

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type bgMeta struct {
	Status      string    `json:"status"`
	StartedAt   time.Time `json:"started_at"`
	FinishedAt  time.Time `json:"finished_at"`
	StartedAtC  time.Time `json:"startedAt"`
	FinishedAtC time.Time `json:"finishedAt"`
}

type bgExit struct {
	Status      string    `json:"status"`
	FinishedAt  time.Time `json:"finished_at"`
	FinishedAtC time.Time `json:"finishedAt"`
}

type finishedJob struct {
	path string
	at   time.Time
	size int64
}

func terminalBgStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "exited", "failed", "timeout", "killed":
		return true
	default:
		return false
	}
}

func (s *Sweeper) SweepBgJobs(ctx context.Context, policy Policy, dryRun bool) (Report, error) {
	report := newReport(TargetBgJobs, dryRun)
	entries, err := s.dir(s.Roots.BgJobs)
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return report, err
	}
	now := s.now()
	finished := make([]finishedJob, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || strings.HasPrefix(entry.Name(), ".") {
			report.Skipped++
			continue
		}
		dir := filepath.Join(s.Roots.BgJobs, entry.Name())
		meta := bgMeta{}
		metaRaw, readErr := s.file(filepath.Join(dir, "meta.json"))
		if readErr != nil {
			report.Skipped++
			continue
		}
		if err := json.Unmarshal(metaRaw, &meta); err != nil {
			report.Skipped++
			continue
		}
		exit := bgExit{}
		exitRaw, exitErr := s.file(filepath.Join(dir, "exit.json"))
		if exitErr == nil {
			_ = json.Unmarshal(exitRaw, &exit)
		}

		status := strings.TrimSpace(meta.Status)
		if status == "" {
			status = strings.TrimSpace(exit.Status)
		}
		if !terminalBgStatus(status) {
			report.Skipped++
			continue
		}
		finishedAt := firstTime(meta.FinishedAt, meta.FinishedAtC, exit.FinishedAt, exit.FinishedAtC)
		if finishedAt.IsZero() {
			finishedAt = firstTime(meta.StartedAt, meta.StartedAtC)
		}
		if finishedAt.IsZero() {
			report.Skipped++
			continue
		}
		finished = append(finished, finishedJob{
			path: dir,
			at:   finishedAt,
			size: pathSize(dir, nil),
		})
	}
	sort.Slice(finished, func(i, j int) bool {
		if finished[i].at.Equal(finished[j].at) {
			return finished[i].path < finished[j].path
		}
		return finished[i].at.Before(finished[j].at)
	})

	selected := map[string]string{}
	if cutoff, ok := ageCutoff(now, policy.MaxAgeDays); ok {
		for _, job := range finished {
			if job.at.Before(cutoff) {
				selected[job.path] = "age"
			}
		}
	}
	if policy.MaxItems > 0 && len(finished) > policy.MaxItems {
		for _, job := range finished[:len(finished)-policy.MaxItems] {
			selected[job.path] = "count"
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
		for _, job := range finished {
			if job.path == path {
				size = job.size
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

func firstTime(values ...time.Time) time.Time {
	for _, value := range values {
		if !value.IsZero() {
			return value
		}
	}
	return time.Time{}
}
