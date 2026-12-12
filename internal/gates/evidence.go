package gates

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type HEAD struct {
	Commit string `json:"commit"`
	Tree   string `json:"tree"`
	Branch string `json:"branch,omitempty"`
	Dirty  bool   `json:"dirty"`
}

type CommandResult struct {
	Command       string  `json:"command"`
	ExitCode      int     `json:"exitCode"`
	StartedAtUtc  string  `json:"startedAtUtc"`
	FinishedAtUtc string  `json:"finishedAtUtc"`
	Seconds       float64 `json:"seconds"`
}

type Record struct {
	Gate          string          `json:"gate"`
	RecordedAtUtc string          `json:"recordedAtUtc"`
	Head          HEAD            `json:"head"`
	Commands      []CommandResult `json:"commands"`
	Result        string          `json:"result"`
	Note          string          `json:"note,omitempty"`
}

type History struct {
	SchemaVersion int      `json:"schemaVersion"`
	Gate          string   `json:"gate"`
	History       []Record `json:"history"`
}

func CurrentHEAD(root string) (HEAD, error) {
	commit, err := gitOutput(root, "rev-parse", "HEAD")
	if err != nil {
		return HEAD{}, err
	}
	tree, err := gitOutput(root, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return HEAD{}, err
	}
	branch, _ := gitOutput(root, "symbolic-ref", "--short", "-q", "HEAD")
	status, err := gitOutput(root, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return HEAD{}, err
	}
	return HEAD{Commit: commit, Tree: tree, Branch: branch, Dirty: status != ""}, nil
}

func gitOutput(root string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func RunCommands(root string, commands []string, timeout time.Duration) []CommandResult {
	results := make([]CommandResult, 0, len(commands))
	for _, command := range commands {
		results = append(results, runCommand(root, command, timeout))
	}
	return results
}

func runCommand(root, command string, timeout time.Duration) CommandResult {
	ctx := context.Background()
	cancel := func() {}
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd.exe", "/d", "/s", "/c", command)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", command)
	}
	cmd.Dir = root

	started := time.Now().UTC()
	err := cmd.Run()
	finished := time.Now().UTC()

	exitCode := 0
	if err != nil {
		exitCode = -1
		var exitErr *exec.ExitError
		if ok := asExitError(err, &exitErr); ok {
			exitCode = exitErr.ExitCode()
		}
	}
	return CommandResult{
		Command:       command,
		ExitCode:      exitCode,
		StartedAtUtc:  started.Format(time.RFC3339Nano),
		FinishedAtUtc: finished.Format(time.RFC3339Nano),
		Seconds:       finished.Sub(started).Seconds(),
	}
}

func asExitError(err error, target **exec.ExitError) bool {
	exitErr, ok := err.(*exec.ExitError)
	if ok {
		*target = exitErr
	}
	return ok
}

func ResultFromCommands(commands []CommandResult) string {
	if len(commands) == 0 {
		return "unverified"
	}
	for _, c := range commands {
		if c.ExitCode != 0 {
			return "fail"
		}
	}
	return "pass"
}

func NewRecord(gate string, head HEAD, commands []CommandResult, note string) Record {
	return Record{
		Gate:          gate,
		RecordedAtUtc: time.Now().UTC().Format(time.RFC3339Nano),
		Head:          head,
		Commands:      commands,
		Result:        ResultFromCommands(commands),
		Note:          note,
	}
}

func LoadHistory(path string) (History, error) {
	h := History{SchemaVersion: SchemaVersion, History: []Record{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return h, nil
		}
		return h, err
	}
	if HasBOM(data) {
		return h, fmt.Errorf("%s: unexpected UTF-8 BOM", path)
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return h, fmt.Errorf("%s: %w", path, err)
	}
	if h.History == nil {
		h.History = []Record{}
	}
	if h.SchemaVersion == 0 {
		h.SchemaVersion = SchemaVersion
	}
	return h, nil
}

func AppendHistory(path string, record Record) (History, error) {
	if err := validateRecord(record); err != nil {
		return History{}, err
	}
	h, err := LoadHistory(path)
	if err != nil {
		return History{}, err
	}
	if h.Gate != "" && h.Gate != record.Gate {
		return History{}, fmt.Errorf("%s: history belongs to %s, not %s", path, h.Gate, record.Gate)
	}
	h.SchemaVersion = SchemaVersion
	h.Gate = record.Gate
	h.History = append(h.History, record)
	if err := writeJSON(path, h); err != nil {
		return History{}, err
	}
	return h, nil
}

func validateRecord(record Record) error {
	if strings.TrimSpace(record.Gate) == "" {
		return fmt.Errorf("record gate must not be empty")
	}
	if record.Head.Commit == "" || record.Head.Tree == "" {
		return fmt.Errorf("record head must include commit and tree")
	}
	switch record.Result {
	case "pass":
		if len(record.Commands) == 0 {
			return fmt.Errorf("pass requires at least one executed command")
		}
		for _, c := range record.Commands {
			if c.ExitCode != 0 {
				return fmt.Errorf("pass requires every command to exit 0")
			}
		}
	case "fail", "unverified":
	default:
		return fmt.Errorf("unsupported record result %q", record.Result)
	}
	return nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".gate-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func StatusAt(h History, commit string) string {
	for i := len(h.History) - 1; i >= 0; i-- {
		r := h.History[i]
		if r.Head.Commit != commit {
			continue
		}
		if r.Result == "pass" || r.Result == "fail" {
			return r.Result
		}
	}
	return "unverified"
}

func StatusForGate(path, commit string) (string, error) {
	h, err := LoadHistory(path)
	if err != nil {
		return "", err
	}
	return StatusAt(h, commit), nil
}
