package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/tool"
)

func TestObjectivePrompt(t *testing.T) {
	if got := objectivePrompt("", "do it"); got != "do it" {
		t.Fatalf("empty goal changed the prompt: %q", got)
	}
	got := objectivePrompt("fix the bug", "do it")
	if !strings.Contains(got, "Objective: fix the bug") || !strings.Contains(got, "do it") {
		t.Fatalf("objective prompt = %q", got)
	}
}

func TestContinuationPrompt(t *testing.T) {
	if p := continuationPrompt("ship it"); !strings.Contains(p, "ship it") {
		t.Fatalf("continuation prompt = %q", p)
	}
	if continuationPrompt("  ") == "" {
		t.Fatal("continuation prompt must not be empty")
	}
}

func TestRunTurnsStopsWhenDone(t *testing.T) {
	runs, checks := 0, 0
	run := func(context.Context, string) turnResult {
		runs++
		return turnResult{reply: "r", in: 1, out: 2}
	}
	done := func(context.Context) bool { checks++; return checks >= 2 }
	last, turns, in, out, reason, err := runTurns(context.Background(), 5, "p", "c", run, done)
	if err != nil || turns != 2 || reason != stopDone || last != "r" {
		t.Fatalf("last=%q turns=%d reason=%q err=%v", last, turns, reason, err)
	}
	if runs != 2 || in != 2 || out != 4 {
		t.Fatalf("runs=%d in=%d out=%d (usage must be summed once per turn)", runs, in, out)
	}
}

func TestRunTurnsMaxTurns(t *testing.T) {
	runs := 0
	run := func(context.Context, string) turnResult { runs++; return turnResult{} }
	_, turns, _, _, reason, err := runTurns(context.Background(), 3, "p", "c", run, func(context.Context) bool { return false })
	if err != nil || turns != 3 || runs != 3 || reason != stopMaxTurns {
		t.Fatalf("turns=%d runs=%d reason=%q err=%v", turns, runs, reason, err)
	}
}

func TestRunTurnsNoDoneIsSingleTurn(t *testing.T) {
	runs := 0
	run := func(context.Context, string) turnResult { runs++; return turnResult{} }
	_, turns, _, _, reason, err := runTurns(context.Background(), 10, "p", "c", run, nil)
	if err != nil || turns != 1 || runs != 1 || reason != stopDone {
		t.Fatalf("turns=%d runs=%d reason=%q err=%v", turns, runs, reason, err)
	}
}

func TestRunTurnsFloorsMaxTurns(t *testing.T) {
	runs := 0
	run := func(context.Context, string) turnResult { runs++; return turnResult{} }
	_, turns, _, _, reason, _ := runTurns(context.Background(), 0, "p", "c", run, func(context.Context) bool { return false })
	if turns != 1 || runs != 1 || reason != stopMaxTurns {
		t.Fatalf("turns=%d runs=%d reason=%q", turns, runs, reason)
	}
}

func TestRunTurnsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	run := func(context.Context, string) turnResult {
		cancel()
		return turnResult{err: context.Canceled}
	}
	_, _, _, _, reason, err := runTurns(ctx, 3, "p", "c", run, func(context.Context) bool { return false })
	if !errors.Is(err, context.Canceled) || reason != stopCancelled {
		t.Fatalf("reason=%q err=%v", reason, err)
	}
}

func TestRunTurnsError(t *testing.T) {
	sentinel := errors.New("boom")
	run := func(context.Context, string) turnResult { return turnResult{err: sentinel} }
	_, _, _, _, reason, err := runTurns(context.Background(), 3, "p", "c", run, nil)
	if !errors.Is(err, sentinel) || reason != stopError {
		t.Fatalf("reason=%q err=%v", reason, err)
	}
}

func TestDoneEvaluator(t *testing.T) {
	ws, err := tool.NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !doneEvaluator(ws, "exit 0")(context.Background()) {
		t.Fatal("exit 0 should pass the completion condition")
	}
	if doneEvaluator(ws, "exit 1")(context.Background()) {
		t.Fatal("exit 1 should fail the completion condition")
	}
}
