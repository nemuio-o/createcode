package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/memory"
)

const memoryUsage = "usage: createcode memory [show [--all] [--scope S] | add <text> | import <file.md> | decisions add <text> | feedback add <text> | path] [--scope global|project|session] [--session ID] [--cwd DIR]"

func memoryCmd(args []string) error {
	cwd, _ := os.Getwd()
	scopeName, sessionID := "", ""
	all := false
	var rest []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			if strings.TrimSpace(args[i]) == "" {
				return fmt.Errorf("--cwd requires a value")
			}
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			v := strings.TrimPrefix(args[i], "--cwd=")
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--cwd requires a value")
			}
			cwd = v
		case args[i] == "--scope":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return fmt.Errorf("--scope requires a value")
			}
			i++
			scopeName = args[i]
		case strings.HasPrefix(args[i], "--scope="):
			scopeName = strings.TrimPrefix(args[i], "--scope=")
			if strings.TrimSpace(scopeName) == "" {
				return fmt.Errorf("--scope requires a value")
			}
		case args[i] == "--session":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return fmt.Errorf("--session requires a value")
			}
			i++
			sessionID = args[i]
		case strings.HasPrefix(args[i], "--session="):
			sessionID = strings.TrimPrefix(args[i], "--session=")
			if strings.TrimSpace(sessionID) == "" {
				return fmt.Errorf("--session requires a value")
			}
		case args[i] == "--all":
			all = true
		case strings.HasPrefix(args[i], "-"):
			return fmt.Errorf("unknown flag: %s", args[i])
		default:
			rest = append(rest, args[i])
		}
	}
	resolver := memory.Resolver{Root: cwd, SessionID: sessionID}
	var scope memory.Scope
	scopeSet := false
	if scopeName != "" {
		var err error
		scope, err = memory.ParseScope(scopeName)
		if err != nil {
			return err
		}
		scopeSet = true
		if scope == memory.ScopeSession && sessionID == "" {
			return fmt.Errorf("--scope session requires --session")
		}
	}
	sub := "show"
	if len(rest) > 0 {
		sub = rest[0]
		rest = rest[1:]
	}
	switch sub {
	case "show":
		if len(rest) != 0 {
			return errors.New(memoryUsage)
		}
		return memoryShow(resolver, scope, scopeSet, all)
	case "add":
		text := strings.TrimSpace(strings.Join(rest, " "))
		if text == "" {
			return errors.New(memoryUsage)
		}
		target := memory.ScopeProject
		if scopeSet {
			target = scope
		}
		path, _, err := resolver.Add(target, memory.CategoryMemory, text)
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	case "import":
		if len(rest) != 1 {
			return fmt.Errorf("usage: createcode memory import <file.md> [--scope global|project|session] [--session ID] [--cwd DIR]")
		}
		target := memory.ScopeProject
		if scopeSet {
			target = scope
		}
		res, err := resolver.Import(target, rest[0])
		if err != nil {
			return err
		}
		fmt.Printf("%s (%d imported, %d skipped)\n", res.Path, res.Imported, res.Skipped)
		return nil
	case "decisions", "feedback":
		if len(rest) < 2 || rest[0] != "add" || strings.TrimSpace(strings.Join(rest[1:], " ")) == "" {
			return fmt.Errorf("usage: createcode memory %s add <text> [--scope global|project|session] [--cwd DIR]", sub)
		}
		category := memory.CategoryDecisions
		if sub == "feedback" {
			category = memory.CategoryFeedback
		}
		target := memory.ScopeProject
		if scopeSet {
			target = scope
		}
		path, added, err := resolver.Add(target, category, strings.Join(rest[1:], " "))
		if err != nil {
			return err
		}
		if !added {
			fmt.Println("already recorded: " + path)
			return nil
		}
		fmt.Println(path)
		return nil
	case "path":
		if len(rest) != 0 {
			return fmt.Errorf("usage: createcode memory path [--scope global|project|session] [--cwd DIR]")
		}
		if scopeSet && scope != memory.ScopeProject {
			p, err := resolver.File(scope, "memory.md")
			if err != nil {
				return err
			}
			fmt.Println(p)
			return nil
		}
		fmt.Println(memory.Path(cwd))
		return nil
	default:
		return errors.New(memoryUsage)
	}
}

func memoryShow(r memory.Resolver, scope memory.Scope, scopeSet, all bool) error {
	if scopeSet {
		layers, err := r.Layers()
		if err != nil {
			return err
		}
		for _, layer := range layers {
			if layer.Scope != scope {
				continue
			}
			fmt.Print(memory.Render(layer.Entries))
			return nil
		}
		fmt.Fprintln(os.Stderr, "no memory")
		return nil
	}
	if all {
		layers, err := r.Layers()
		if err != nil {
			return err
		}
		if len(layers) == 0 {
			fmt.Fprintln(os.Stderr, "no memory")
			return nil
		}
		for _, layer := range layers {
			fmt.Printf("# %s\n", layer.Scope)
			fmt.Print(memory.Render(layer.Entries))
		}
		return nil
	}
	entries, err := r.Resolve()
	if err != nil {
		return err
	}
	text := memory.Render(entries)
	if strings.TrimSpace(text) == "" {
		fmt.Fprintln(os.Stderr, "no memory")
		return nil
	}
	fmt.Print(text)
	return nil
}
