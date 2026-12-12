package tool

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/checkpoint"
)

func TestPlanWriteCreatesMarkdown(t *testing.T) {
	ws := mustWS(t)
	ctx := context.Background()
	r, err := (PlanWriteTool{WS: ws}).Run(ctx, mustJSON(t, map[string]string{
		"path": "docs/plan.md", "content": "# Plan\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Output, "plan mode allows only .md and .markdown files") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, filepath.Join(ws.Root, "docs", "plan.md")); got != "# Plan\n" {
		t.Fatalf("content = %q", got)
	}
	if _, err := (PlanWriteTool{WS: ws}).Run(ctx, mustJSON(t, map[string]string{
		"path": "notes.markdown", "content": "memo\n",
	})); err != nil {
		t.Fatal(err)
	}
}

func TestPlanWriteRejectsNonMarkdown(t *testing.T) {
	ws := mustWS(t)
	_, err := (PlanWriteTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{
		"path": "main.go", "content": "package main\n",
	}))
	if err == nil || !strings.Contains(err.Error(), "only .md and .markdown files") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(ws.Root, "main.go")); !os.IsNotExist(statErr) {
		t.Fatalf("main.go should not exist: %v", statErr)
	}
}

func TestPlanWriteRejectsEscapes(t *testing.T) {
	ws := mustWS(t)
	for _, path := range []string{"../evil.md", "docs/../../evil.md"} {
		_, err := (PlanWriteTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{
			"path": path, "content": "x",
		}))
		if err == nil || !strings.Contains(err.Error(), "escapes the workspace") {
			t.Fatalf("%s: err = %v", path, err)
		}
	}
	abs := filepath.Join(ws.Root, "abs.md")
	_, err := (PlanWriteTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{
		"path": abs, "content": "x",
	}))
	if err == nil || !strings.Contains(err.Error(), "relative to the workspace") {
		t.Fatalf("absolute path: err = %v", err)
	}
}

func TestPlanWriteSizeLimit(t *testing.T) {
	ws := mustWS(t)
	_, err := (PlanWriteTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{
		"path": "big.md", "content": strings.Repeat("a", planWriteMaxBytes+1),
	}))
	if err == nil || !strings.Contains(err.Error(), "over the") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(ws.Root, "big.md")); !os.IsNotExist(statErr) {
		t.Fatalf("big.md should not exist: %v", statErr)
	}

	if _, err := (PlanWriteTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{
		"path": "grow.md", "content": strings.Repeat("a", planWriteMaxBytes-10),
	})); err != nil {
		t.Fatal(err)
	}
	_, err = (PlanWriteTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{
		"path": "grow.md", "mode": "append", "content": strings.Repeat("b", 11),
	}))
	if err == nil || !strings.Contains(err.Error(), "over the") {
		t.Fatalf("append err = %v", err)
	}
}

func TestPlanWriteCreateAppendOverwrite(t *testing.T) {
	ws := mustWS(t)
	ctx := context.Background()
	write := func(args map[string]string) (Result, error) {
		return (PlanWriteTool{WS: ws}).Run(ctx, mustJSON(t, args))
	}
	if _, err := write(map[string]string{"path": "notes.md", "content": "one\n"}); err != nil {
		t.Fatal(err)
	}
	if _, err := write(map[string]string{"path": "notes.md", "content": "two\n"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate create err = %v", err)
	}
	if _, err := write(map[string]string{"path": "notes.md", "mode": "append", "content": "two\n"}); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(ws.Root, "notes.md")); got != "one\ntwo\n" {
		t.Fatalf("append content = %q", got)
	}
	if _, err := write(map[string]string{"path": "notes.md", "mode": "overwrite", "content": "three\n"}); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(ws.Root, "notes.md")); got != "three\n" {
		t.Fatalf("overwrite content = %q", got)
	}
	if _, err := write(map[string]string{"path": "notes.md", "mode": "bogus", "content": "x"}); err == nil {
		t.Fatal("unknown mode should fail")
	}
}

func TestPlanWriteUndoRestoresCheckpoint(t *testing.T) {
	ws := mustWS(t)
	ctx := context.Background()
	var entries []checkpoint.Entry
	ws.SetBeforeWrite(func(rel string, existed bool, old []byte) {
		entries = append(entries, checkpoint.Entry{Path: rel, Existed: existed, Content: old})
	})
	target := filepath.Join(ws.Root, "notes.md")
	if err := os.WriteFile(target, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (PlanWriteTool{WS: ws}).Run(ctx, mustJSON(t, map[string]string{
		"path": "notes.md", "mode": "overwrite", "content": "new\n",
	})); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, target); got != "new\n" {
		t.Fatalf("after write = %q", got)
	}
	if len(entries) != 1 || !entries[0].Existed || string(entries[0].Content) != "old\n" {
		t.Fatalf("checkpoint entries = %+v", entries)
	}
	restored, deleted, err := checkpoint.Revert(ws.Root, entries)
	if err != nil || restored != 1 || deleted != 0 {
		t.Fatalf("revert = %d/%d, err = %v", restored, deleted, err)
	}
	if got := readTestFile(t, target); got != "old\n" {
		t.Fatalf("after undo = %q", got)
	}

	created := mustWS(t)
	var createdEntries []checkpoint.Entry
	created.SetBeforeWrite(func(rel string, existed bool, old []byte) {
		createdEntries = append(createdEntries, checkpoint.Entry{Path: rel, Existed: existed, Content: old})
	})
	if _, err := (PlanWriteTool{WS: created}).Run(ctx, mustJSON(t, map[string]string{
		"path": "new.md", "content": "fresh\n",
	})); err != nil {
		t.Fatal(err)
	}
	restored, deleted, err = checkpoint.Revert(created.Root, createdEntries)
	if err != nil || restored != 0 || deleted != 1 {
		t.Fatalf("create revert = %d/%d, err = %v", restored, deleted, err)
	}
	if _, statErr := os.Stat(filepath.Join(created.Root, "new.md")); !os.IsNotExist(statErr) {
		t.Fatalf("new.md should be removed by undo: %v", statErr)
	}
}

func TestPlanRegistryAddsMarkdownWriter(t *testing.T) {
	ws := mustWS(t)
	plan := PlanRegistry(ws)
	got, ok := plan.Get("plan_write")
	if !ok {
		t.Fatalf("plan_write missing from %v", plan.Names())
	}
	tracker, ok := got.(interface{ TracksSideEffects() bool })
	if !ok || !tracker.TracksSideEffects() {
		t.Fatal("plan_write must track its side effect for the run ledger")
	}
	if _, ok := plan.Get("write"); ok {
		t.Fatalf("plan registry must not expose write: %v", plan.Names())
	}
	if _, ok := ReadOnlyRegistry(ws).Get("plan_write"); ok {
		t.Fatal("ask/architect read-only registry must not expose plan_write")
	}
}
