package session

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/migrate"
	"github.com/nemuio-o/createcode/internal/provider"
)

func TestMetaColumnExists(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ok, err := migrate.ColumnExists(context.Background(), st.DB(), "messages", "meta")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("messages.meta column is missing after migration 17")
	}
}

func TestMetaRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	code := 1
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "ask"},
		{Role: provider.RoleAssistant, Content: "partial", Meta: &provider.MessageMeta{
			FinishReason: "length",
			Uncertain:    []provider.UncertainReason{{Code: "truncated"}},
		}},
		{Role: provider.RoleTool, Content: "boom", Meta: &provider.MessageMeta{IsError: true, ExitCode: &code}},
		{Role: provider.RoleAssistant, Content: "plain"},
	}
	if err := st.AppendMessages(ctx, id, msgs); err != nil {
		t.Fatal(err)
	}
	got, err := st.Messages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("messages = %d, want 4", len(got))
	}
	if got[1].Meta == nil || got[1].Meta.FinishReason != "length" || len(got[1].Meta.Uncertain) != 1 || got[1].Meta.Uncertain[0].Code != "truncated" {
		t.Fatalf("assistant meta = %+v", got[1].Meta)
	}
	if got[2].Meta == nil || !got[2].Meta.IsError || got[2].Meta.ExitCode == nil || *got[2].Meta.ExitCode != 1 {
		t.Fatalf("tool meta = %+v", got[2].Meta)
	}
	if got[3].Meta != nil {
		t.Fatalf("plain message meta = %+v, want nil", got[3].Meta)
	}
}
