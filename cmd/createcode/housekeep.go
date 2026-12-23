package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nemuio-o/createcode/internal/retention"
	"github.com/nemuio-o/createcode/internal/server"
	"github.com/nemuio-o/createcode/internal/session"
)

func existingSessionDBPath() (string, bool) {
	path, err := session.DefaultPath()
	if err != nil || path == "" {
		return "", false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", false
	}
	return path, true
}

func sweepOrphanedSessionData(ctx context.Context, dryRun bool) (session.OrphanDataCounts, error) {
	path, ok := existingSessionDBPath()
	if !ok {
		return session.OrphanDataCounts{}, nil
	}
	st, err := session.Open(path)
	if err != nil {
		return session.OrphanDataCounts{}, err
	}
	defer st.Close()
	return st.SweepOrphanedData(ctx, dryRun)
}

func sweepOrphanedWorkspaces(ctx context.Context, dryRun bool) (found, removed, failed int, err error) {
	root := server.TemporaryWorkspaceRoot()
	if root == "" {
		return 0, 0, 0, nil
	}
	path, ok := existingSessionDBPath()
	if !ok {
		return 0, 0, 0, nil
	}
	st, err := session.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer st.Close()
	deleted, err := st.DeletedTemporaryWorkspaceIDs(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	orphans, err := server.OrphanTemporaryWorkspaceFolders(root, deleted)
	if err != nil {
		return 0, 0, 0, err
	}
	if !dryRun {
		for id := range deleted {
			if _, statErr := os.Lstat(filepath.Join(root, id)); errors.Is(statErr, os.ErrNotExist) {
				if err := st.ForgetDeletedTemporaryWorkspace(ctx, id); err != nil {
					return 0, 0, 0, err
				}
			}
		}
	}
	found = len(orphans)
	if found == 0 {
		return 0, 0, 0, nil
	}
	action := "delete"
	if dryRun {
		action = "would delete"
	}
	fmt.Printf("temporary workspaces (%d item(s))\n", found)
	for _, id := range orphans {
		workspacePath := filepath.Join(root, id)
		if dryRun {
			fmt.Printf("  %-14s %-10s %s\n", action, "workspace", workspacePath)
			continue
		}
		if removeErr := server.RemoveTemporaryWorkspace(root, id); removeErr != nil {
			failed++
			fmt.Printf("  %-14s %-10s %s error: %v\n", action, "workspace", workspacePath, removeErr)
			continue
		}
		removed++
		fmt.Printf("  %-14s %-10s %s\n", action, "workspace", workspacePath)
		if err := st.ForgetDeletedTemporaryWorkspace(ctx, id); err != nil {
			return found, removed, failed, err
		}
	}
	return found, removed, failed, nil
}

func housekeepCmd(args []string) error {
	dryRun := false
	yes := false
	for _, arg := range args {
		switch arg {
		case "--dry-run":
			dryRun = true
		case "--yes":
			yes = true
		default:
			return fmt.Errorf("usage: createcode housekeep [--dry-run] [--yes]")
		}
	}
	sweeper, err := retention.Default()
	if err != nil {
		return err
	}
	runDry := dryRun || !yes
	reports, sweepErr := sweeper.SweepAll(context.Background(), retention.DefaultPolicies(), runDry)
	orphan, orphanErr := sweepOrphanedSessionData(context.Background(), runDry)
	if orphanErr != nil {
		sweepErr = errors.Join(sweepErr, orphanErr)
	}

	totalItems, totalBytes, totalDeleted, totalRotated, totalFailed := 0, int64(0), 0, 0, 0
	for _, report := range reports {
		totalItems += len(report.Entries)
		totalBytes += report.Bytes
		totalDeleted += report.Deleted
		totalRotated += report.Rotated
		totalFailed += report.Failed
		if len(report.Entries) == 0 {
			continue
		}
		fmt.Printf("%s (%d item(s), %d bytes)\n", report.Target, len(report.Entries), report.Bytes)
		for _, entry := range report.Entries {
			action := entry.Action
			if runDry {
				action = "would " + action
			}
			fmt.Printf("  %-14s %-7s %s (%d bytes)%s\n", action, entry.Reason, entry.Path, entry.Bytes, entryError(entry.Error))
		}
	}
	orphanTotal := int(orphan.Total())
	if orphanTotal > 0 {
		action := "delete"
		if runDry {
			action = "would delete"
		}
		fmt.Printf("orphan data (%d item(s))\n", orphanTotal)
		for _, item := range orphan.Items() {
			if item.Count == 0 {
				continue
			}
			fmt.Printf("  %-14s %-7s %s (%d row(s))\n", action, "orphan", item.Label, item.Count)
		}
		totalItems += orphanTotal
		if !runDry {
			totalDeleted += orphanTotal
		}
	}
	wsFound, wsRemoved, wsFailed, wsErr := sweepOrphanedWorkspaces(context.Background(), runDry)
	if wsErr != nil {
		sweepErr = errors.Join(sweepErr, wsErr)
	}
	totalItems += wsFound
	totalFailed += wsFailed
	if !runDry {
		totalDeleted += wsRemoved
	}
	if totalItems == 0 {
		fmt.Println("nothing to remove")
	} else if runDry {
		fmt.Printf("dry-run: %d item(s), %d bytes\n", totalItems, totalBytes)
	} else {
		fmt.Printf("housekeeping: deleted=%d rotated=%d failed=%d bytes=%d\n", totalDeleted, totalRotated, totalFailed, totalBytes)
	}
	if sweepErr != nil {
		return sweepErr
	}
	if dryRun && !yes {
		return nil
	}
	if !yes {
		return errors.New("refusing to delete without --yes (rerun with --yes, or use --dry-run to list only)")
	}
	return nil
}

func entryError(err string) string {
	if err == "" {
		return ""
	}
	return " error: " + err
}
