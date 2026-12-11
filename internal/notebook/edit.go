package notebook

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

func validCellType(cellType string) (string, error) {
	typ := strings.ToLower(strings.TrimSpace(cellType))
	switch typ {
	case "code", "markdown", "raw":
		return typ, nil
	default:
		return "", fmt.Errorf("unsupported cell type %q (want code, markdown, or raw)", cellType)
	}
}

func (n *Notebook) newID() (string, error) {
	used := make(map[string]bool, len(n.cells))
	for _, c := range n.cells {
		used[c.ID] = true
	}
	for attempt := 0; attempt < 20; attempt++ {
		buf := make([]byte, 6)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		id := hex.EncodeToString(buf)
		if !used[id] {
			return id, nil
		}
	}
	return "", fmt.Errorf("could not generate a unique cell id")
}

func (n *Notebook) insert(index int, cellType, source string) (*Cell, error) {
	if index < 0 || index > len(n.cells) {
		return nil, fmt.Errorf("cell index out of range: %d (allowed 0..%d)", index, len(n.cells))
	}
	typ, err := validCellType(cellType)
	if err != nil {
		return nil, err
	}
	id, err := n.newID()
	if err != nil {
		return nil, err
	}
	c := &Cell{
		CellType:    typ,
		ID:          id,
		Metadata:    json.RawMessage(`{}`),
		Source:      sourceLines(source),
		Extra:       make(map[string]json.RawMessage),
		hasID:       true,
		hasMetadata: true,
	}
	if typ == "code" {
		c.Outputs = json.RawMessage(`[]`)
		c.hasOutputs = true
		c.hasExecution = true
	}
	n.cells = append(n.cells, nil)
	copy(n.cells[index+1:], n.cells[index:])
	n.cells[index] = c
	return c, nil
}

func (c *Cell) setType(cellType string) {
	if cellType == c.CellType {
		return
	}
	c.CellType = cellType
	if cellType == "code" {
		if !c.hasOutputs {
			c.Outputs = json.RawMessage(`[]`)
			c.hasOutputs = true
		}
		c.hasExecution = true
		return
	}
	c.Outputs = nil
	c.hasOutputs = false
	c.ExecutionCount = nil
	c.hasExecution = false
}

// InsertCell inserts a new cell at index (0..len); an index equal to the number
// of cells appends.
func InsertCell(file string, index int, cellType, source string) (*CellView, error) {
	n, err := Open(file)
	if err != nil {
		return nil, err
	}
	c, err := n.insert(index, cellType, source)
	if err != nil {
		return nil, err
	}
	if err := n.Save(); err != nil {
		return nil, err
	}
	view := c.view(index)
	return &view, nil
}

// UpdateCell changes the type and/or source of a cell referenced by index or
// id. A nil field is left unchanged.
func UpdateCell(file, ref string, cellType, source *string) (*CellView, error) {
	n, err := Open(file)
	if err != nil {
		return nil, err
	}
	index, err := n.resolve(ref)
	if err != nil {
		return nil, err
	}
	if cellType == nil && source == nil {
		return nil, fmt.Errorf("update requires source and/or cell_type")
	}
	c := n.cells[index]
	if cellType != nil {
		typ, err := validCellType(*cellType)
		if err != nil {
			return nil, err
		}
		c.setType(typ)
	}
	if source != nil {
		c.Source = sourceLines(*source)
	}
	if err := n.Save(); err != nil {
		return nil, err
	}
	view := c.view(index)
	return &view, nil
}

// DeleteCell removes a cell referenced by index or id.
func DeleteCell(file, ref string) error {
	n, err := Open(file)
	if err != nil {
		return err
	}
	index, err := n.resolve(ref)
	if err != nil {
		return err
	}
	n.cells = append(n.cells[:index], n.cells[index+1:]...)
	return n.Save()
}

// MoveCell moves the cell referenced by ref to toIndex in the resulting order.
func MoveCell(file, ref string, toIndex int) (*CellView, error) {
	n, err := Open(file)
	if err != nil {
		return nil, err
	}
	from, err := n.resolve(ref)
	if err != nil {
		return nil, err
	}
	if toIndex < 0 || toIndex >= len(n.cells) {
		return nil, fmt.Errorf("destination index out of range: %d (allowed 0..%d)", toIndex, len(n.cells)-1)
	}
	if from != toIndex {
		c := n.cells[from]
		n.cells = append(n.cells[:from], n.cells[from+1:]...)
		n.cells = append(n.cells, nil)
		copy(n.cells[toIndex+1:], n.cells[toIndex:])
		n.cells[toIndex] = c
		if err := n.Save(); err != nil {
			return nil, err
		}
	}
	view := n.cells[toIndex].view(toIndex)
	return &view, nil
}

// ClearOutputs removes stored outputs and execution counts from all code cells
// and reports how many cells changed.
func ClearOutputs(file string) (int, error) {
	n, err := Open(file)
	if err != nil {
		return 0, err
	}
	cleared := 0
	for _, c := range n.cells {
		if c.CellType != "code" {
			continue
		}
		if !c.hasOutputs && c.ExecutionCount == nil {
			continue
		}
		if outputsEmpty(c.Outputs) && c.ExecutionCount == nil {
			continue
		}
		c.Outputs = json.RawMessage(`[]`)
		c.hasOutputs = true
		c.ExecutionCount = nil
		c.hasExecution = true
		cleared++
	}
	if cleared > 0 {
		if err := n.Save(); err != nil {
			return 0, err
		}
	}
	return cleared, nil
}

func outputsEmpty(raw json.RawMessage) bool {
	var outputs []json.RawMessage
	if err := json.Unmarshal(raw, &outputs); err != nil {
		return false
	}
	return len(outputs) == 0
}

// ExecuteCell is intentionally unsupported: the repository has no Jupyter
// kernel backend, and this package will not guess a shell command to emulate
// one.
func ExecuteCell(file, ref string) (*CellView, error) {
	return nil, ErrExecuteUnsupported
}
