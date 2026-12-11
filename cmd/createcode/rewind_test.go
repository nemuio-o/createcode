package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestRewindCmdDryRunAndApply(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	root := t.TempDir()
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateSession(ctx, "rewind", root, "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "one"},
		{Role: provider.RoleAssistant, Content: "two"},
		{Role: provider.RoleUser, Content: "three"},
	}); err != nil {
		t.Fatal(err)
	}
	plan, err := st.PlanRewind(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SaveAt(ctx, id, "a.txt", true, []byte("old"), time.UnixMilli(plan.MessageAt)); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := rewindCmd([]string{"--session", id, "--message", "1", "--dry-run"}); err != nil {
			t.Fatalf("rewind dry-run: %v", err)
		}
	})
	if !strings.Contains(out, "dry-run") || !strings.Contains(out, "modified") || !strings.Contains(out, "a.txt") {
		t.Fatalf("dry-run out = %q", out)
	}
	assertRewindState(t, db, id, root, 3, "new", 0)

	out = captureStdout(t, func() {
		if err := rewindCmd([]string{"--session", id, "--message", "1"}); err != nil {
			t.Fatalf("rewind: %v", err)
		}
	})
	if !strings.Contains(out, "rewound") || strings.Contains(out, "conversation only") {
		t.Fatalf("rewind out = %q", out)
	}
	assertRewindState(t, db, id, root, 2, "old", 1)
}

func TestRewindCmdConversationOnly(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	root := t.TempDir()

	ctx := context.Background()
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateSession(ctx, "rewind", root, "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "one"},
		{Role: provider.RoleAssistant, Content: "two"},
		{Role: provider.RoleUser, Content: "three"},
	}); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := rewindCmd([]string{"--session", id, "--message", "0"}); err != nil {
			t.Fatalf("rewind: %v", err)
		}
	})
	if !strings.Contains(out, "conversation only") || !strings.Contains(out, "2 message(s) removed") {
		t.Fatalf("out = %q", out)
	}
	assertRewindState(t, db, id, root, 1, "", 1)
}

func TestRewindCmdRejectsUnknownMessage(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	root := t.TempDir()
	ctx := context.Background()
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateSession(ctx, "rewind", root, "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "one"}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if err := rewindCmd([]string{"--session", id, "--message", "9"}); err == nil {
		t.Fatal("unknown message = nil error")
	}
}

func TestRewindCmdDryRunDoesNotCreateWorkspace(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	missing := filepath.Join(t.TempDir(), "missing-workspace")

	ctx := context.Background()
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateSession(ctx, "rewind", missing, "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "one"}}); err != nil {
		t.Fatal(err)
	}
	plan, err := st.PlanRewind(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SaveAt(ctx, id, "a.txt", true, []byte("old"), time.UnixMilli(plan.MessageAt)); err != nil {
		t.Fatal(err)
	}
	st.Close()

	if err := rewindCmd([]string{"--session", id, "--message", "0", "--dry-run"}); err == nil {
		t.Fatal("dry run against a missing workspace = nil error")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("dry run created the workspace directory")
	}
}

func TestRewindCmdCodeOnly(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	root := t.TempDir()
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateSession(ctx, "rewind", root, "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "one"},
		{Role: provider.RoleAssistant, Content: "two"},
		{Role: provider.RoleUser, Content: "three"},
	}); err != nil {
		t.Fatal(err)
	}
	plan, err := st.PlanRewind(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SaveAt(ctx, id, "a.txt", true, []byte("old"), time.UnixMilli(plan.MessageAt)); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := rewindCmd([]string{"--session", id, "--message", "1", "--code-only"}); err != nil {
			t.Fatalf("code-only rewind: %v", err)
		}
	})
	if !strings.Contains(out, "0 message(s) removed") || !strings.Contains(out, "1 file(s) restored") {
		t.Fatalf("code-only out = %q", out)
	}
	assertRewindState(t, db, id, root, 3, "old", 0)

	if err := rewindCmd([]string{"--session", id, "--message", "1", "--code-only", "--no-files"}); err == nil {
		t.Fatal("--code-only with --no-files = nil error")
	}
}

func assertRewindState(t *testing.T, db, id, root string, wantMessages int, wantFile string, wantEvents int) {
	t.Helper()
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	msgs, err := st.Messages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != wantMessages {
		t.Fatalf("messages = %d, want %d", len(msgs), wantMessages)
	}
	if wantFile != "" {
		got, err := os.ReadFile(filepath.Join(root, "a.txt"))
		if err != nil || string(got) != wantFile {
			t.Fatalf("file = %q, err = %v, want %q", got, err, wantFile)
		}
	}
	events, err := st.EventsSince(ctx, id, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != wantEvents {
		t.Fatalf("events = %d, want %d", len(events), wantEvents)
	}
}
