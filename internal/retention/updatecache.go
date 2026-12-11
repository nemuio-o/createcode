package retention

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"time"
)

type updateCacheRecord struct {
	FetchedAt  json.RawMessage `json:"fetchedAt"`
	FetchedAtS json.RawMessage `json:"fetched_at"`
	ExpiresAt  json.RawMessage `json:"expiresAt"`
	ExpiresAtS json.RawMessage `json:"expires_at"`
}

func (s *Sweeper) SweepUpdateCache(ctx context.Context, policy Policy, dryRun bool) (Report, error) {
	report := newReport(TargetUpdateCache, dryRun)
	if err := ctx.Err(); err != nil {
		return report, err
	}
	path := s.Roots.UpdateCache
	info, err := s.info(path)
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return report, err
	}
	if info.IsDir() {
		report.Skipped++
		return report, nil
	}
	raw, err := s.file(path)
	if err != nil {
		report.Skipped++
		return report, nil
	}
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	var record updateCacheRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		report.Skipped++
		return report, nil
	}
	expires, ok := parseTimeValue(record.ExpiresAt, record.ExpiresAtS)
	if !ok {
		fetched, fetchedOK := parseTimeValue(record.FetchedAt, record.FetchedAtS)
		if !fetchedOK || fetched.IsZero() {
			report.Skipped++
			return report, nil
		}
		if policy.MaxAgeDays <= 0 {
			report.Skipped++
			return report, nil
		}
		expires = fetched.Add(time.Duration(policy.MaxAgeDays) * 24 * time.Hour)
	}
	now := s.now()
	if now.Before(expires) {
		return report, nil
	}
	entry := Entry{Path: path, Action: ActionDelete, Reason: "ttl", Bytes: info.Size()}
	if !dryRun {
		if err := s.removePath(path); err != nil {
			entry.Error = err.Error()
		} else {
			entry.Removed = true
		}
	}
	report.add(entry)
	return report, nil
}

func parseTimeValue(values ...json.RawMessage) (time.Time, bool) {
	for _, raw := range values {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var text string
		if err := json.Unmarshal(raw, &text); err == nil {
			if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil && !parsed.IsZero() {
				return parsed, true
			}
			if parsed, err := time.Parse(time.RFC3339, text); err == nil && !parsed.IsZero() {
				return parsed, true
			}
			var number json.Number
			if err := json.Unmarshal([]byte(text), &number); err == nil {
				if value, err := number.Int64(); err == nil && value > 0 {
					return unixValue(value), true
				}
			}
			continue
		}
		var value int64
		if err := json.Unmarshal(raw, &value); err == nil && value > 0 {
			return unixValue(value), true
		}
		var number json.Number
		if err := json.Unmarshal(raw, &number); err == nil {
			if value, err := number.Int64(); err == nil && value > 0 {
				return unixValue(value), true
			}
		}
	}
	return time.Time{}, false
}

func unixValue(value int64) time.Time {
	if value <= 0 {
		return time.Time{}
	}
	if value >= 1_000_000_000_000 {
		return time.UnixMilli(value)
	}
	return time.Unix(value, 0)
}
