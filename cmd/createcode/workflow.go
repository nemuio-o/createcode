package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/workflow"
)

func workflowCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode workflow list|show <name>|save <name> <step>...|rm <name>|run <name> [--cwd DIR] [--dry-run] [--yes]")
	}
	sub := args[0]
	cwd, _ := os.Getwd()
	rest := make([]string, 0, len(args))
	dryRun, yes := false, false
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--":
			rest = append(rest, args[i+1:]...)
			i = len(args)
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--dry-run":
			dryRun = true
		case args[i] == "--yes" || args[i] == "-y":
			yes = true
		case strings.HasPrefix(args[i], "-"):
			return fmt.Errorf("unknown flag: %s", args[i])
		default:
			rest = append(rest, args[i])
		}
	}

	switch sub {
	case "list":
		if len(rest) != 0 {
			return fmt.Errorf("usage: createcode workflow list [--cwd DIR]")
		}
		names, err := workflow.List(cwd)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Fprintln(os.Stderr, "no workflows")
			return nil
		}
		for _, n := range names {
			fmt.Println(n)
		}
		return nil
	case "show":
		if len(rest) != 1 {
			return fmt.Errorf("usage: createcode workflow show <name> [--cwd DIR]")
		}
		wf, err := workflow.Load(cwd, rest[0])
		if err != nil {
			return err
		}
		for i, s := range wf.Steps {
			fmt.Printf("%d. %s\n", i+1, s)
		}
		return nil
	case "save":
		if len(rest) < 2 {
			return fmt.Errorf("usage: createcode workflow save <name> <step>... [--cwd DIR]")
		}
		path, err := workflow.Save(cwd, workflow.Workflow{Name: rest[0], Steps: rest[1:]})
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	case "rm", "remove":
		if len(rest) != 1 {
			return fmt.Errorf("usage: createcode workflow rm <name> [--cwd DIR]")
		}
		if err := workflow.Remove(cwd, rest[0]); err != nil {
			return err
		}
		fmt.Println("removed", rest[0])
		return nil
	case "run":
		if len(rest) != 1 {
			return fmt.Errorf("usage: createcode workflow run <name> [--cwd DIR] [--dry-run] [--yes]")
		}
		wf, err := workflow.Load(cwd, rest[0])
		if err != nil {
			return err
		}
		if len(wf.Steps) == 0 {
			return fmt.Errorf("workflow %q has no steps", rest[0])
		}
		if dryRun {
			for i, s := range wf.Steps {
				fmt.Printf("%d. %s\n", i+1, s)
			}
			return nil
		}
		if !yes {
			return fmt.Errorf("workflow run executes shell commands; pass --yes to confirm (or --dry-run)")
		}
		for i, s := range wf.Steps {
			res, err := tool.RunShellEnv(context.Background(), cwd, s, nil)
			if err != nil {
				return err
			}
			fmt.Printf("[%s] %s\n", strconv.Itoa(i+1), s)
			fmt.Print(res.Output)
			if !strings.HasSuffix(res.Output, "\n") {
				fmt.Println()
			}
			if res.IsError {
				return fmt.Errorf("workflow %q failed at step %d", rest[0], i+1)
			}
		}
		return nil
	default:
		return fmt.Errorf("usage: createcode workflow list|show <name>|save <name> <step>...|rm <name>|run <name> [--cwd DIR] [--dry-run] [--yes]")
	}
}
