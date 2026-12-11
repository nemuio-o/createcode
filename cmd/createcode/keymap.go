package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/nemuio-o/createcode/internal/keymap"
)

func keymapCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode keymap list|set <id> <key>|reset|validate")
	}
	switch args[0] {
	case "list":
		return keymapListCmd(args[1:])
	case "set":
		return keymapSetCmd(args[1:])
	case "reset":
		return keymapResetCmd(args[1:])
	case "validate":
		return keymapValidateCmd(args[1:])
	default:
		return fmt.Errorf("usage: createcode keymap list|set <id> <key>|reset|validate")
	}
}

func keymapListCmd(args []string) error {
	cwd, jsonOut, err := keymapParseFlags(args, false)
	if err != nil {
		return err
	}
	resolved, err := keymap.Resolve(cwd)
	if err != nil {
		return err
	}
	if jsonOut {
		out, err := json.MarshalIndent(resolved, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "KEY\tID\tCOMMAND\tWHEN")
	for _, b := range resolved.Bindings {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", b.Key, b.ID, b.Command, b.When)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Printf("\nuser: %s\nproject: %s\n", resolved.Paths.User, resolved.Paths.Project)
	return nil
}

func keymapSetCmd(args []string) error {
	cwd, jsonOut, err := keymapParseFlags(args, true)
	if err != nil {
		return err
	}
	if jsonOut {
		return fmt.Errorf("usage: createcode keymap set <id> <key> [--cwd DIR]")
	}
	positionals := keymapPositionals(args)
	if len(positionals) != 2 {
		return fmt.Errorf("usage: createcode keymap set <id> <key> [--cwd DIR]")
	}
	cfg, err := keymap.SetUserBinding(cwd, positionals[0], positionals[1])
	if err != nil {
		return err
	}
	for _, b := range cfg.Bindings {
		if b.ID == positionals[0] {
			fmt.Printf("%s: %s\n", b.ID, b.Key)
			return nil
		}
	}
	return nil
}

func keymapResetCmd(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: createcode keymap reset")
	}
	path, err := keymap.ResetUser()
	if err != nil {
		return err
	}
	fmt.Printf("reset user keymap: %s\n", path)
	return nil
}

func keymapValidateCmd(args []string) error {
	cwd, _, err := keymapParseFlags(args, false)
	if err != nil {
		return err
	}
	resolved, err := keymap.Resolve(cwd)
	if err != nil {
		return err
	}
	fmt.Printf("ok: %d bindings resolved\nuser: %s\nproject: %s\n", len(resolved.Bindings), resolved.Paths.User, resolved.Paths.Project)
	return nil
}

// keymapParseFlags extracts --cwd and --json. When positionals is true the
// remaining non-flag arguments are left for the caller.
func keymapParseFlags(args []string, allowPositionals bool) (cwd string, jsonOut bool, err error) {
	cwd, err = os.Getwd()
	if err != nil {
		cwd = ""
	}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return "", false, fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--json":
			jsonOut = true
		case !strings.HasPrefix(args[i], "-"):
			if !allowPositionals {
				return "", false, fmt.Errorf("unexpected argument %q", args[i])
			}
		default:
			return "", false, fmt.Errorf("unknown argument %q", args[i])
		}
	}
	return cwd, jsonOut, nil
}

func keymapPositionals(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			i++
		case strings.HasPrefix(args[i], "--cwd="):
		case args[i] == "--json":
		default:
			out = append(out, args[i])
		}
	}
	return out
}
