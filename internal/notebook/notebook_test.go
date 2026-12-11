package notebook

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const fixture = `{
  "cells": [
    {
      "cell_type": "markdown",
      "id": "m1",
      "metadata": {"tags": ["intro"]},
      "source": "# Title\n\nHello",
      "custom_cell": {"a": 1}
    },
    {
      "cell_type": "code",
      "execution_count": 2,
      "id": "c1",
      "metadata": {},
      "outputs": [{"output_type": "stream", "name": "stdout", "text": ["hi\n"]}],
      "source": ["print('hi')\n"],
      "extra": "keep"
    }
  ],
  "metadata": {"kernelspec": {"name": "python3"}},
  "nbformat": 4,
  "nbformat_minor": 5,
  "custom_top": {"nested": true}
}`

func writeNotebook(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.ipynb")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readJSONFile(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("saved notebook is not valid JSON: %v\n%s", err, data)
	}
	return fields
}

func assertJSONEqual(t *testing.T, got json.RawMessage, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("decode got: %v", err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("decode want: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("JSON mismatch:\n got: %s\nwant: %s", got, want)
	}
}

func TestRoundTripPreservesUnknownFieldsAndNormalizesSource(t *testing.T) {
	path := writeNotebook(t, fixture)
	n, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cells := n.list()
	if len(cells) != 2 {
		t.Fatalf("cells = %d, want 2", len(cells))
	}
	if cells[0].Source != "# Title\n\nHello" {
		t.Fatalf("markdown source = %q", cells[0].Source)
	}
	if cells[1].Source != "print('hi')\n" {
		t.Fatalf("code source = %q", cells[1].Source)
	}
	if err := n.Save(); err != nil {
		t.Fatal(err)
	}

	fields := readJSONFile(t, path)
	assertJSONEqual(t, fields["custom_top"], `{"nested":true}`)
	assertJSONEqual(t, fields["metadata"], `{"kernelspec":{"name":"python3"}}`)
	assertJSONEqual(t, fields["nbformat"], `4`)
	assertJSONEqual(t, fields["nbformat_minor"], `5`)

	var savedCells []map[string]json.RawMessage
	if err := json.Unmarshal(fields["cells"], &savedCells); err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, savedCells[0]["custom_cell"], `{"a":1}`)
	assertJSONEqual(t, savedCells[0]["metadata"], `{"tags":["intro"]}`)
	assertJSONEqual(t, savedCells[1]["extra"], `"keep"`)
	assertJSONEqual(t, savedCells[1]["execution_count"], `2`)

	var source []string
	if err := json.Unmarshal(savedCells[0]["source"], &source); err != nil {
		t.Fatalf("source was not saved as an array: %v (%s)", err, savedCells[0]["source"])
	}
	if got := strings.Join(source, ""); got != "# Title\n\nHello" {
		t.Fatalf("joined source = %q", got)
	}
	var text string
	if err := json.Unmarshal(savedCells[0]["source"], &text); err == nil {
		t.Fatal("source is still a string; want an array")
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}
}

func TestSourceStringAndArrayReadTheSame(t *testing.T) {
	stringPath := writeNotebook(t, `{"nbformat":4,"cells":[{"cell_type":"markdown","metadata":{},"source":"a\nb"}]}`)
	arrayPath := writeNotebook(t, `{"nbformat":4,"cells":[{"cell_type":"markdown","metadata":{},"source":["a\n","b"]}]}`)
	a, err := GetCell(stringPath, "0")
	if err != nil {
		t.Fatal(err)
	}
	b, err := GetCell(arrayPath, "0")
	if err != nil {
		t.Fatal(err)
	}
	if a.Source != "a\nb" || b.Source != "a\nb" {
		t.Fatalf("sources differ: %q vs %q", a.Source, b.Source)
	}
}

