package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/notebook"
)

const notebookFixture = `{
  "cells": [
    {"cell_type":"markdown","id":"m1","metadata":{},"source":"# Title"},
    {"cell_type":"code","execution_count":7,"id":"c1","metadata":{},"outputs":[{"output_type":"stream","name":"stdout","text":["hi\n"]}],"source":["print('hi')\n"]}
  ],
  "metadata": {},
  "nbformat": 4,
  "nbformat_minor": 5
}`

func newNotebookWorkspace(t *testing.T) (*Workspace, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.ipynb")
	if err := os.WriteFile(path, []byte(notebookFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	return ws, path
}

func runNotebookTool(t *testing.T, ws *Workspace, args string) (Result, error) {
	t.Helper()
	return NotebookTool{ws}.Run(context.Background(), json.RawMessage(args))
}

func TestNotebookToolIsRegistered(t *testing.T) {
	ws, _ := newNotebookWorkspace(t)
	if _, ok := DefaultRegistry(ws).Get("notebook"); !ok {
		t.Fatal("notebook tool is not registered")
	}
}

func TestNotebookToolListAndGet(t *testing.T) {
	ws, _ := newNotebookWorkspace(t)
	res, err := runNotebookTool(t, ws, `{"action":"list","path":"demo.ipynb"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"0 markdown id=m1", "1 code id=c1 exec=7", "# Title", "print('hi')"} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("list output missing %q:\n%s", want, res.Output)
		}
	}
	res, err = runNotebookTool(t, ws, `{"action":"get","path":"demo.ipynb","options":{"id":"c1"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, `"source": "print('hi')\n"`) {
		t.Fatalf("get output = %s", res.Output)
	}
}

func TestNotebookToolMutations(t *testing.T) {
	ws, path := newNotebookWorkspace(t)
	res, err := runNotebookTool(t, ws, `{"action":"insert","path":"demo.ipynb","options":{"index":1,"cell_type":"raw","source":"note"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "inserted raw cell at index 1") {
		t.Fatalf("insert output = %s", res.Output)
	}
	cells, err := notebook.List(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 3 || cells[1].CellType != "raw" || cells[1].Source != "note" {
		t.Fatalf("unexpected cells: %+v", cells)
	}
	id := cells[1].ID

	res, err = runNotebookTool(t, ws, `{"action":"update","path":"demo.ipynb","options":{"id":"`+id+`","source":"changed"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "updated cell at index 1") {
		t.Fatalf("update output = %s", res.Output)
	}
	cell, err := notebook.GetCell(path, id)
	if err != nil {
		t.Fatal(err)
	}
	if cell.Source != "changed" {
		t.Fatalf("source = %q", cell.Source)
	}

	res, err = runNotebookTool(t, ws, `{"action":"move","path":"demo.ipynb","options":{"id":"`+id+`","to_index":2}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "moved cell") {
		t.Fatalf("move output = %s", res.Output)
	}
	cells, err = notebook.List(path)
	if err != nil {
		t.Fatal(err)
	}
	if cells[2].ID != id {
		t.Fatalf("cell did not move: %+v", cells)
	}

	res, err = runNotebookTool(t, ws, `{"action":"clear_outputs","path":"demo.ipynb"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "cleared outputs from 1 code cell") {
		t.Fatalf("clear output = %s", res.Output)
	}

	res, err = runNotebookTool(t, ws, `{"action":"delete","path":"demo.ipynb","options":{"index":2}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "deleted cell 2") {
		t.Fatalf("delete output = %s", res.Output)
	}
	cells, err = notebook.List(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 2 {
		t.Fatalf("cells = %d, want 2", len(cells))
	}
}

func TestNotebookToolBoundariesAndOptions(t *testing.T) {
	ws, _ := newNotebookWorkspace(t)
	cases := []string{
		`{"action":"get","path":"demo.ipynb","options":{"index":99}}`,
		`{"action":"get","path":"demo.ipynb","options":{"id":"missing"}}`,
		`{"action":"get","path":"demo.ipynb"}`,
		`{"action":"insert","path":"demo.ipynb","options":{"index":9,"cell_type":"code","source":"x"}}`,
		`{"action":"insert","path":"demo.ipynb","options":{"cell_type":"code","source":"x"}}`,
		`{"action":"insert","path":"demo.ipynb","options":{"index":0,"source":"x"}}`,
		`{"action":"update","path":"demo.ipynb","options":{"index":0}}`,
		`{"action":"update","path":"demo.ipynb","options":{"index":0,"cell_type":"nope"}}`,
		`{"action":"delete","path":"demo.ipynb","options":{"index":99}}`,
		`{"action":"move","path":"demo.ipynb","options":{"index":0}}`,
		`{"action":"move","path":"demo.ipynb","options":{"index":0,"to_index":9}}`,
		`{"action":"nope","path":"demo.ipynb"}`,
		`{"action":"list","path":"../escape.ipynb"}`,
	}
	for _, args := range cases {
		if _, err := runNotebookTool(t, ws, args); err == nil {
			t.Fatalf("%s succeeded, want an error", args)
		}
	}
}

func TestNotebookToolRespectsDenyPaths(t *testing.T) {
	ws, _ := newNotebookWorkspace(t)
	ws.SetDenyPaths([]string{"demo.ipynb"})
	if _, err := runNotebookTool(t, ws, `{"action":"list","path":"demo.ipynb"}`); err == nil {
		t.Fatal("denied notebook was listed")
	}
}
