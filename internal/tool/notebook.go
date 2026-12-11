package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/notebook"
)

// NotebookTool lists and edits Jupyter notebook cells inside the workspace.
type NotebookTool struct{ WS *Workspace }

func (NotebookTool) Name() string { return "notebook" }
func (NotebookTool) Description() string {
	return "Inspect or edit a Jupyter notebook (.ipynb, nbformat 4). Actions: list, get, insert, update, delete, move, clear_outputs. Cell execution is not supported."
}
func (NotebookTool) RequiresApproval() bool { return true }
func (NotebookTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["list","get","insert","update","delete","move","clear_outputs"]},"path":{"type":"string"},"options":{"type":"object","properties":{"index":{"type":"integer"},"id":{"type":"string"},"cell_type":{"type":"string"},"source":{"type":"string"},"to_index":{"type":"integer"}}}},"required":["action","path"]}`)
}

type notebookOptions struct {
	Index    *int    `json:"index"`
	ID       string  `json:"id"`
	CellType string  `json:"cell_type"`
	Source   *string `json:"source"`
	ToIndex  *int    `json:"to_index"`
}

func (o notebookOptions) ref() (string, error) {
	if o.Index != nil {
		return strconv.Itoa(*o.Index), nil
	}
	if strings.TrimSpace(o.ID) != "" {
		return o.ID, nil
	}
	return "", fmt.Errorf("options.index or options.id is required")
}

func (t NotebookTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Action  string          `json:"action"`
		Path    string          `json:"path"`
		Options notebookOptions `json:"options"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	abs, err := t.WS.Resolve(a.Path)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(abs); err != nil {
		return Result{}, err
	}
	existingNB, _ := os.ReadFile(abs)
	action := strings.ToLower(strings.TrimSpace(a.Action))
	switch action {
	case "list":
		infos, err := notebook.List(abs)
		if err != nil {
			return Result{}, err
		}
		t.noteRead(abs)
		return Result{Title: a.Path, Output: formatCellList(infos)}, nil
	case "get":
		ref, err := a.Options.ref()
		if err != nil {
			return Result{}, err
		}
		cell, err := notebook.GetCell(abs, ref)
		if err != nil {
			return Result{}, err
		}
		t.noteRead(abs)
		out, err := json.MarshalIndent(cell, "", "  ")
		if err != nil {
			return Result{}, err
		}
		return Result{Title: a.Path, Output: string(out)}, nil
	case "insert":
		if a.Options.Index == nil {
			return Result{}, fmt.Errorf("options.index is required for insert")
		}
		source := ""
		if a.Options.Source != nil {
			source = *a.Options.Source
		}
		if strings.TrimSpace(a.Options.CellType) == "" {
			return Result{}, fmt.Errorf("options.cell_type is required for insert")
		}
		if err := checkNoNewSecret(a.Path, existingNB, []byte(source)); err != nil {
			return Result{}, err
		}
		if err := t.beforeMutation(abs); err != nil {
			return Result{}, err
		}
		cell, err := notebook.InsertCell(abs, *a.Options.Index, a.Options.CellType, source)
		if err != nil {
			return Result{}, err
		}
		t.noteWrite(abs)
		return Result{Title: a.Path, Output: fmt.Sprintf("inserted %s cell at index %d (id=%s)", cell.CellType, cell.Index, cell.ID)}, nil
	case "update":
		ref, err := a.Options.ref()
		if err != nil {
			return Result{}, err
		}
		var cellType *string
		if strings.TrimSpace(a.Options.CellType) != "" {
			cellType = &a.Options.CellType
		}
		if cellType == nil && a.Options.Source == nil {
			return Result{}, fmt.Errorf("options.source or options.cell_type is required for update")
		}
		if a.Options.Source != nil {
			if err := checkNoNewSecret(a.Path, existingNB, []byte(*a.Options.Source)); err != nil {
				return Result{}, err
			}
		}
		if err := t.beforeMutation(abs); err != nil {
			return Result{}, err
		}
		cell, err := notebook.UpdateCell(abs, ref, cellType, a.Options.Source)
		if err != nil {
			return Result{}, err
		}
		t.noteWrite(abs)
		return Result{Title: a.Path, Output: fmt.Sprintf("updated cell at index %d (id=%s)", cell.Index, cell.ID)}, nil
	case "delete":
		ref, err := a.Options.ref()
		if err != nil {
			return Result{}, err
		}
		if err := t.beforeMutation(abs); err != nil {
			return Result{}, err
		}
		if err := notebook.DeleteCell(abs, ref); err != nil {
			return Result{}, err
		}
		t.noteWrite(abs)
		return Result{Title: a.Path, Output: fmt.Sprintf("deleted cell %s", ref)}, nil
	case "move":
		ref, err := a.Options.ref()
		if err != nil {
			return Result{}, err
		}
		if a.Options.ToIndex == nil {
			return Result{}, fmt.Errorf("options.to_index is required for move")
		}
		if err := t.beforeMutation(abs); err != nil {
			return Result{}, err
		}
		cell, err := notebook.MoveCell(abs, ref, *a.Options.ToIndex)
		if err != nil {
			return Result{}, err
		}
		t.noteWrite(abs)
		return Result{Title: a.Path, Output: fmt.Sprintf("moved cell %s to index %d (id=%s)", ref, cell.Index, cell.ID)}, nil
	case "clear_outputs":
		if err := t.beforeMutation(abs); err != nil {
			return Result{}, err
		}
		cleared, err := notebook.ClearOutputs(abs)
		if err != nil {
			return Result{}, err
		}
		t.noteWrite(abs)
		return Result{Title: a.Path, Output: fmt.Sprintf("cleared outputs from %d code cell(s)", cleared)}, nil
	default:
		return Result{}, fmt.Errorf("unknown notebook action %q (want list, get, insert, update, delete, move, or clear_outputs)", a.Action)
	}
}

// beforeMutation applies the workspace conflict check and checkpoint hook.
func (t NotebookTool) beforeMutation(abs string) error {
	if err := t.WS.checkWrite(abs); err != nil {
		return err
	}
	t.WS.recordBeforeOp(abs, "edit")
	return nil
}

func (t NotebookTool) noteRead(abs string) {
	if data, err := os.ReadFile(abs); err == nil {
		t.WS.noteRead(abs, data)
	}
}

func (t NotebookTool) noteWrite(abs string) {
	if data, err := os.ReadFile(abs); err == nil {
		t.WS.noteWrite(abs, data)
	}
	t.WS.recordAfterOp(abs, "edit")
}

func formatCellList(cells []notebook.CellInfo) string {
	if len(cells) == 0 {
		return "(no cells)"
	}
	var b strings.Builder
	for _, cell := range cells {
		fmt.Fprintf(&b, "%d %s", cell.Index, cell.CellType)
		if cell.ID != "" {
			fmt.Fprintf(&b, " id=%s", cell.ID)
		}
		if cell.ExecutionCount != nil {
			fmt.Fprintf(&b, " exec=%d", *cell.ExecutionCount)
		}
		fmt.Fprintf(&b, ": %s\n", previewSource(cell.Source, 120))
	}
	return strings.TrimRight(b.String(), "\n")
}

func previewSource(source string, max int) string {
	source = strings.ReplaceAll(source, "\r\n", "\n")
	source = strings.ReplaceAll(source, "\n", `\n`)
	if len(source) > max {
		return source[:max] + "..."
	}
	return source
}
