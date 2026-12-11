package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/rewind"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
)

func rewindCmd(args []string) error {
	const usageLine = "usage: createcode rewind --session <id> --message <seq> [--cwd DIR] [--no-files | --code-only] [--dry-run]"
	var (
		sessionID string
		cwd       string
		message   = -1
		noFiles   bool
		codeOnly  bool
		dryRun    bool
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
		case args[i] == "--message":
			if i+1 >= len(args) {
				return fmt.Errorf("--message requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 {
				return fmt.Errorf("--message must be a non-negative integer")
			}
			message = n
		case strings.HasPrefix(args[i], "--message="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--message="))
			if err != nil || n < 0 {
				return fmt.Errorf("--message must be a non-negative integer")
			}
			message = n
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--no-files":
			noFiles = true
		case args[i] == "--code-only":
			codeOnly = true
		case args[i] == "--dry-run":
			dryRun = true
		default:
			return errors.New(usageLine)
		}
	}
	if strings.TrimSpace(sessionID) == "" || message < 0 {
		return errors.New(usageLine)
	}
	if noFiles && codeOnly {
		return errors.New("--no-files and --code-only are mutually exclusive")
	}
	ctx := context.Background()
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	sess, err := st.GetSession(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("session %s: %w", sessionID, err)
	}
	root := cwd
	if root == "" {
		root = sess.CWD
	}
	if root == "" {
		root, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	if !noFiles && (!dryRun || codeOnly) {
		ws, err := tool.NewWorkspace(root)
		if err != nil {
			return err
		}
		root = ws.Root
	}
	cp, err := checkpointStore(st)
	if err != nil {
		return err
	}
	mode := rewind.ModeBoth
	if codeOnly {
		mode = rewind.ModeCode
	}
	res, err := rewind.Run(ctx, st, cp, rewind.Options{
		SessionID:  sessionID,
		MessageSeq: message,
		Root:       root,
		NoFiles:    noFiles,
		Mode:       mode,
		DryRun:     dryRun,
	})
	if err != nil {
		return err
	}
	printRewind(res)
	return nil
}

func printRewind(res rewind.Result) {
	if res.DryRun {
		for _, c := range res.ChangedFiles {
			fmt.Printf("%-9s %s\n", c.Action, c.Path)
		}
		fmt.Printf("dry-run: would rewind %s to message %d: %s\n", res.SessionID, res.MessageSeq, rewindFiles(res))
		return
	}
	fmt.Printf("rewound %s to message %d: %s\n", res.SessionID, res.MessageSeq, rewindFiles(res))
}

// checkpointStore opens the checkpoint store on the session database so the
// rewind command and the interactive chat share one setup.
func checkpointStore(st *session.Store) (*checkpoint.Store, error) {
	return checkpoint.New(st.DB())
}

func rewindFiles(res rewind.Result) string {
	parts := []string{fmt.Sprintf("%d message(s) removed", res.RemovedMessages)}
	switch {
	case res.FilesSkipped:
		parts = append(parts, "conversation only (files skipped)")
	case res.ConversationOnly:
		parts = append(parts, "conversation only (no checkpoint at or before this message)")
	default:
		parts = append(parts, fmt.Sprintf("%d file(s) restored", res.FilesRestored), fmt.Sprintf("%d file(s) deleted", res.FilesDeleted))
	}
	return strings.Join(parts, ", ")
}
