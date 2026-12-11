package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nemuio-o/createcode/internal/gates"
)

type stringList []string

func (s *stringList) String() string { return fmt.Sprint([]string(*s)) }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func main() {
	gateID := flag.String("gate", "", "gate id (G-PB-01..G-PB-12)")
	docsDir := flag.String("docs", "docs", "documentation directory")
	root := flag.String("root", ".", "repository root")
	note := flag.String("note", "", "free-form note stored with the evidence")
	timeout := flag.Duration("timeout", 10*time.Minute, "per-command timeout (0 disables)")
	var commands stringList
	flag.Var(&commands, "cmd", "command to execute and record (repeatable)")
	flag.Parse()

	if *gateID == "" {
		fmt.Fprintln(os.Stderr, "error: -gate is required")
		os.Exit(2)
	}
	if err := run(*gateID, *docsDir, *root, *note, *timeout, commands); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(gateID, docsDir, root, note string, timeout time.Duration, commands []string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	registryPath := filepath.Join(absRoot, docsDir, "release-gates.json")
	registry, err := gates.LoadRegistry(registryPath)
	if err != nil {
		return err
	}
	if _, ok := gates.FindGate(registry, gateID); !ok {
		return fmt.Errorf("gate %s is not registered in %s", gateID, registryPath)
	}

	head, err := gates.CurrentHEAD(absRoot)
	if err != nil {
		return err
	}
	results := gates.RunCommands(absRoot, commands, timeout)
	record := gates.NewRecord(gateID, head, results, note)
	path := filepath.Join(absRoot, gates.EvidencePath(docsDir, gateID))
	if _, err := gates.AppendHistory(path, record); err != nil {
		return err
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(record); err != nil {
		return err
	}
	if record.Result != "pass" {
		return fmt.Errorf("gate %s recorded with result %s", gateID, record.Result)
	}
	return nil
}
