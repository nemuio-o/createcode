package rewind

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

type fixture struct {
	st     *session.Store
	cp     *checkpoint.Store
	id     string
	root   string
	target string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	st, err := session.Open(filepath.Join(t.TempDir(), "rewind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	root := t.TempDir()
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
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	return fixture{st: st, cp: cp, id: id, root: root, target: target}
}

func TestRunCodeModeRestoresFilesWithoutTouchingConversation(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	res, err := Run(ctx, f.st, f.cp, Options{SessionID: f.id, MessageSeq: 1, Root: f.root, Mode: ModeCode})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != ModeCode || !res.CodeOnly || res.RemovedMessages != 0 || res.FilesRestored != 1 {
		t.Fatalf("code result = %+v", res)
	}
	if got, _ := os.ReadFile(f.target); string(got) != "old" {
		t.Fatalf("file = %q, want old", got)
	}
	msgs, err := f.st.Messages(ctx, f.id)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("messages = %d, err = %v, want 3", len(msgs), err)
	}
	entries, err := f.cp.Snapshot(ctx, f.id, time.Now().UnixMilli())
	if err != nil || len(entries) != 1 {
		t.Fatalf("checkpoints = %d, err = %v, want 1 kept", len(entries), err)
	}
}

func TestRunConversationModeLeavesFilesAndCheckpoints(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	res, err := Run(ctx, f.st, f.cp, Options{SessionID: f.id, MessageSeq: 1, Root: f.root, Mode: ModeConversation})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != ModeConversation || !res.ConversationOnly || !res.FilesSkipped || res.RemovedMessages != 1 {
		t.Fatalf("conversation result = %+v", res)
	}
	if got, _ := os.ReadFile(f.target); string(got) != "new" {
		t.Fatalf("file = %q, want unchanged new", got)
	}
	msgs, err := f.st.Messages(ctx, f.id)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages = %d, err = %v, want 2", len(msgs), err)
	}
}

func TestRunBothModeRestoresAndTruncates(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	res, err := Run(ctx, f.st, f.cp, Options{SessionID: f.id, MessageSeq: 1, Root: f.root})
	if err != nil {
		t.Fatal(err)
	}
	if res.Mode != ModeBoth || res.CodeOnly || res.RemovedMessages != 1 || res.FilesRestored != 1 {
		t.Fatalf("both result = %+v", res)
	}
	if got, _ := os.ReadFile(f.target); string(got) != "old" {
		t.Fatalf("file = %q, want old", got)
	}
	msgs, err := f.st.Messages(ctx, f.id)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages = %d, err = %v, want 2", len(msgs), err)
	}
}

func TestRunCodeModeWithoutCheckpointsIsNotAnError(t *testing.T) {
	ctx := context.Background()
	st, err := session.Open(filepath.Join(t.TempDir(), "rewind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	id, err := st.CreateSession(ctx, "empty", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "one"}}); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	res, err := Run(ctx, st, cp, Options{SessionID: id, MessageSeq: 0, Root: root, Mode: ModeCode})
	if err != nil {
		t.Fatal(err)
	}
	if !res.CodeOnly || res.FilesRestored != 0 || res.RemovedMessages != 0 {
		t.Fatalf("empty code result = %+v", res)
	}
}
