package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestReviewTool(t *testing.T) {
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	res, err := (ReviewTool{WS: ws}).Run(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("list empty: %v", err)
	}
	if res.Output != "no comments" {
		t.Fatalf("empty list = %q", res.Output)
	}

	add, err := (ReviewTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"add","path":"a.go","line":3,"text":"nit: rename"}`))
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if !strings.Contains(add.Output, "#1") || !strings.Contains(add.Output, "a.go:3") {
		t.Fatalf("add output = %q", add.Output)
	}
	if _, err := (ReviewTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"add","path":"a.go","text":"file note"}`)); err != nil {
		t.Fatal(err)
	}

	list, err := (ReviewTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"list","path":"a.go"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"#1 a.go:3: nit: rename", "#2 a.go:0: file note"} {
		if !strings.Contains(list.Output, want) {
			t.Fatalf("list = %q, want %q", list.Output, want)
		}
	}

	if _, err := (ReviewTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"add","path":"","text":"x"}`)); err == nil {
		t.Fatalf("add without path: err = nil, want error")
	}
	if _, err := (ReviewTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"bogus"}`)); err == nil {
		t.Fatalf("unknown action: err = nil, want error")
	}
}
