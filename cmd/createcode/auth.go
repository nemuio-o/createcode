package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

const authUsage = "usage: createcode auth set [--replace] [PROVIDER] KEY | list | remove [PROVIDER] [--index N]"

// authCmd manages the credential store at ~/.createcode/secrets.json.
func authCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf(authUsage)
	}
	switch args[0] {
	case "set":
		provider, key, replace, err := authSetArgs(args[1:])
		if err != nil {
			return err
		}
		var index int
		if replace {
			index, err = config.ReplaceSecretKey(provider, key)
		} else {
			index, err = config.AddSecretKey(provider, key)
		}
		if err != nil {
			return err
		}
		fmt.Printf("%s[%d] = %s\n", provider, index, config.MaskSecret(key))
		return nil
	case "list":
		if len(args) != 1 {
			return fmt.Errorf("usage: createcode auth list")
		}
		groups, err := config.SecretKeyGroups()
		if err != nil {
			return err
		}
		entries, err := config.ListSecrets()
		if err != nil {
			return err
		}
		unreadable := 0
		for _, entry := range entries {
			if entry.Unreadable {
				unreadable++
			}
		}
		if len(groups) == 0 && unreadable == 0 {
			fmt.Println("no stored credentials")
			return nil
		}
		for _, group := range groups {
			masks := make([]string, 0, len(group.Keys))
			for _, key := range group.Keys {
				masks = append(masks, config.MaskSecret(key))
			}
			noun := "keys"
			if len(group.Keys) == 1 {
				noun = "key"
			}
			fmt.Printf("%s (%d %s): %s\n", group.Provider, len(group.Keys), noun, strings.Join(masks, ", "))
		}
		for _, entry := range entries {
			if entry.Unreadable {
				fmt.Printf("%s = unreadable\n", entry.Name)
				continue
			}
			fmt.Printf("%s = %s\n", entry.Name, config.MaskSecret(entry.Value))
		}
		return nil
	case "remove":
		provider, index, err := authRemoveArgs(args[1:])
		if err != nil {
			return err
		}
		removed, err := config.RemoveSecretKeys(provider, index)
		if err != nil {
			return err
		}
		if index == 0 {
			fmt.Printf("removed %s (%d keys)\n", provider, removed)
		} else {
			fmt.Printf("removed %s[%d]\n", provider, index)
		}
		return nil
	default:
		return fmt.Errorf(authUsage)
	}
}

func authSetArgs(args []string) (provider, key string, replace bool, err error) {
	positional := make([]string, 0, 2)
	for _, arg := range args {
		switch arg {
		case "--replace":
			replace = true
		default:
			if strings.HasPrefix(arg, "--") {
				return "", "", false, fmt.Errorf("unknown flag %q", arg)
			}
			positional = append(positional, arg)
		}
	}
	switch len(positional) {
	case 1:
		if strings.TrimSpace(positional[0]) == "" {
			return "", "", false, fmt.Errorf("auth set requires a key")
		}
		return config.DefaultSecretName, positional[0], replace, nil
	case 2:
		provider = strings.TrimSpace(positional[0])
		key = positional[1]
		if provider == "" || strings.TrimSpace(key) == "" {
			return "", "", false, fmt.Errorf(authUsage)
		}
		return provider, key, replace, nil
	default:
		return "", "", false, fmt.Errorf(authUsage)
	}
}

func authRemoveArgs(args []string) (provider string, index int, err error) {
	provider = config.DefaultSecretName
	positional := make([]string, 0, 1)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--index":
			if i+1 >= len(args) {
				return "", 0, fmt.Errorf("--index requires a value")
			}
			i++
			index, err = parseKeyIndex(args[i])
			if err != nil {
				return "", 0, err
			}
		case strings.HasPrefix(arg, "--index="):
			index, err = parseKeyIndex(strings.TrimPrefix(arg, "--index="))
			if err != nil {
				return "", 0, err
			}
		case strings.HasPrefix(arg, "--"):
			return "", 0, fmt.Errorf("unknown flag %q", arg)
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) > 1 {
		return "", 0, fmt.Errorf(authUsage)
	}
	if len(positional) == 1 {
		provider = strings.TrimSpace(positional[0])
		if provider == "" {
			return "", 0, fmt.Errorf("auth remove requires a non-empty provider")
		}
	}
	return provider, index, nil
}

func parseKeyIndex(raw string) (int, error) {
	index, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || index < 1 {
		return 0, fmt.Errorf("--index must be a positive integer")
	}
	return index, nil
}
