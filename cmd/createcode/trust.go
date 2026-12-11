package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

const trustUsage = `usage: createcode trust <status|grant|revoke|forget|list> [--parent] [path]

  status  show whether the folder runs in Restricted Mode (default: current folder)
  grant   trust the folder; folders below it inherit the trust
  revoke  record the folder as not trusted (overrides a trusted parent)
  forget  remove the decision recorded for exactly this folder
  list    show every recorded decision

  --parent  apply grant/revoke/forget to the folder that contains path`

// trustCmd manages Workspace Trust. An untrusted folder runs in Restricted
// Mode: its .createcode/permissions allow rules and .createcode/hooks.json are
// ignored until trust is granted.
func trustCmd(args []string) error {
	if len(args) == 0 {
		args = []string{"status"}
	}
	sub, rest := args[0], args[1:]
	parent := false
	path := ""
	for _, a := range rest {
		switch {
		case a == "--parent":
			parent = true
		case len(a) > 0 && a[0] == '-':
			return fmt.Errorf("unknown flag %s\n%s", a, trustUsage)
		case path == "":
			path = a
		default:
			return errors.New(trustUsage)
		}
	}
	if parent && (sub == "status" || sub == "list") {
		return fmt.Errorf("--parent applies to grant, revoke and forget only\n%s", trustUsage)
	}
	if path == "" {
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		path = wd
	}
	target := path
	if parent {
		target = filepath.Dir(workspacetrust.Canonical(path))
	}
	switch sub {
	case "status":
		printTrustStatus(path)
		return nil
	case "grant", "revoke":
		if info, err := os.Stat(target); err != nil || !info.IsDir() {
			return fmt.Errorf("%s is not a folder", target)
		}
		if err := workspacetrust.Set(target, sub == "grant"); err != nil {
			return err
		}
		printTrustStatus(path)
		return nil
	case "forget":
		if err := workspacetrust.Forget(target); err != nil {
			return err
		}
		printTrustStatus(path)
		return nil
	case "list":
		entries, err := workspacetrust.List()
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			fmt.Println("No folders recorded. Every folder runs in Restricted Mode.")
			return nil
		}
		for _, e := range entries {
			state := "not trusted"
			if e.Trusted {
				state = "trusted"
			}
			fmt.Printf("%-12s %s\n", state, e.Path)
		}
		return nil
	case "-h", "--help", "help":
		fmt.Println(trustUsage)
		return nil
	}
	return fmt.Errorf("unknown trust command %q\n%s", sub, trustUsage)
}

func printTrustStatus(path string) {
	d := workspacetrust.Check(path)
	switch {
	case d.Error != "":
		fmt.Printf("Restricted Mode: %s (trust store unreadable: %s)\n", d.Root, d.Error)
	case d.Trusted && d.Inherited:
		fmt.Printf("Trusted: %s (inherited from %s)\n", d.Root, d.Source)
	case d.Trusted:
		fmt.Printf("Trusted: %s\n", d.Root)
	case d.Source != "":
		fmt.Printf("Restricted Mode: %s (marked not trusted at %s)\n", d.Root, d.Source)
	default:
		fmt.Printf("Restricted Mode: %s (not trusted yet; run `createcode trust grant`)\n", d.Root)
	}
}
