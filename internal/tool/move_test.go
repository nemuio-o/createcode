package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMoveToolFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "hello")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"sub/b.txt"}`))
	if err != nil {
		t.Fatalf("move: %v", err)
	}
	if res.Output == "" {
		t.Fatalf("empty output")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("source still exists: %v", err)
	}
	if got := readFile(t, dir, filepath.Join("sub", "b.txt")); got != "hello" {
		t.Fatalf("moved content = %q", got)
	}
}

func TestMoveToolCheckpointsSourceAndDestination(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "hello")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	type event struct {
		path      string
		existed   bool
		operation string
	}
	var events []event
	ws.SetBeforeWriteOp(func(rel string, existed bool, old []byte, operation string) {
		events = append(events, event{path: rel, existed: existed, operation: operation})
	})
	if _, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"sub/b.txt"}`)); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	byPath := map[string]event{}
	for _, e := range events {
		byPath[e.path] = e
	}
	if e := byPath["a.txt"]; !e.existed || e.operation != "delete" {
		t.Fatalf("source event = %+v", e)
	}
	if e := byPath["sub/b.txt"]; e.existed || e.operation != "write" {
		t.Fatalf("destination event = %+v", e)
	}
}

func TestMoveToolDirAndSelfNesting(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src", "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("src", "inner", "x.txt"), "x")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"src","to":"src/nested"}`)); err == nil {
		t.Fatalf("move dir into itself: err = nil, want error")
	}
	if _, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"src","to":"dst"}`)); err != nil {
		t.Fatalf("move dir: %v", err)
	}
	if got := readFile(t, dir, filepath.Join("dst", "inner", "x.txt")); got != "x" {
		t.Fatalf("moved dir content = %q", got)
	}
}

func TestMoveToolOverwrite(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "A")
	writeFile(t, dir, "b.txt", "B")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"b.txt"}`)); err == nil {
		t.Fatalf("overwrite without flag: err = nil, want error")
	}
	if _, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"b.txt","overwrite":true}`)); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if got := readFile(t, dir, "b.txt"); got != "A" {
		t.Fatalf("overwritten content = %q", got)
	}
}

func TestMoveToolErrors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "A")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []string{
		`{"from":"missing.txt","to":"b.txt"}`,
		`{"from":"a.txt","to":"../escape.txt"}`,
		`{"from":"a.txt","to":"a.txt"}`,
	}
	for _, c := range cases {
		if _, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(c)); err == nil {
			t.Fatalf("move %s: err = nil, want error", c)
		}
	}
	ws.SetDenyPaths([]string{"secret/**"})
	if err := os.MkdirAll(filepath.Join(dir, "secret"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("secret", "s.txt"), "s")
	if _, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"secret/s.txt","to":"out.txt"}`)); err == nil {
		t.Fatalf("moving a denied path: err = nil, want error")
	}
}
