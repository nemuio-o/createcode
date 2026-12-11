package retention

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Target string

const (
	TargetBgJobs      Target = "bgjobs"
	TargetShares      Target = "shares"
	TargetKnowledge   Target = "knowledge"
	TargetAudit       Target = "audit"
	TargetUpdateCache Target = "update-cache"
)

const (
	ActionDelete = "delete"
	ActionRotate = "rotate"
)

type Policy struct {
	MaxAgeDays int   `json:"max_age_days"`
	MaxItems   int   `json:"max_items"`
	MaxBytes   int64 `json:"max_bytes"`
}

type Policies struct {
	BgJobs      Policy `json:"bgjobs"`
	Shares      Policy `json:"shares"`
	Knowledge   Policy `json:"knowledge"`
	Audit       Policy `json:"audit"`
	UpdateCache Policy `json:"update_cache"`
}

type Entry struct {
	Path    string `json:"path"`
	Action  string `json:"action"`
	Reason  string `json:"reason,omitempty"`
	Bytes   int64  `json:"bytes"`
	Removed bool   `json:"removed"`
	Error   string `json:"error,omitempty"`
}

type Report struct {
	Target  Target  `json:"target"`
	DryRun  bool    `json:"dry_run"`
	Entries []Entry `json:"entries"`
	Bytes   int64   `json:"bytes"`
	Deleted int     `json:"deleted"`
	Rotated int     `json:"rotated"`
	Failed  int     `json:"failed"`
	Skipped int     `json:"skipped"`
}

// defaultAuditBase is the audit log name the approval audit trail writes.
const defaultAuditBase = "approvals.log"

type Roots struct {
	BgJobs    string
	Shares    string
	Knowledge string
	Audit     string
	// AuditBase is the basename of the audit log the sweeper may touch. Only
	// files with this basename (or its numeric rotations) are considered, so a
	// custom audit directory cannot cause unrelated logs to be deleted.
	AuditBase   string
	UpdateCache string
}

func DefaultPolicies() Policies {
	return Policies{
		BgJobs:      Policy{MaxAgeDays: 7, MaxItems: 200},
		Shares:      Policy{},
		Knowledge:   Policy{MaxAgeDays: 30},
		Audit:       Policy{MaxAgeDays: 30, MaxBytes: 10 << 20},
		UpdateCache: Policy{MaxAgeDays: 1},
	}
}

func RootsFor(base string) Roots {
	base = filepath.Clean(base)
	return Roots{
		BgJobs:      filepath.Join(base, "bgjobs"),
		Shares:      filepath.Join(base, "shares"),
		Knowledge:   filepath.Join(base, "knowledge"),
		Audit:       filepath.Join(base, "audit"),
		AuditBase:   defaultAuditBase,
		UpdateCache: filepath.Join(base, "update-cache.json"),
	}
}

func DefaultRoots() (Roots, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Roots{}, fmt.Errorf("resolve home directory: %w", err)
	}
	roots := RootsFor(filepath.Join(home, ".createcode"))
	if dir := filepath.Clean(os.Getenv("CREATECODE_SHARES_DIR")); dir != "." && dir != "" {
		roots.Shares = dir
	}
	if logPath := filepath.Clean(os.Getenv("CREATECODE_APPROVAL_LOG")); logPath != "." && logPath != "" {
		roots.Audit = filepath.Dir(logPath)
		roots.AuditBase = filepath.Base(logPath)
	}
	return roots, nil
}

type Sweeper struct {
	Roots Roots
	Now   func() time.Time

	readDir   func(string) ([]os.DirEntry, error)
	readFile  func(string) ([]byte, error)
	stat      func(string) (os.FileInfo, error)
	remove    func(string) error
	removeAll func(string) error
	rename    func(string, string) error
}

func New(roots Roots) *Sweeper {
	return &Sweeper{
		Roots:     roots,
		Now:       time.Now,
		readDir:   os.ReadDir,
		readFile:  os.ReadFile,
		stat:      os.Stat,
		remove:    os.Remove,
		removeAll: os.RemoveAll,
		rename:    os.Rename,
	}
}

func NewAt(base string) *Sweeper { return New(RootsFor(base)) }

func Default() (*Sweeper, error) {
	roots, err := DefaultRoots()
	if err != nil {
		return nil, err
	}
	return New(roots), nil
}

