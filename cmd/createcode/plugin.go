package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/plugin"
)

func pluginCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode plugin <search|install|enable|disable|remove|list|show|trust|untrust> ...")
	}
	switch args[0] {
	case "search":
		return pluginSearchCmd(args[1:])
	case "install":
		return pluginInstallCmd(args[1:])
	case "enable":
		return pluginStateCmd(args[1:], "enable")
	case "disable":
		return pluginStateCmd(args[1:], "disable")
	case "remove":
		return pluginRemoveCmd(args[1:])
	case "list":
		return pluginListCmd(args[1:])
	case "show":
		return pluginShowCmd(args[1:])
	case "trust":
		return pluginTrustCmd(args[1:], true)
	case "untrust":
		return pluginTrustCmd(args[1:], false)
	default:
		return fmt.Errorf("unknown plugin subcommand %q", args[0])
	}
}

func pluginSearchCmd(args []string) error {
	query := strings.TrimSpace(strings.Join(args, " "))
	entries, err := plugin.Catalog()
	if err != nil {
		return err
	}
	terms := strings.Fields(strings.ToLower(query))
	var shown int
	for _, e := range entries {
		haystack := strings.ToLower(strings.Join([]string{e.ID, e.Name, e.Version, e.Description}, " "))
		match := true
		for _, term := range terms {
			if !strings.Contains(haystack, term) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		fmt.Printf("%s  %s  %s  %s\n", e.ID, e.Version, e.Source, e.Name)
		shown++
	}
	if shown == 0 {
		fmt.Fprintln(os.Stderr, "no plugins found")
	}
	return nil
}

func pluginInstallCmd(args []string) error {
	force := false
	id := ""
	for _, a := range args {
		switch {
		case a == "--force":
			force = true
		case a == "-h" || a == "--help":
			fmt.Fprintln(os.Stderr, "usage: createcode plugin install <id> [--force]")
			return nil
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag: %s", a)
		default:
			if id != "" {
				return fmt.Errorf("usage: createcode plugin install <id> [--force]")
			}
			id = a
		}
	}
	if id == "" {
		return fmt.Errorf("usage: createcode plugin install <id> [--force]")
	}
	if err := plugin.Install(id, force); err != nil {
		return err
	}
	fmt.Printf("installed %s\n", id)
	return nil
}

func pluginStateCmd(args []string, action string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: createcode plugin %s <id>", action)
	}
	result := "enabled"
	var err error
	if action == "enable" {
		err = plugin.Enable(args[0])
	} else {
		result = "disabled"
		err = plugin.Disable(args[0])
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s %s\n", result, args[0])
	return nil
}

func pluginRemoveCmd(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: createcode plugin remove <id>")
	}
	if err := plugin.Remove(args[0]); err != nil {
		return err
	}
	fmt.Printf("removed %s\n", args[0])
	return nil
}

func pluginListCmd(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: createcode plugin list")
	}
	plugins, err := plugin.List()
	if err != nil {
		return err
	}
	for _, p := range plugins {
		state := "disabled"
		if p.Enabled {
			state = "enabled"
		}
		fmt.Printf("%s  %s  %s  %s\n", p.ID, p.Version, state, p.Dir)
	}
	return nil
}

func pluginShowCmd(args []string) error {
	name := ""
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("usage: createcode plugin show [name]")
		}
		if name != "" {
			return fmt.Errorf("usage: createcode plugin show [name]")
		}
		name = a
	}
	cwd, _ := os.Getwd()
	shown := 0
	for _, p := range plugin.DiscoverClaude(cwd, plugin.UserRoots()...) {
		if name != "" && p.Name != name {
			continue
		}
		enabled, trusted := "disabled", "untrusted"
		if p.Enabled {
			enabled = "enabled"
		}
		if p.Trusted {
			trusted = "trusted"
		}
		fmt.Printf("%s  %s  %s  digest=%s\n", p.Name, enabled, trusted, plugin.PluginDigest(p))
		shown++
	}
	if shown == 0 {
		if name != "" {
			return fmt.Errorf("no plugin %q", name)
		}
		fmt.Fprintln(os.Stderr, "no plugins found")
	}
	return nil
}

func pluginTrustCmd(args []string, trusted bool) error {
	action := "trust"
	if !trusted {
		action = "untrust"
	}
	name := ""
	digest := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--digest":
			if i+1 >= len(args) {
				return fmt.Errorf("--digest requires a value")
			}
			i++
			digest = strings.TrimSpace(args[i])
		case strings.HasPrefix(args[i], "--digest="):
			digest = strings.TrimSpace(strings.TrimPrefix(args[i], "--digest="))
		case strings.HasPrefix(args[i], "-"):
			return fmt.Errorf("unknown flag: %s", args[i])
		default:
			if name != "" {
				return fmt.Errorf("usage: createcode plugin %s <name> [--digest <sha256>]", action)
			}
			name = args[i]
		}
	}
	if name == "" {
		return fmt.Errorf("usage: createcode plugin %s <name> [--digest <sha256>]", action)
	}
	cwd, _ := os.Getwd()
	if err := plugin.SetTrustedExpected(cwd, name, trusted, digest); err != nil {
		return err
	}
	result := "trusted"
	if !trusted {
		result = "untrusted"
	}
	fmt.Printf("%s %s\n", result, name)
	return nil
}
