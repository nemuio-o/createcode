package gates

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const SchemaVersion = 1

var RequiredIDs = []string{
	"G-PB-01", "G-PB-02", "G-PB-03", "G-PB-04",
	"G-PB-05", "G-PB-06", "G-PB-07", "G-PB-08",
	"G-PB-09", "G-PB-10", "G-PB-11", "G-PB-12",
}

var allowedStatus = map[string]bool{
	"unverified": true,
	"pass":       true,
	"fail":       true,
	"deferred":   true,
}

type Gate struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Phase       string   `json:"phase"`
	Requirement string   `json:"requirement"`
	Evidence    []string `json:"evidence"`
	Status      string   `json:"status"`
}

func ValidateRegistry(data []byte) ([]Gate, error) {
	var doc struct {
		SchemaVersion int               `json:"schemaVersion"`
		Gates         []json.RawMessage `json:"gates"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode registry: %w", err)
	}
	if doc.SchemaVersion < 1 {
		return nil, fmt.Errorf("registry schemaVersion must be >= 1")
	}
	seen := map[string]bool{}
	var out []Gate
	for i, raw := range doc.Gates {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("gates[%d]: decode object: %w", i, err)
		}
		id, err := requiredString(fields, "id")
		if err != nil {
			return nil, fmt.Errorf("gates[%d]: %w", i, err)
		}
		if seen[id] {
			return nil, fmt.Errorf("duplicate gate id %q", id)
		}
		seen[id] = true
		if !strings.HasPrefix(id, "G-PB-") {
			continue
		}
		title, err := requiredString(fields, "title")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		phase, err := requiredString(fields, "phase")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		requirement, err := requiredString(fields, "requirement")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		status, err := requiredString(fields, "status")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		if !allowedStatus[status] {
			return nil, fmt.Errorf("%s: unsupported status %q", id, status)
		}
		if _, ok := fields["evidence"]; !ok {
			return nil, fmt.Errorf("%s: missing required key %q", id, "evidence")
		}
		var evidence []string
		if err := json.Unmarshal(fields["evidence"], &evidence); err != nil {
			return nil, fmt.Errorf("%s: evidence must be an array of strings: %w", id, err)
		}
		out = append(out, Gate{
			ID:          id,
			Title:       title,
			Phase:       phase,
			Requirement: requirement,
			Evidence:    evidence,
			Status:      status,
		})
	}
	for _, id := range RequiredIDs {
		if !seen[id] {
			return nil, fmt.Errorf("missing required gate %s", id)
		}
	}
	return out, nil
}

func requiredString(fields map[string]json.RawMessage, key string) (string, error) {
	raw, ok := fields[key]
	if !ok {
		return "", fmt.Errorf("missing required key %q", key)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("%q must be a string: %w", key, err)
	}
	if strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("%q must not be empty", key)
	}
	return s, nil
}

func LoadRegistry(path string) ([]Gate, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ValidateRegistry(data)
}

func FindGate(gates []Gate, id string) (Gate, bool) {
	for _, g := range gates {
		if g.ID == id {
			return g, true
		}
	}
	return Gate{}, false
}

func SortGates(gates []Gate) {
	sort.Slice(gates, func(i, j int) bool { return gates[i].ID < gates[j].ID })
}

func EvidencePath(docsDir, gateID string) string {
	return filepath.Join(docsDir, "gates", gateID+".json")
}

func HasBOM(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF})
}
