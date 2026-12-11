package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/gitops"
)

// gitCmd implements `createcode git <status|diff|branch|switch>`, the local git
// operation and change-management surface. Wire `case "git":` in main.go.
func gitCmd(args []string) error {
	cwd, _ := os.Getwd()
	jsonOut, staged := false, false
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(a, "--cwd="):
			cwd = strings.TrimPrefix(a, "--cwd=")
		case a == "--json":
			jsonOut = true
		case a == "--staged":
			staged = true
		case !strings.HasPrefix(a, "-"):
			pos = append(pos, a)
		default:
			return fmt.Errorf("usage: createcode git <status|diff|branch|switch> [--cwd DIR] [--json] [--staged]")
		}
	}
	sub := ""
	if len(pos) > 0 {
		sub = pos[0]
		pos = pos[1:]
	}
	switch sub {
	case "status":
		if len(pos) != 0 {
			return fmt.Errorf("usage: createcode git status [--cwd DIR] [--json]")
		}
		return gitStatusCmd(cwd, jsonOut)
	case "branch":
		return gitBranchCmd(cwd, pos, jsonOut)
	case "switch":
		if len(pos) != 1 {
			return fmt.Errorf("usage: createcode git switch <name> [--cwd DIR]")
		}
		if err := gitops.SwitchBranch(context.Background(), cwd, pos[0]); err != nil {
			return err
		}
		fmt.Printf("switched to %s\n", pos[0])
		return nil
	case "diff":
		if len(pos) != 0 {
			return fmt.Errorf("usage: createcode git diff [--cwd DIR] [--staged]")
		}
		return gitDiffCmd(cwd, staged)
	default:
		return fmt.Errorf("usage: createcode git <status|diff|branch|switch> [--cwd DIR] [--json] [--staged]")
	}
}

func gitStatusCmd(cwd string, jsonOut bool) error {
	st, err := gitops.Status(context.Background(), cwd)
	if err != nil {
		return err
	}
	if jsonOut {
		b, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	fmt.Println(describeBranch(st))
	for _, f := range st.Files {
		fmt.Printf("%c%c %s\n", f.Index, f.Worktree, f.Path)
	}
	return nil
}

func gitBranchCmd(cwd string, pos []string, jsonOut bool) error {
	ctx := context.Background()
	switch len(pos) {
	case 0:
		names, err := gitops.Branches(ctx, cwd)
		if err != nil {
			return err
		}
		current, _ := gitops.CurrentBranch(ctx, cwd)
		if jsonOut {
			b, err := json.MarshalIndent(map[string]any{"current": current, "branches": names}, "", "  ")
			if err != nil {
				return err
			}
			fmt.Println(string(b))
			return nil
		}
		for _, n := range names {
			if n == current {
				fmt.Printf("* %s\n", n)
			} else {
				fmt.Printf("  %s\n", n)
			}
		}
		return nil
	case 1:
		if err := gitops.CreateBranch(ctx, cwd, pos[0], false); err != nil {
			return err
		}
		fmt.Printf("created branch %s\n", pos[0])
		return nil
	default:
		return fmt.Errorf("usage: createcode git branch [name] [--cwd DIR] [--json]")
	}
}

func gitDiffCmd(cwd string, staged bool) error {
	out, err := gitops.Diff(context.Background(), cwd, staged)
	if err != nil {
		return err
	}
	fmt.Print(out)
	return nil
}

func describeBranch(st gitops.RepoStatus) string {
	line := "## " + st.Branch
	if st.Upstream != "" {
		line += fmt.Sprintf("...%s [ahead %d, behind %d]", st.Upstream, st.Ahead, st.Behind)
	}
	return line
}
