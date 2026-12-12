package pricing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
)

type Price struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
}

type Table map[string]Price

func DefaultPath() (string, error) {
	if p := os.Getenv("CREATECODE_PRICING"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".createcode", "pricing.json"), nil
}

func Load(path string) (Table, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Table{}, nil
		}
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var raw map[string]json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("pricing: invalid JSON: %w", err)
	}
	if raw == nil {
		return nil, errors.New("pricing: document must be a JSON object")
	}
	if err := ensureEOF(dec); err != nil {
		return nil, err
	}
	table := make(Table, len(raw))
	for model, value := range raw {
		if len(bytes.TrimSpace(value)) == 0 || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, fmt.Errorf("pricing: model %q must be an object", model)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(value, &fields); err != nil {
			return nil, fmt.Errorf("pricing: model %q must be an object: %w", model, err)
		}
		input, err := decodePrice(model, "input", fields)
		if err != nil {
			return nil, err
		}
		output, err := decodePrice(model, "output", fields)
		if err != nil {
			return nil, err
		}
		table[model] = Price{Input: input, Output: output}
	}
	return table, nil
}

func decodePrice(model, field string, fields map[string]json.RawMessage) (float64, error) {
	raw, ok := fields[field]
	if !ok {
		return 0, fmt.Errorf("pricing: model %q is missing %q", model, field)
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, fmt.Errorf("pricing: model %q %q must be a number", model, field)
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return 0, fmt.Errorf("pricing: model %q %q must be a finite non-negative number", model, field)
	}
	return n, nil
}

func ensureEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("pricing: unexpected data after the JSON object")
		}
		return fmt.Errorf("pricing: invalid JSON: %w", err)
	}
	return nil
}

func LoadDefault() (table Table, source string, err error) {
	path, err := DefaultPath()
	if err != nil {
		return Table{}, "", err
	}
	table, err = Load(path)
	if err != nil {
		return Table{}, path, err
	}
	if len(table) == 0 {
		if _, statErr := os.Stat(path); errors.Is(statErr, fs.ErrNotExist) {
			return table, "", nil
		}
	}
	return table, path, nil
}

func (t Table) Estimate(model string, inputTokens, outputTokens int64) *float64 {
	price, ok := t[model]
	if !ok {
		return nil
	}
	cost := (float64(inputTokens)*price.Input + float64(outputTokens)*price.Output) / 1_000_000
	return &cost
}

func (t Table) Models() []string {
	names := make([]string, 0, len(t))
	for name := range t {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
