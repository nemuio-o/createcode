package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/gitops"
)

func commitCmd(args []string) error {
	cwd, _ := os.Getwd()
	msg := ""
	jsonOut := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-m" || args[i] == "--message":
			if i+1 >= len(args) {
				return fmt.Errorf("%s requires a value", args[i])
			}
			i++
			msg = args[i]
		case strings.HasPrefix(args[i], "--message="):
			msg = strings.TrimPrefix(args[i], "--message=")
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--json":
			jsonOut = true
		default:
			return fmt.Errorf("usage: createcode commit -m MESSAGE [--cwd DIR] [--json]")
		}
	}
	if strings.TrimSpace(msg) == "" {
		return fmt.Errorf("usage: createcode commit -m MESSAGE [--cwd DIR] [--json]")
	}
	res, err := gitops.Commit(context.Background(), cwd, msg)
	if err != nil {
		return err
	}
	if jsonOut {
		b, err := json.MarshalIndent(map[string]any{
			"committed": res.Committed,
			"hash":      res.Hash,
			"subject":   res.Subject,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	if !res.Committed {
		fmt.Println("nothing to commit")
		return nil
	}
	fmt.Printf("committed %s: %s\n", res.Hash, res.Subject)
	return nil
}

// commitMessage builds a deterministic one-line commit message.
func commitMessage(goal, prompt string) string {
	src := strings.TrimSpace(goal)
	if src == "" {
		src = strings.TrimSpace(prompt)
	}
	if i := strings.IndexByte(src, '\n'); i >= 0 {
		src = src[:i]
	}
	src = strings.TrimSpace(src)
	if src == "" {
		return "createcode: automated changes"
	}
	if r := []rune(src); len(r) > 72 {
		src = string(r[:72])
	}
	return "createcode: " + src
}
