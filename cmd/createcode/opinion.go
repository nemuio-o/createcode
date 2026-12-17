package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/opinion"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/providerpreset"
)

func opinionCmd(args []string) error {
	cwd, _ := os.Getwd()
	profile := ""
	system := ""
	jsonOut := false
	var models []string
	var promptParts []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--model":
			if i+1 >= len(args) {
				return fmt.Errorf("--model requires a value")
			}
			i++
			if strings.TrimSpace(args[i]) == "" {
				return fmt.Errorf("--model requires a value")
			}
			models = append(models, args[i])
		case strings.HasPrefix(args[i], "--model="):
			m := strings.TrimPrefix(args[i], "--model=")
			if strings.TrimSpace(m) == "" {
				return fmt.Errorf("--model requires a value")
			}
			models = append(models, m)
		case args[i] == "--system":
			if i+1 >= len(args) {
				return fmt.Errorf("--system requires a value")
			}
			i++
			system = args[i]
		case strings.HasPrefix(args[i], "--system="):
			system = strings.TrimPrefix(args[i], "--system=")
		case args[i] == "--profile":
			if i+1 >= len(args) {
				return fmt.Errorf("--profile requires a value")
			}
			i++
			profile = args[i]
		case strings.HasPrefix(args[i], "--profile="):
			profile = strings.TrimPrefix(args[i], "--profile=")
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
		case strings.HasPrefix(args[i], "-"):
			return fmt.Errorf(`usage: createcode opinion --model M1 --model M2 [--system S] [--cwd DIR] [--profile NAME] [--json] "<prompt>"`)
		default:
			promptParts = append(promptParts, args[i])
		}
	}
	prompt := strings.TrimSpace(strings.Join(promptParts, " "))
	if prompt == "" {
		return fmt.Errorf(`usage: createcode opinion --model M1 --model M2 ... "<prompt>"`)
	}
	if len(models) < 2 {
		return fmt.Errorf("include at least two --model values for a second opinion")
	}
	cfg, err := config.LoadProfileFor(cwd, profile)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, resolveModelID(m))
	}
	results := opinion.AskEach(context.Background(), func(name string) (provider.Completer, string, error) {
		one := cfg
		one.Model = name
		one, err := providerpreset.Apply(one)
		if err != nil {
			return nil, "", err
		}
		return provider.ForModelWithKeys(one.BaseURL, configKeyPool(one), one.Model), one.Model, nil
	}, ids, prompt, system)
	if jsonOut {
		b, err := json.MarshalIndent(results, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	for _, r := range results {
		fmt.Printf("== %s ==\n", r.Model)
		if r.Error != "" {
			fmt.Printf("ERROR: %s\n", r.Error)
		} else {
			fmt.Println(r.Content)
		}
	}
	return nil
}
