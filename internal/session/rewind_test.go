package session

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestPlanAndApplyRewind(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "rewind", "", "")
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
	if plan.RemovedMessages != 1 || plan.MessageSeq != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	msgs, err := st.Messages(ctx, id)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("plan changed messages: %d, err = %v", len(msgs), err)
	}

	removed, err := st.ApplyRewind(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	msgs, err = st.Messages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Seq != 0 || msgs[1].Seq != 1 || msgs[1].Message.Content != "two" {
		t.Fatalf("messages after rewind = %+v", msgs)
	}

	events, err := st.EventsSince(ctx, id, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Type != "rewind" || !strings.Contains(events[0].Payload, `"through_seq":1`) {
		t.Fatalf("events = %+v", events)
	}
}

func TestApplyRewindDropsStaleCompaction(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "rewind", "", "")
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
	if err := st.SaveCompaction(ctx, id, Compaction{ThroughSeq: 2, Summary: "all three"}); err != nil {
		t.Fatal(err)
	}
	plan, err := st.PlanRewind(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyRewind(ctx, plan); err != nil {
		t.Fatal(err)
	}
	c, err := st.LatestCompaction(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if c != nil {
		t.Fatalf("compaction after rewind = %+v, want nil", c)
	}
}

func TestApplyRewindRejectsChangedSession(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "rewind", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "one"},
		{Role: provider.RoleAssistant, Content: "two"},
	}); err != nil {
		t.Fatal(err)
	}
	plan, err := st.PlanRewind(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "three"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyRewind(ctx, plan); !errors.Is(err, ErrRewindConflict) {
		t.Fatalf("err = %v, want ErrRewindConflict", err)
	}
	msgs, err := st.Messages(ctx, id)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("messages = %d, err = %v", len(msgs), err)
	}
}

func TestPlanRewindMissingMessage(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "rewind", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PlanRewind(ctx, id, 4); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("err = %v, want ErrMessageNotFound", err)
	}
}
