// Package workflow stores named shell-command sequences under
// <root>/.createcode/workflows for replay.
package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Workflow is a named, ordered list of shell commands.
type Workflow struct {
	Name  string   `json:"name"`
	Steps []string `json:"steps"`
}

// Dir returns <root>/.createcode/workflows ("" when root is empty).
func Dir(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Join(root, ".createcode", "workflows")
}

// Save writes wf to <root>/.createcode/workflows/<name>.json and returns the path.
func Save(root string, wf Workflow) (string, error) {
	if !nameRe.MatchString(wf.Name) {
		return "", fmt.Errorf("invalid workflow name %q", wf.Name)
	}
	if len(wf.Steps) == 0 {
		return "", fmt.Errorf("workflow %q has no steps", wf.Name)
	}
	dir := Dir(root)
	if dir == "" {
		return "", fmt.Errorf("cannot resolve workflow directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(wf, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, wf.Name+".json")
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// Load reads the named workflow.
func Load(root, name string) (Workflow, error) {
	if !nameRe.MatchString(name) {
		return Workflow{}, fmt.Errorf("invalid workflow name %q", name)
	}
	dir := Dir(root)
	if dir == "" {
		return Workflow{}, fmt.Errorf("cannot resolve workflow directory")
	}
	b, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		if os.IsNotExist(err) {
			return Workflow{}, fmt.Errorf("workflow %q not found", name)
		}
		return Workflow{}, err
	}
	var wf Workflow
	if err := json.Unmarshal(b, &wf); err != nil {
		return Workflow{}, fmt.Errorf("workflow %q is corrupt: %w", name, err)
	}
	return wf, nil
}

// List returns stored workflow names, sorted. A missing directory is not an error.
func List(root string) ([]string, error) {
	dir := Dir(root)
	if dir == "" {
		return nil, nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		base := strings.TrimSuffix(e.Name(), ".json")
		if nameRe.MatchString(base) {
			out = append(out, base)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Remove deletes the named workflow's file.
func Remove(root, name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("invalid workflow name %q", name)
	}
	dir := Dir(root)
	if dir == "" {
		return fmt.Errorf("cannot resolve workflow directory")
	}
	err := os.Remove(filepath.Join(dir, name+".json"))
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("workflow %q not found", name)
		}
		return err
	}
	return nil
}
