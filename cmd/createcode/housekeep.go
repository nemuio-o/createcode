package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/nemuio-o/createcode/internal/retention"
)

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
