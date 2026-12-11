package session

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"time"
)

// DiskVolume reports filesystem capacity for the volume containing the
// CreateCode database. It is not an application quota or total app footprint.
type DiskVolume struct {
	TotalBytes     uint64 `json:"total_bytes"`
	FreeBytes      uint64 `json:"free_bytes"`
	AvailableBytes uint64 `json:"available_bytes"`
}

func checkedBlockBytes(blocks, blockSize uint64) (uint64, bool) {
	if blockSize == 0 || blocks > math.MaxUint64/blockSize {
		return 0, false
	}
	return blocks * blockSize, true
}

func validDiskVolume(total, free, available uint64) (*DiskVolume, error) {
	if total == 0 || free > total || available > free {
		return nil, errors.New("invalid filesystem capacity")
	}
	return &DiskVolume{TotalBytes: total, FreeBytes: free, AvailableBytes: available}, nil
}

func databaseVolumeDirectory(dbPath string) (string, bool) {
	path := strings.TrimSpace(dbPath)
	// URI and in-memory SQLite databases cannot be mapped to one local volume
	// without interpreting SQLite-specific URI semantics.
	if path == "" || path == ":memory:" || strings.HasPrefix(strings.ToLower(path), "file:") {
		return "", false
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = resolved
	}
	return filepath.Dir(absolute), true
}

// StorageStats is a read-only snapshot of local storage usage for a storage
// management view.
type StorageStats struct {
	ObservedAt   time.Time   `json:"observed_at"`
	PageSize     int         `json:"page_size"`
	PageCount    int         `json:"page_count"`
	FreePages    int         `json:"free_pages"`
	DBBytes      int64       `json:"db_bytes"`
	ReclaimBytes int64       `json:"reclaim_bytes"`
	Sessions     int         `json:"sessions"`
	Archived     int         `json:"archived"`
	Trashed      int         `json:"trashed"`
	Messages     int         `json:"messages"`
	MessageBytes int64       `json:"message_bytes"`
	Projects     int         `json:"projects"`
	Agents       int         `json:"agents"`
	DiskVolume   *DiskVolume `json:"disk_volume,omitempty"`
}

// StorageStats reports database size, reclaimable free pages and row/byte
// counts. It is read-only and never modifies the database.
func (s *Store) StorageStats(ctx context.Context) (*StorageStats, error) {
	st := &StorageStats{ObservedAt: time.Now().UTC()}
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&st.PageSize); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&st.PageCount); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&st.FreePages); err != nil {
		return nil, err
	}
	st.DBBytes = int64(st.PageSize) * int64(st.PageCount)
	st.ReclaimBytes = int64(st.PageSize) * int64(st.FreePages)

	counts := []struct {
		query string
		dest  *int
	}{
		{`SELECT COUNT(*) FROM sessions`, &st.Sessions},
		{`SELECT COUNT(*) FROM sessions WHERE archived=1`, &st.Archived},
		{`SELECT COUNT(*) FROM trashed_sessions`, &st.Trashed},
		{`SELECT COUNT(*) FROM messages`, &st.Messages},
		{`SELECT COUNT(*) FROM projects`, &st.Projects},
		{`SELECT COUNT(*) FROM agents`, &st.Agents},
	}
	for _, c := range counts {
		if err := s.db.QueryRowContext(ctx, c.query).Scan(c.dest); err != nil {
			return nil, err
		}
	}
	// LENGTH on TEXT counts characters; CAST to BLOB gives the byte size.
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(LENGTH(CAST(content AS BLOB))),0) FROM messages`).Scan(&st.MessageBytes); err != nil {
		return nil, err
	}
	if directory, ok := databaseVolumeDirectory(s.dbPath); ok {
		if volume, err := diskSpaceForPath(directory); err == nil {
			st.DiskVolume = volume
		}
	}
	return st, nil
}
