package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/gates"
)

type gateListItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Phase       string `json:"phase"`
	Requirement string `json:"requirement"`
	Status      string `json:"status"`
	Records     int    `json:"records"`
	EvidenceAt  string `json:"evidenceAtCommit,omitempty"`
}

type gateShowResult struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Phase       string         `json:"phase"`
	Requirement string         `json:"requirement"`
	Status      string         `json:"status"`
	Records     int            `json:"records"`
	Head        gates.HEAD     `json:"head"`
	History     []gates.Record `json:"history"`
}

type gateStringList []string

func (s *gateStringList) String() string { return fmt.Sprint([]string(*s)) }

func (s *gateStringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

type gateListResult struct {
	Head  gates.HEAD     `json:"head"`
	Gates []gateListItem `json:"gates"`
}

func gateCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode gate list|show <id>|record <id>")
	}
	switch args[0] {
	case "list":
		return gateListCmd(args[1:])
	case "show":
		return gateShowCmd(args[1:])
	case "record":
		return gateRecordCmd(args[1:])
	default:
		return fmt.Errorf("unknown gate command %q", args[0])
	}
}

func splitGateArgs(fs *flag.FlagSet, args []string) ([]string, []string) {
	var flagArgs, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			positional = append(positional, a)
			continue
		}
		flagArgs = append(flagArgs, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}
	return flagArgs, positional
}

func gateListCmd(args []string) error {
	fs := flag.NewFlagSet("gate list", flag.ContinueOnError)
	docsDir := fs.String("docs", "docs", "documentation directory")
	root := fs.String("root", ".", "repository root")
	asJSON := fs.Bool("json", false, "write JSON")
	flagArgs, _ := splitGateArgs(fs, args)
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	absRoot, registry, head, err := loadGateRegistry(*root, *docsDir)
	if err != nil {
		return err
	}
	gates.SortGates(registry)
	result := gateListResult{Head: head}
	for _, g := range registry {
		history, err := gates.LoadHistory(filepath.Join(absRoot, gates.EvidencePath(*docsDir, g.ID)))
		if err != nil {
			return err
		}
		item := gateListItem{
			ID:          g.ID,
			Title:       g.Title,
			Phase:       g.Phase,
			Requirement: g.Requirement,
			Status:      gates.StatusAt(history, head.Commit),
			Records:     len(history.History),
		}
		for i := len(history.History) - 1; i >= 0; i-- {
			if history.History[i].Head.Commit == head.Commit {
				item.EvidenceAt = head.Commit
				break
			}
		}
		result.Gates = append(result.Gates, item)
	}
	if *asJSON {
		return writeGateJSON(result)
	}
	for _, g := range result.Gates {
		fmt.Printf("%s\t%s\t%s\t%s\n", g.ID, g.Status, g.Requirement, g.Title)
	}
	return nil
}

func gateShowCmd(args []string) error {
	fs := flag.NewFlagSet("gate show", flag.ContinueOnError)
	docsDir := fs.String("docs", "docs", "documentation directory")
	root := fs.String("root", ".", "repository root")
	asJSON := fs.Bool("json", false, "write JSON")
	flagArgs, positional := splitGateArgs(fs, args)
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) != 1 {
		return fmt.Errorf("usage: createcode gate show <id>")
	}
	id := positional[0]
	absRoot, registry, head, err := loadGateRegistry(*root, *docsDir)
	if err != nil {
		return err
	}
	gate, ok := gates.FindGate(registry, id)
	if !ok {
		return fmt.Errorf("unknown gate %s", id)
	}
	history, err := gates.LoadHistory(filepath.Join(absRoot, gates.EvidencePath(*docsDir, id)))
	if err != nil {
		return err
	}
	result := gateShowResult{
		ID:          gate.ID,
		Title:       gate.Title,
		Phase:       gate.Phase,
		Requirement: gate.Requirement,
		Status:      gates.StatusAt(history, head.Commit),
		Records:     len(history.History),
		Head:        head,
		History:     history.History,
	}
	if *asJSON {
		return writeGateJSON(result)
	}
	fmt.Printf("%s\t%s\t%s\t%s\n", gate.ID, result.Status, gate.Requirement, gate.Title)
	fmt.Printf("head: %s\ntree: %s\nrecords: %d\n", head.Commit, head.Tree, len(history.History))
	for _, r := range history.History {
		fmt.Printf("- %s %s %s\n", r.RecordedAtUtc, r.Head.Commit, r.Result)
	}
	return nil
}

func gateRecordCmd(args []string) error {
	fs := flag.NewFlagSet("gate record", flag.ContinueOnError)
	docsDir := fs.String("docs", "docs", "documentation directory")
	root := fs.String("root", ".", "repository root")
	note := fs.String("note", "", "free-form note stored with the evidence")
	timeout := fs.Duration("timeout", 10*time.Minute, "per-command timeout (0 disables)")
	var commands gateStringList
	fs.Var(&commands, "cmd", "command to execute and record (repeatable)")
	flagArgs, positional := splitGateArgs(fs, args)
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if len(positional) != 1 {
		return fmt.Errorf("usage: createcode gate record <id> --cmd <command> [--cmd <command>...]")
	}
	id := positional[0]
	absRoot, registry, _, err := loadGateRegistry(*root, *docsDir)
	if err != nil {
		return err
	}
	if _, ok := gates.FindGate(registry, id); !ok {
		return fmt.Errorf("unknown gate %s", id)
	}
	head, err := gates.CurrentHEAD(absRoot)
	if err != nil {
		return err
	}
	results := gates.RunCommands(absRoot, commands, *timeout)
	record := gates.NewRecord(id, head, results, *note)
	path := filepath.Join(absRoot, gates.EvidencePath(*docsDir, id))
	if _, err := gates.AppendHistory(path, record); err != nil {
		return err
	}
	if err := writeGateJSON(record); err != nil {
		return err
	}
	if record.Result != "pass" {
		return fmt.Errorf("gate %s recorded with result %s", id, record.Result)
	}
	return nil
}

func loadGateRegistry(root, docsDir string) (string, []gates.Gate, gates.HEAD, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", nil, gates.HEAD{}, err
	}
	registry, err := gates.LoadRegistry(filepath.Join(absRoot, docsDir, "release-gates.json"))
	if err != nil {
		return "", nil, gates.HEAD{}, err
	}
	head, err := gates.CurrentHEAD(absRoot)
	if err != nil {
		return "", nil, gates.HEAD{}, err
	}
	return absRoot, registry, head, nil
}

func writeGateJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
