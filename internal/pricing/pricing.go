// Package pricing loads optional per-model token prices used to estimate the
// cost of a session. Prices are USD per 1M tokens. No price is ever guessed:
// a model that is not listed has no estimate.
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

// Price is the price of one model in USD per 1M tokens.
type Price struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
}

// Table maps "provider/model" to its price.
type Table map[string]Price

// DefaultPath returns the pricing file path: CREATECODE_PRICING when set,
// otherwise ~/.createcode/pricing.json.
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

// Load reads and validates a pricing file. A missing file is not an error:
// it yields an empty table. Malformed JSON, a non-object document, a non-object
// model entry, missing input/output values, or a negative/non-finite price are
// errors, so a broken file cannot silently produce bogus costs.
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

// LoadDefault loads the user pricing file. source is the path that was read
// (empty when the file does not exist or cannot be resolved). A parse error is
// returned with source set so callers can report it and still show usage.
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

// Estimate returns the estimated USD cost for the given known token counts, or
// nil when the model has no price. Unknown usage is never included here.
func (t Table) Estimate(model string, inputTokens, outputTokens int64) *float64 {
	price, ok := t[model]
	if !ok {
		return nil
	}
	cost := (float64(inputTokens)*price.Input + float64(outputTokens)*price.Output) / 1_000_000
	return &cost
}

// Models returns the sorted model names in the table.
func (t Table) Models() []string {
	names := make([]string, 0, len(t))
	for name := range t {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