func TestGetCellByIndexAndID(t *testing.T) {
	path := writeNotebook(t, fixture)
	byIndex, err := GetCell(path, "1")
	if err != nil {
		t.Fatal(err)
	}
	if byIndex.ID != "c1" || byIndex.CellType != "code" || byIndex.Source != "print('hi')\n" {
		t.Fatalf("unexpected cell: %+v", byIndex)
	}
	if byIndex.ExecutionCount == nil || *byIndex.ExecutionCount != 2 {
		t.Fatalf("execution count = %v", byIndex.ExecutionCount)
	}
	byID, err := GetCell(path, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if byID.Index != 0 || byID.CellType != "markdown" {
		t.Fatalf("unexpected cell: %+v", byID)
	}
}

func TestCellReferenceAndTypeBoundaries(t *testing.T) {
	path := writeNotebook(t, fixture)
	for _, ref := range []string{"-1", "2", "missing", ""} {
		if _, err := GetCell(path, ref); err == nil {
			t.Fatalf("GetCell(%q) succeeded, want an error", ref)
		}
	}
	if _, err := InsertCell(path, -1, "code", "x"); err == nil {
		t.Fatal("negative insert index succeeded")
	}
	if _, err := InsertCell(path, 3, "code", "x"); err == nil {
		t.Fatal("insert past the end succeeded")
	}
	if _, err := InsertCell(path, 0, "notebook", "x"); err == nil {
		t.Fatal("unsupported cell type succeeded")
	}
}

func TestInsertCellAppendsAtLen(t *testing.T) {
	path := writeNotebook(t, fixture)
	cell, err := InsertCell(path, 1, "code", "print(1)")
	if err != nil {
		t.Fatal(err)
	}
	if cell.Index != 1 || cell.CellType != "code" || cell.Source != "print(1)" || cell.ID == "" {
		t.Fatalf("unexpected inserted cell: %+v", cell)
	}
	appended, err := InsertCell(path, 3, "raw", "note")
	if err != nil {
		t.Fatal(err)
	}
	if appended.Index != 3 {
		t.Fatalf("appended index = %d", appended.Index)
	}
	cells, err := List(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 4 {
		t.Fatalf("cells = %d, want 4", len(cells))
	}
	ids := map[string]bool{}
	for _, c := range cells {
		if c.ID == "" {
			t.Fatal("cell without id after insert")
		}
		if ids[c.ID] {
			t.Fatalf("duplicate id %q", c.ID)
		}
		ids[c.ID] = true
	}
	if cells[1].Source != "print(1)" || cells[3].Source != "note" {
		t.Fatalf("unexpected order: %+v", cells)
	}
}

func TestUpdateCellChangesSourceAndType(t *testing.T) {
	path := writeNotebook(t, fixture)
	source := "changed"
	cell, err := UpdateCell(path, "m1", nil, &source)
	if err != nil {
		t.Fatal(err)
	}
	if cell.Source != "changed" || cell.CellType != "markdown" {
		t.Fatalf("unexpected cell: %+v", cell)
	}

	markdown := "markdown"
	if _, err := UpdateCell(path, "c1", &markdown, nil); err != nil {
		t.Fatal(err)
	}
	fields := readJSONFile(t, path)
	var cells []map[string]json.RawMessage
	if err := json.Unmarshal(fields["cells"], &cells); err != nil {
		t.Fatal(err)
	}
	if _, ok := cells[1]["outputs"]; ok {
		t.Fatal("outputs remain after converting code to markdown")
	}
	if _, ok := cells[1]["execution_count"]; ok {
		t.Fatal("execution_count remains after converting code to markdown")
	}

	code := "code"
	if _, err := UpdateCell(path, "c1", &code, nil); err != nil {
		t.Fatal(err)
	}
	fields = readJSONFile(t, path)
	cells = nil
	if err := json.Unmarshal(fields["cells"], &cells); err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, cells[1]["outputs"], `[]`)
	assertJSONEqual(t, cells[1]["execution_count"], `null`)

	if _, err := UpdateCell(path, "missing", &code, nil); err == nil {
		t.Fatal("update with unknown id succeeded")
	}
	if _, err := UpdateCell(path, "0", nil, nil); err == nil {
		t.Fatal("update without fields succeeded")
	}
	bad := "notebook"
	if _, err := UpdateCell(path, "0", &bad, nil); err == nil {
		t.Fatal("update with bad cell type succeeded")
	}
}

func TestResolvePrefersNumericCellIDToIndex(t *testing.T) {
	n, err := parse([]byte(`{"cells":[{"cell_type":"markdown","id":"983155468401","metadata":{},"source":"before"}],"metadata":{},"nbformat":4,"nbformat_minor":5}`))
	if err != nil {
		t.Fatal(err)
	}
	index, err := n.resolve("983155468401")
	if err != nil {
		t.Fatal(err)
	}
	if index != 0 {
		t.Fatalf("resolved index = %d, want 0", index)
	}
}

func TestDeleteCell(t *testing.T) {
	path := writeNotebook(t, fixture)
	if err := DeleteCell(path, "m1"); err != nil {
		t.Fatal(err)
	}
	cells, err := List(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 1 || cells[0].ID != "c1" {
		t.Fatalf("unexpected cells after delete: %+v", cells)
	}
	if err := DeleteCell(path, "0"); err != nil {
		t.Fatal(err)
	}
	cells, err = List(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 0 {
		t.Fatalf("cells = %d, want 0", len(cells))
	}
	if err := DeleteCell(path, "missing"); err == nil {
		t.Fatal("delete with unknown id succeeded")
	}
	if err := DeleteCell(path, "0"); err == nil {
		t.Fatal("delete from an empty notebook succeeded")
	}
}

func TestMoveCell(t *testing.T) {
	path := writeNotebook(t, fixture)
	if _, err := MoveCell(path, "m1", 1); err != nil {
		t.Fatal(err)
	}
	cells, err := List(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 2 || cells[0].ID != "c1" || cells[1].ID != "m1" {
		t.Fatalf("unexpected order: %+v", cells)
	}
	if _, err := MoveCell(path, "m1", 0); err != nil {
		t.Fatal(err)
	}
	cells, err = List(path)
	if err != nil {
		t.Fatal(err)
	}
	if cells[0].ID != "m1" || cells[1].ID != "c1" {
		t.Fatalf("unexpected order: %+v", cells)
	}
	if _, err := MoveCell(path, "m1", -1); err == nil {
		t.Fatal("negative destination succeeded")
	}
	if _, err := MoveCell(path, "m1", 2); err == nil {
		t.Fatal("destination past the end succeeded")
	}
	if _, err := MoveCell(path, "missing", 0); err == nil {
		t.Fatal("move with unknown id succeeded")
	}
}

func TestClearOutputs(t *testing.T) {
	path := writeNotebook(t, fixture)
	cleared, err := ClearOutputs(path)
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 1 {
		t.Fatalf("cleared = %d, want 1", cleared)
	}
	fields := readJSONFile(t, path)
	var cells []map[string]json.RawMessage
	if err := json.Unmarshal(fields["cells"], &cells); err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, cells[1]["outputs"], `[]`)
	assertJSONEqual(t, cells[1]["execution_count"], `null`)
	assertJSONEqual(t, cells[0]["metadata"], `{"tags":["intro"]}`)
	again, err := ClearOutputs(path)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Fatalf("second clear = %d, want 0", again)
	}
}

func TestConcurrentModificationIsRejected(t *testing.T) {
	path := writeNotebook(t, fixture)
	n, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(fixture+"\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := n.Save(); !errors.Is(err, ErrConflict) {
		t.Fatalf("Save error = %v, want ErrConflict", err)
	}
}

func TestBrokenNotebooksAreRejected(t *testing.T) {
	cases := map[string]string{
		"invalid json":     `{"nbformat":4,"cells":[`,
		"wrong nbformat":   `{"nbformat":3,"cells":[]}`,
		"missing nbformat": `{"cells":[]}`,
		"missing cells":    `{"nbformat":4}`,
		"cells not array":  `{"nbformat":4,"cells":{}}`,
		"cell not object":  `{"nbformat":4,"cells":[[]]}`,
		"missing type":     `{"nbformat":4,"cells":[{"metadata":{},"source":[]}]}`,
		"bad source":       `{"nbformat":4,"cells":[{"cell_type":"raw","source":5}]}`,
		"bad exec count":   `{"nbformat":4,"cells":[{"cell_type":"code","source":[],"execution_count":"x"}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeNotebook(t, body)
			if _, err := Open(path); err == nil {
				t.Fatal("Open succeeded, want an error")
			}
		})
	}
}

func TestExecuteCellIsExplicitlyUnsupported(t *testing.T) {
	if _, err := ExecuteCell("whatever.ipynb", "0"); !errors.Is(err, ErrExecuteUnsupported) {
		t.Fatalf("ExecuteCell error = %v, want ErrExecuteUnsupported", err)
	}
}
