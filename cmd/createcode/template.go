package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/tasktpl"
)

func templateCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode template list|show <name>|path [--cwd DIR]")
	}
	sub := args[0]
	cwd, _ := os.Getwd()
	name := ""
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case strings.HasPrefix(args[i], "-"):
			return fmt.Errorf("unknown flag: %s", args[i])
		default:
			if name != "" {
				return fmt.Errorf("unexpected argument: %s", args[i])
			}
			name = args[i]
		}
	}
	switch sub {
	case "list":
		if name != "" {
			return fmt.Errorf("usage: createcode template list [--cwd DIR]")
		}
		names, err := tasktpl.List(cwd)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Fprintln(os.Stderr, "no templates")
			return nil
		}
		for _, n := range names {
			fmt.Println(n)
		}
		return nil
	case "show":
		if name == "" {
			return fmt.Errorf("usage: createcode template show <name> [--cwd DIR]")
		}
		body, err := tasktpl.Load(cwd, name)
		if err != nil {
			return err
		}
		fmt.Print(body)
		if !strings.HasSuffix(body, "\n") {
			fmt.Println()
		}
		return nil
	case "path":
		if name != "" {
			return fmt.Errorf("usage: createcode template path [--cwd DIR]")
		}
		fmt.Printf("project: %s\nuser: %s\n", tasktpl.ProjectDir(cwd), tasktpl.UserDir())
		return nil
	default:
		return fmt.Errorf("usage: createcode template list|show <name>|path [--cwd DIR]")
	}
}

// parseVars turns raw "key=value" pairs into a map.
func parseVars(raw []string) (map[string]string, error) {
	out := make(map[string]string, len(raw))
	for _, kv := range raw {
		k, v, ok := strings.Cut(kv, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return nil, fmt.Errorf("invalid --var %q (want key=value)", kv)
		}
		out[k] = v
	}
	return out, nil
}

// templatePrompt loads name, renders vars, and appends the extra prompt.
func templatePrompt(root, name string, vars map[string]string, prompt string) (string, error) {
	body, err := tasktpl.Load(root, name)
	if err != nil {
		return "", err
	}
	rendered := strings.TrimSpace(tasktpl.Render(body, vars))
	if prompt == "" {
		return rendered, nil
	}
	if rendered == "" {
		return prompt, nil
	}
	return rendered + "\n\n" + prompt, nil
}
