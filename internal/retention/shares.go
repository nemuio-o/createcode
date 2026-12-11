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

type shareRecord struct {
	ExpiresAt  json.RawMessage `json:"expires_at"`
	ExpiresAtC json.RawMessage `json:"expiresAt"`
}

func (s *Sweeper) SweepShares(ctx context.Context, policy Policy, dryRun bool) (Report, error) {
	report := newReport(TargetShares, dryRun)
	entries, err := s.dir(s.Roots.Shares)
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return report, err
	}
	now := s.now()
	type expiredShare struct {
		path string
		size int64
		at   time.Time
	}
	expired := make([]expiredShare, 0)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		name := entry.Name()
		if !isRegular(entry) || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			report.Skipped++
			continue
		}
		path := filepath.Join(s.Roots.Shares, name)
		raw, readErr := s.file(path)
		if readErr != nil {
			report.Skipped++
			continue
		}
		var record shareRecord
		if err := json.Unmarshal(raw, &record); err != nil {
			report.Skipped++
			continue
		}
		expires, ok := parseTimeValue(record.ExpiresAt, record.ExpiresAtC)
		if !ok || expires.IsZero() {
			report.Skipped++
			continue
		}
		info, statErr := entry.Info()
		size := int64(0)
		if statErr == nil {
			size = info.Size()
		}
		if !now.Before(expires) {
			expired = append(expired, expiredShare{path: path, size: size, at: expires})
		}
	}
	sort.Slice(expired, func(i, j int) bool {
		if expired[i].at.Equal(expired[j].at) {
			return expired[i].path < expired[j].path
		}
		return expired[i].at.Before(expired[j].at)
	})
	for _, share := range expired {
		entry := Entry{Path: share.path, Action: ActionDelete, Reason: "expired", Bytes: share.size}
		if !dryRun {
			if err := s.removePath(share.path); err != nil {
				entry.Error = err.Error()
			} else {
				entry.Removed = true
			}
		}
		report.add(entry)
	}
	return report, nil
}
