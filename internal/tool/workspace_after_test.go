package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestAfterWriteOpFiresOnWrite checks the after hook sees the new content on a
// create and on an overwrite.
func TestAfterWriteOpFiresOnWrite(t *testing.T) {
	dir := t.TempDir()
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	type event struct {
		path      string
		exists    bool
		data      string
		operation string
	}
	var events []event
	ws.SetAfterWriteOp(func(rel string, exists bool, data []byte, operation string) {
		events = append(events, event{path: rel, exists: exists, data: string(data), operation: operation})
	})
	if _, err := (WriteTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"a.txt","content":"one"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := (WriteTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"a.txt","content":"two"}`)); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	if events[0].path != "a.txt" || !events[0].exists || events[0].data != "one" || events[0].operation != "write" {
		t.Fatalf("first event = %+v", events[0])
	}
	if events[1].data != "two" || events[1].operation != "write" {
		t.Fatalf("second event = %+v", events[1])
	}
}

// TestAfterWriteOpFiresOnEditAndDelete checks the edit hook carries the edited
// content and the delete from a move reports the source as gone.
func TestAfterWriteOpFiresOnEditAndDelete(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "hello world\n")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	var events []struct {
		path      string
		exists    bool
		data      string
		operation string
	}
	ws.SetAfterWriteOp(func(rel string, exists bool, data []byte, operation string) {
		events = append(events, struct {
			path      string
			exists    bool
			data      string
			operation string
		}{rel, exists, string(data), operation})
	})
	if _, err := (EditTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"a.txt","old":"hello world","new":"goodbye"}`)); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].data != "goodbye\n" || events[0].operation != "edit" {
		t.Fatalf("edit events = %+v", events)
	}

	events = nil
	if _, err := (MoveTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"b.txt"}`)); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("move events = %+v", events)
	}
	byPath := map[string]struct {
		path      string
		exists    bool
		data      string
		operation string
	}{}
	for _, e := range events {
		byPath[e.path] = e
	}
	if dst := byPath["b.txt"]; !dst.exists || dst.data != "goodbye\n" || dst.operation != "write" {
		t.Fatalf("move destination = %+v", dst)
	}
	if src := byPath["a.txt"]; src.exists || src.operation != "delete" {
		t.Fatalf("move source = %+v", src)
	}
}

// TestAfterWriteOpOnlySetIsHonored ensures the after hook fires even when no
// before hook is registered.
func TestAfterWriteOpOnlySetIsHonored(t *testing.T) {
	dir := t.TempDir()
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	ws.SetAfterWriteOp(func(rel string, exists bool, data []byte, operation string) {
		called = exists && string(data) == "x"
	})
	if _, err := (WriteTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"c.txt","content":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("after hook with no before hook did not fire")
	}
	if _, err := os.Stat(filepath.Join(dir, "c.txt")); err != nil {
		t.Fatal(err)
	}
}