func (s *Sweeper) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Sweeper) dir(path string) ([]os.DirEntry, error) {
	if s.readDir != nil {
		return s.readDir(path)
	}
	return os.ReadDir(path)
}

func (s *Sweeper) file(path string) ([]byte, error) {
	if s.readFile != nil {
		return s.readFile(path)
	}
	return os.ReadFile(path)
}

func (s *Sweeper) info(path string) (os.FileInfo, error) {
	if s.stat != nil {
		return s.stat(path)
	}
	return os.Stat(path)
}

func (s *Sweeper) removePath(path string) error {
	if s.remove != nil {
		return s.remove(path)
	}
	return os.Remove(path)
}

func (s *Sweeper) removeTree(path string) error {
	if s.removeAll != nil {
		return s.removeAll(path)
	}
	return os.RemoveAll(path)
}

func (s *Sweeper) renamePath(oldPath, newPath string) error {
	if s.rename != nil {
		return s.rename(oldPath, newPath)
	}
	return os.Rename(oldPath, newPath)
}

func (s *Sweeper) Sweep(ctx context.Context, target Target, policy Policy, dryRun bool) (Report, error) {
	switch target {
	case TargetBgJobs:
		return s.SweepBgJobs(ctx, policy, dryRun)
	case TargetShares:
		return s.SweepShares(ctx, policy, dryRun)
	case TargetKnowledge:
		return s.SweepKnowledge(ctx, policy, dryRun)
	case TargetAudit:
		return s.SweepAudit(ctx, policy, dryRun)
	case TargetUpdateCache:
		return s.SweepUpdateCache(ctx, policy, dryRun)
	default:
		return Report{Target: target, DryRun: dryRun}, fmt.Errorf("unknown retention target %q", target)
	}
}

func (s *Sweeper) SweepAll(ctx context.Context, policies Policies, dryRun bool) ([]Report, error) {
	targets := []struct {
		target Target
		policy Policy
	}{
		{TargetBgJobs, policies.BgJobs},
		{TargetShares, policies.Shares},
		{TargetKnowledge, policies.Knowledge},
		{TargetAudit, policies.Audit},
		{TargetUpdateCache, policies.UpdateCache},
	}
	reports := make([]Report, 0, len(targets))
	var errs []error
	for _, item := range targets {
		report, err := s.Sweep(ctx, item.target, item.policy, dryRun)
		reports = append(reports, report)
		if err != nil {
			errs = append(errs, err)
		}
	}
	return reports, errors.Join(errs...)
}

func newReport(target Target, dryRun bool) Report {
	return Report{Target: target, DryRun: dryRun, Entries: []Entry{}}
}

func (r *Report) add(entry Entry) {
	r.Entries = append(r.Entries, entry)
	r.Bytes += entry.Bytes
	switch {
	case entry.Error != "":
		r.Failed++
	case entry.Removed && entry.Action == ActionRotate:
		r.Rotated++
	case entry.Removed && entry.Action == ActionDelete:
		r.Deleted++
	}
}

func ageCutoff(now time.Time, days int) (time.Time, bool) {
	if days <= 0 {
		return time.Time{}, false
	}
	return now.Add(-time.Duration(days) * 24 * time.Hour), true
}

func isOld(now time.Time, at time.Time, days int) bool {
	cutoff, ok := ageCutoff(now, days)
	return ok && at.Before(cutoff)
}

func isRegular(entry os.DirEntry) bool {
	if entry.Type()&os.ModeSymlink != 0 {
		return false
	}
	return entry.Type().IsRegular()
}

func pathSize(path string, info os.FileInfo) int64 {
	if info != nil {
		if info.Mode().IsRegular() {
			return info.Size()
		}
	}
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if fi, statErr := d.Info(); statErr == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total
}

type fileInfo struct {
	path string
	size int64
	mod  time.Time
}

func readDirFiles(s *Sweeper, root string, match func(string, os.DirEntry) bool) ([]fileInfo, int, error) {
	entries, err := s.dir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	out := make([]fileInfo, 0, len(entries))
	skipped := 0
	for _, entry := range entries {
		if !match(entry.Name(), entry) {
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				skipped++
			}
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil || !isRegular(entry) {
			skipped++
			continue
		}
		out = append(out, fileInfo{
			path: filepath.Join(root, entry.Name()),
			size: info.Size(),
			mod:  info.ModTime(),
		})
	}
	return out, skipped, nil
}
