// Package notebook reads and edits Jupyter notebooks (nbformat 4) while
// preserving fields it does not understand.
package notebook

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrConflict is returned when the notebook changed on disk after it was read
// and before it was saved.
var ErrConflict = errors.New("notebook: file changed since it was read")

// ErrExecuteUnsupported is returned by ExecuteCell because this build has no
// Jupyter kernel execution backend.
var ErrExecuteUnsupported = errors.New("notebook: cell execution is not supported (no Jupyter kernel backend)")

// CellInfo is a compact description of one cell used by List.
type CellInfo struct {
	Index          int    `json:"index"`
	ID             string `json:"id,omitempty"`
	CellType       string `json:"cell_type"`
	Source         string `json:"source"`
	ExecutionCount *int   `json:"execution_count,omitempty"`
}

// CellView is the fully decoded content of one cell.
type CellView struct {
	Index          int             `json:"index"`
	ID             string          `json:"id,omitempty"`
	CellType       string          `json:"cell_type"`
	Source         string          `json:"source"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
	Outputs        json.RawMessage `json:"outputs,omitempty"`
	ExecutionCount *int            `json:"execution_count,omitempty"`
}

// Cell keeps every field of a notebook cell. Extra holds keys that nbformat
// does not define so a save does not drop them.
type Cell struct {
	CellType       string
	ID             string
	Metadata       json.RawMessage
	Source         []string
	Outputs        json.RawMessage
	ExecutionCount *int
	Extra          map[string]json.RawMessage

	hasID        bool
	hasMetadata  bool
	hasOutputs   bool
	hasExecution bool
}

// MarshalJSON merges the known fields with Extra and always writes source as an
// array of strings, as nbformat expects.
func (c *Cell) MarshalJSON() ([]byte, error) {
	m := make(map[string]json.RawMessage, len(c.Extra)+6)
	for k, v := range c.Extra {
		m[k] = v
	}
	ct, err := json.Marshal(c.CellType)
	if err != nil {
		return nil, err
	}
	m["cell_type"] = ct
	if c.hasID || c.ID != "" {
		id, err := json.Marshal(c.ID)
		if err != nil {
			return nil, err
		}
		m["id"] = id
	}
	metadata := c.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	m["metadata"] = metadata
	source := c.Source
	if source == nil {
		source = []string{}
	}
	src, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	m["source"] = src
	if c.hasOutputs || c.CellType == "code" {
		outputs := c.Outputs
		if len(outputs) == 0 {
			outputs = json.RawMessage(`[]`)
		}
		m["outputs"] = outputs
	}
	if c.hasExecution || c.CellType == "code" {
		if c.ExecutionCount == nil {
			m["execution_count"] = json.RawMessage(`null`)
		} else {
			count, err := json.Marshal(*c.ExecutionCount)
			if err != nil {
				return nil, err
			}
			m["execution_count"] = count
		}
	}
	return json.Marshal(m)
}

// Notebook is an opened notebook. Save refuses to overwrite a file whose
// modification time or size no longer match the values captured by Open.
type Notebook struct {
	path    string
	modTime time.Time
	size    int64
	perm    os.FileMode
	raw     map[string]json.RawMessage
	cells   []*Cell
}

// Open reads and validates a notebook.
func Open(path string) (*Notebook, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	n, err := parse(data)
	if err != nil {
		return nil, err
	}
	n.path = path
	n.modTime = info.ModTime()
	n.size = info.Size()
	n.perm = info.Mode().Perm()
	if n.perm == 0 {
		n.perm = 0o644
	}
	return n, nil
}

func parse(data []byte) (*Notebook, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, fmt.Errorf("notebook: invalid JSON: %w", err)
	}
	if fields == nil {
		return nil, fmt.Errorf("notebook: expected a JSON object")
	}
	rawFormat, ok := fields["nbformat"]
	if !ok {
		return nil, fmt.Errorf("notebook: missing nbformat")
	}
	var format int
	if err := json.Unmarshal(rawFormat, &format); err != nil {
		return nil, fmt.Errorf("notebook: nbformat must be an integer: %w", err)
	}
	if format != 4 {
		return nil, fmt.Errorf("notebook: unsupported nbformat %d (want 4)", format)
	}
	rawCells, ok := fields["cells"]
	if !ok {
		return nil, fmt.Errorf("notebook: missing cells")
	}
	var cellJSON []json.RawMessage
	if err := json.Unmarshal(rawCells, &cellJSON); err != nil {
		return nil, fmt.Errorf("notebook: cells must be an array: %w", err)
	}
	cells := make([]*Cell, 0, len(cellJSON))
	for i, raw := range cellJSON {
		c, err := parseCell(raw)
		if err != nil {
			return nil, fmt.Errorf("notebook: cell %d: %w", i, err)
		}
		cells = append(cells, c)
	}
	return &Notebook{raw: fields, cells: cells}, nil
}

func parseCell(raw json.RawMessage) (*Cell, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("invalid cell JSON: %w", err)
	}
	if fields == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	c := &Cell{Extra: make(map[string]json.RawMessage)}
	for key, value := range fields {
		switch key {
		case "cell_type":
			if err := json.Unmarshal(value, &c.CellType); err != nil {
				return nil, fmt.Errorf("cell_type must be a string: %w", err)
			}
		case "id":
			if err := json.Unmarshal(value, &c.ID); err != nil {
				return nil, fmt.Errorf("id must be a string: %w", err)
			}
			c.hasID = true
		case "metadata":
			c.Metadata = cloneRaw(value)
			c.hasMetadata = true
		case "source":
			src, err := decodeSource(value)
			if err != nil {
				return nil, err
			}
			c.Source = src
		case "outputs":
			c.Outputs = cloneRaw(value)
			c.hasOutputs = true
		case "execution_count":
			var count *int
			if err := json.Unmarshal(value, &count); err != nil {
				return nil, fmt.Errorf("execution_count must be an integer or null: %w", err)
			}
			c.ExecutionCount = count
			c.hasExecution = true
		default:
			c.Extra[key] = cloneRaw(value)
		}
	}
	if strings.TrimSpace(c.CellType) == "" {
		return nil, fmt.Errorf("missing cell_type")
	}
	if c.Source == nil {
		c.Source = []string{}
	}
	return c, nil
}

func decodeSource(raw json.RawMessage) ([]string, error) {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return sourceLines(text), nil
	}
	var lines []string
	if err := json.Unmarshal(raw, &lines); err == nil {
		if lines == nil {
			lines = []string{}
		}
		return lines, nil
	}
	return nil, fmt.Errorf("source must be a string or an array of strings")
}

// sourceLines converts a source string into nbformat's array-of-lines form.
func sourceLines(text string) []string {
	if text == "" {
		return []string{}
	}
	lines := make([]string, 0, strings.Count(text, "\n")+1)
	for len(text) > 0 {
		i := strings.IndexByte(text, '\n')
		if i < 0 {
			lines = append(lines, text)
			break
		}
		lines = append(lines, text[:i+1])
		text = text[i+1:]
	}
	return lines
}

func cloneRaw(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return nil
	}
	out := make(json.RawMessage, len(raw))
	copy(out, raw)
	return out
}

// MarshalJSON writes the notebook with nbformat 4 and the current cells while
// keeping every other top-level field.
func (n *Notebook) MarshalJSON() ([]byte, error) {
	fields := make(map[string]json.RawMessage, len(n.raw)+2)
	for key, value := range n.raw {
		if key == "cells" || key == "nbformat" {
			continue
		}
		fields[key] = value
	}
	fields["nbformat"] = json.RawMessage(`4`)
	cells, err := json.Marshal(n.cells)
	if err != nil {
		return nil, err
	}
	fields["cells"] = cells
	return json.MarshalIndent(fields, "", "  ")
}

// Save writes the notebook atomically (temporary file followed by rename) after
// verifying that the file has not changed since Open.
func (n *Notebook) Save() error {
	info, err := os.Stat(n.path)
	if err != nil {
		return err
	}
	if !info.ModTime().Equal(n.modTime) || info.Size() != n.size {
		return fmt.Errorf("%w: %s", ErrConflict, filepath.Base(n.path))
	}
	data, err := json.Marshal(n)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(n.path)
	base := filepath.Base(n.path)
	tmp, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if err := tmp.Chmod(n.perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, n.path); err != nil {
		os.Remove(tmpName)
		return err
	}
	if info, err := os.Stat(n.path); err == nil {
		n.modTime = info.ModTime()
		n.size = info.Size()
		n.perm = info.Mode().Perm()
	}
	return nil
}

// Len reports the number of cells.
func (n *Notebook) Len() int { return len(n.cells) }

func (n *Notebook) resolve(ref string) (int, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return -1, fmt.Errorf("cell reference is required")
	}
	// Cell IDs are arbitrary strings and may consist only of digits. Resolve
	// an exact ID before interpreting the same string as an array index.
	for i, c := range n.cells {
		if c.ID == ref {
			return i, nil
		}
	}
	if index, err := strconv.Atoi(ref); err == nil {
		if index < 0 || index >= len(n.cells) {
			return -1, fmt.Errorf("cell index out of range: %d (have %d cells)", index, len(n.cells))
		}
		return index, nil
	}
	return -1, fmt.Errorf("cell id not found: %s", ref)
}

func (c *Cell) view(index int) CellView {
	return CellView{
		Index:          index,
		ID:             c.ID,
		CellType:       c.CellType,
		Source:         strings.Join(c.Source, ""),
		Metadata:       cloneRaw(c.Metadata),
		Outputs:        cloneRaw(c.Outputs),
		ExecutionCount: c.ExecutionCount,
	}
}

func (n *Notebook) list() []CellInfo {
	out := make([]CellInfo, 0, len(n.cells))
	for i, c := range n.cells {
		out = append(out, CellInfo{
			Index:          i,
			ID:             c.ID,
			CellType:       c.CellType,
			Source:         strings.Join(c.Source, ""),
			ExecutionCount: c.ExecutionCount,
		})
	}
	return out
}

// List returns a compact description of every cell.
func List(file string) ([]CellInfo, error) {
	n, err := Open(file)
	if err != nil {
		return nil, err
	}
	return n.list(), nil
}

// GetCell returns one cell by zero-based index or by id.
func GetCell(file, ref string) (*CellView, error) {
	n, err := Open(file)
	if err != nil {
		return nil, err
	}
	index, err := n.resolve(ref)
	if err != nil {
		return nil, err
	}
	view := n.cells[index].view(index)
	return &view, nil
}
