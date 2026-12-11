package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/tool"
)

const historyUsage = "usage: createcode history <path> [--session ID] [--limit N] [--json] [--restore <index|hash> [--yes]]"

func historyCmd(args []string) error {
	var (
		pathArg   string
		sessionID string
		restore   string
		limit     = 50
		jsonOut   bool
		yes       bool
	)
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--session":
			if i+1 >= len(args) {
				return fmt.Errorf("--session requires a value")
			}
			i++
			sessionID = args[i]
		case strings.HasPrefix(args[i], "--session="):
			sessionID = strings.TrimPrefix(args[i], "--session=")
		case args[i] == "--limit":
			if i+1 >= len(args) {
				return fmt.Errorf("--limit requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return fmt.Errorf("--limit must be a positive integer")
			}
			limit = n
		case strings.HasPrefix(args[i], "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--limit="))
			if err != nil || n < 1 {
				return fmt.Errorf("--limit must be a positive integer")
			}
			limit = n
		case args[i] == "--restore":
			if i+1 >= len(args) {
				return fmt.Errorf("--restore requires an index or hash")
			}
			i++
			restore = args[i]
		case strings.HasPrefix(args[i], "--restore="):
			restore = strings.TrimPrefix(args[i], "--restore=")
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--yes":
			yes = true
		case strings.HasPrefix(args[i], "-"):
			return fmt.Errorf(historyUsage)
		default:
			if pathArg != "" {
				return fmt.Errorf(historyUsage)
			}
			pathArg = args[i]
		}
	}
	if strings.TrimSpace(pathArg) == "" {
		return fmt.Errorf(historyUsage)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return err
	}
	rel, err := historyWorkspacePath(ws, pathArg)
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		return err
	}
	ctx := context.Background()
	if restore != "" {
		return restoreHistory(ctx, cp, ws.Root, rel, sessionID, limit, restore, yes, jsonOut)
	}
	items, err := cp.History(ctx, ws.Root, rel, sessionID, limit)
	if err != nil {
		return err
	}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	}
	printHistory(rel, items)
	return nil
}

func historyWorkspacePath(ws *tool.Workspace, pathArg string) (string, error) {
	if filepath.IsAbs(pathArg) {
		rel, err := filepath.Rel(ws.Root, filepath.Clean(pathArg))
		if err != nil || rel == "." || !filepath.IsLocal(rel) {
			return "", fmt.Errorf("path escapes the workspace: %s", pathArg)
		}
		return filepath.ToSlash(rel), nil
	}
	abs, err := ws.Resolve(pathArg)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(ws.Root, abs)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("path escapes the workspace: %s", pathArg)
	}
	return filepath.ToSlash(rel), nil
}

func printHistory(rel string, items []checkpoint.Version) {
	if len(items) == 0 {
		fmt.Printf("no history for %s\n", rel)
		return
	}
	fmt.Printf("%-4s %-20s %-12s %-12s %8s %-12s %-6s %s\n", "IDX", "TIME", "SESSION", "RUN", "SIZE", "HASH", "OP", "DIFF")
	for _, v := range items {
		fmt.Printf("%-4d %-20s %-12s %-12s %8d %-12s %-6s %s\n",
			v.Index, v.Time, shortValue(v.SessionID, 12), shortValue(v.RunID, 12), v.Size,
			shortValue(v.Hash, 12), v.Operation, historyDiff(v))
	}
}

func historyDiff(v checkpoint.Version) string {
	if v.Binary {
		return "binary"
	}
	return fmt.Sprintf("+%d/-%d", v.Added, v.Removed)
}

func shortValue(value string, max int) string {
	if value == "" {
		return "-"
	}
	if len(value) <= max {
		return value
	}
	return value[:max]
}

func restoreHistory(ctx context.Context, cp *checkpoint.Store, root, rel, sessionID string, limit int, ref string, yes, jsonOut bool) error {
	items, err := cp.History(ctx, root, rel, sessionID, limit)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return fmt.Errorf("no history for %s", rel)
	}
	target, err := findHistoryVersion(ctx, cp, root, rel, sessionID, items, ref)
	if err != nil {
		return err
	}
	preview, err := cp.Restore(ctx, root, target, false)
	if err != nil {
		return err
	}
	if !yes {
		if jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(preview)
		} else if !preview.Changed {
			fmt.Printf("%s already matches %s\n", rel, target.Time)
		} else {
			action := "restore"
			if !target.Existed {
				action = "delete (snapshot did not exist)"
			}
			diff := "binary"
			if !preview.Binary {
				diff = fmt.Sprintf("+%d/-%d", preview.Added, preview.Removed)
			}
			fmt.Printf("would %s %s to %s (%s, %s)\n", action, rel, target.Time, shortValue(target.Hash, 12), diff)
			fmt.Println("aborted: pass --yes to apply")
		}
		return nil
	}
	res, err := cp.Restore(ctx, root, target, true)
	if err != nil {
		return err
	}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	if !res.Changed {
		fmt.Printf("%s already matches %s\n", rel, target.Time)
		return nil
	}
	fmt.Printf("restored %s to %s (%s)\n", rel, target.Time, shortValue(target.Hash, 12))
	if res.UndoSaved {
		fmt.Println("previous content saved as a checkpoint; restore again to undo")
	}
	return nil
}

func findHistoryVersion(ctx context.Context, cp *checkpoint.Store, root, rel, sessionID string, items []checkpoint.Version, ref string) (checkpoint.Version, error) {
	if n, err := strconv.Atoi(ref); err == nil && n >= 1 && n <= len(items) {
		return items[n-1], nil
	}
	all := items
	if len(items) > 0 {
		var err error
		all, err = cp.History(ctx, root, rel, sessionID, 0)
		if err != nil {
			return checkpoint.Version{}, err
		}
	}
	want := strings.ToLower(strings.TrimSpace(ref))
	var matches []checkpoint.Version
	for _, v := range all {
		if strings.HasPrefix(strings.ToLower(v.Hash), want) {
			matches = append(matches, v)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		if n, err := strconv.Atoi(ref); err == nil {
			return checkpoint.Version{}, fmt.Errorf("index %d is out of range (1-%d)", n, len(items))
		}
		return checkpoint.Version{}, fmt.Errorf("no history version matches %s", ref)
	default:
		return checkpoint.Version{}, fmt.Errorf("%s matches more than one history version; use a longer hash", ref)
	}
}
