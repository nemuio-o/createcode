package session

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestMessagesReturnsSeqOrder(t *testing.T) {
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
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "first"},
		{Role: provider.RoleAssistant, Content: "[summary of earlier conversation] sum"},
	}
	if err := st.AppendMessages(ctx, id, msgs); err != nil {
		t.Fatal(err)
	}
	got, err := st.Messages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Seq != 0 || got[1].Seq != 1 {
		t.Fatalf("messages = %+v", got)
	}
	if got[1].Message.Content != "[summary of earlier conversation] sum" {
		t.Fatalf("content = %q", got[1].Message.Content)
	}
}

func TestUpdateMessageContent(t *testing.T) {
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
	if err := st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "first"},
		{Role: provider.RoleAssistant, Content: "summary v1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateMessageContent(ctx, id, 1, "summary v2 edited"); err != nil {
		t.Fatal(err)
	}
	got, err := st.Messages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got[1].Message.Content != "summary v2 edited" || got[0].Message.Content != "first" {
		t.Fatalf("messages = %+v", got)
	}
	if err := st.UpdateMessageContent(ctx, id, 9, "x"); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("missing seq err = %v, want ErrMessageNotFound", err)
	}
	if err := st.UpdateMessageContent(ctx, "ses_missing", 0, "x"); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("missing session err = %v, want ErrMessageNotFound", err)
	}
}
