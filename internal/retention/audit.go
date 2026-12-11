package retention

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func auditLogName(name, base string) bool {
	if base == "" || name == "" {
		return false
	}
	if name == base {
		return true
	}
	idx := strings.LastIndex(name, base+".")
	if idx != 0 {
		return false
	}
	suffix := name[len(base)+1:]
	if suffix == "" {
		return false
	}
	_, err := strconv.Atoi(suffix)
	return err == nil
}

func (s *Sweeper) SweepAudit(ctx context.Context, policy Policy, dryRun bool) (Report, error) {
	report := newReport(TargetAudit, dryRun)
	files, skipped, err := readDirFiles(s, s.Roots.Audit, func(name string, entry os.DirEntry) bool {
		return !entry.IsDir() && auditLogName(name, s.Roots.AuditBase)
	})
	report.Skipped += skipped
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return report, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })

	now := s.now()
	type deletion struct {
		path   string
		size   int64
		reason string
	}
	deleteCandidates := map[string]deletion{}
	rotations := make([]fileInfo, 0)
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		base := filepath.Base(file.path)
		isCurrent := base == s.Roots.AuditBase
		if isOld(now, file.mod, policy.MaxAgeDays) && !isCurrent {
			deleteCandidates[file.path] = deletion{path: file.path, size: file.size, reason: "age"}
			continue
		}
		if !isCurrent || policy.MaxBytes <= 0 || file.size <= policy.MaxBytes {
			continue
		}
		target := file.path + ".1"
		if info, statErr := s.info(target); statErr == nil {
			if !info.IsDir() {
				deleteCandidates[target] = deletion{path: target, size: info.Size(), reason: "rotation"}
			}
		}
		rotations = append(rotations, file)
	}

	paths := make([]string, 0, len(deleteCandidates))
	for path := range deleteCandidates {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	failedDeletes := map[string]bool{}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		candidate := deleteCandidates[path]
		entry := Entry{Path: path, Action: ActionDelete, Reason: candidate.reason, Bytes: candidate.size}
		if !dryRun {
			if err := s.removePath(path); err != nil {
				entry.Error = err.Error()
				failedDeletes[path] = true
			} else {
				entry.Removed = true
			}
		}
		report.add(entry)
	}

	for _, file := range rotations {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		target := file.path + ".1"
		entry := Entry{Path: file.path, Action: ActionRotate, Reason: "size", Bytes: file.size}
		if dryRun {
			report.add(entry)
			continue
		}
		if failedDeletes[target] {
			entry.Error = "existing rotation target could not be removed"
			report.add(entry)
			continue
		}
		if err := s.renamePath(file.path, target); err != nil {
			entry.Error = err.Error()
		} else {
			entry.Removed = true
		}
		report.add(entry)
	}
	return report, nil
}
