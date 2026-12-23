package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/server"
)

const promoteUsage = "usage: createcode promote <sessionID> --to <projectPath> [--dry-run] [--overwrite <relative path>...] [--json]"

func promoteCmd(args []string) error {
	var sessionID, projectPath string
	dryRun, jsonOut := false, false
	var overwrite []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--to":
			if i+1 >= len(args) {
				return errors.New("--to requires a project path")
			}
			i++
			projectPath = args[i]
		case strings.HasPrefix(a, "--to="):
			projectPath = strings.TrimPrefix(a, "--to=")
		case a == "--dry-run":
			dryRun = true
		case a == "--json":
			jsonOut = true
		case a == "--overwrite":
			if i+1 >= len(args) {
				return errors.New("--overwrite requires a relative path")
			}
			i++
			overwrite = append(overwrite, args[i])
		case strings.HasPrefix(a, "--overwrite="):
			overwrite = append(overwrite, strings.TrimPrefix(a, "--overwrite="))
		case strings.HasPrefix(a, "-"):
			return errors.New(promoteUsage)
		default:
			if sessionID != "" {
				return errors.New(promoteUsage)
			}
			sessionID = a
		}
	}
	if sessionID == "" || strings.TrimSpace(projectPath) == "" {
		return errors.New(promoteUsage)
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	response, err := server.PromoteTemporarySession(context.Background(), st, server.TemporaryWorkspaceRoot(), sessionID, server.PromoteRequest{
		ProjectPath: projectPath,
		DryRun:      dryRun,
		Overwrite:   overwrite,
	})
	if err != nil {
		var failure *server.PromoteFailure
		if errors.As(err, &failure) && len(failure.Copied) > 0 {
			fmt.Fprintf(os.Stderr, "files copied before the failure: %s\n", strings.Join(failure.Copied, ", "))
		}
		return err
	}
	if jsonOut {
		data, err := json.MarshalIndent(response, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	}
	if dryRun {
		conflicts := map[string]bool{}
		for _, conflict := range response.Conflicts {
			conflicts[conflict] = true
		}
		if len(response.Files) == 0 {
			fmt.Println("no files to move")
		}
		for _, file := range response.Files {
			mark := "copy"
			if conflicts[file] {
				mark = "conflict"
			}
			fmt.Printf("%s  %s\n", mark, file)
		}
		if len(response.Conflicts) > 0 {
			fmt.Printf("%d file(s) already exist in %s; pass --overwrite <path> for each one to replace.\n", len(response.Conflicts), response.ProjectPath)
		}
		if response.DestinationHasGit {
			fmt.Println("note: the project is a Git working tree; copied files will appear as uncommitted changes.")
		}
		return nil
	}
	fmt.Printf("moved session %s to %s (%d file(s) copied)\n", sessionID, response.ProjectPath, len(response.Copied))
	if len(response.Overwritten) > 0 {
		fmt.Printf("overwritten: %s\n", strings.Join(response.Overwritten, ", "))
	}
	if response.CleanupWarning != "" {
		fmt.Fprintln(os.Stderr, "warning:", response.CleanupWarning)
	}
	fmt.Fprintln(os.Stderr, "note: checkpoints taken before the move are kept but cannot be rewound.")
	return nil
}
