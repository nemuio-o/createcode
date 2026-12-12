package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestAppendMessagesSeqMonotonic(t *testing.T) {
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
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "a"}, {Role: provider.RoleAssistant, Content: "b"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "c"}}); err != nil {
		t.Fatal(err)
	}
	msgs, err := st.Messages(ctx, id)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("messages = %d, err = %v", len(msgs), err)
	}
	for i, m := range msgs {
		if m.Seq != i {
			t.Fatalf("seq[%d] = %d", i, m.Seq)
		}
	}
}

func TestUpdateSessionMeta(t *testing.T) {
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
	before, _ := st.GetSession(ctx, id)
	time.Sleep(2 * time.Millisecond)
	title := "renamed"
	model := "provider/model"
	pin := true
	if err := st.UpdateSessionMeta(ctx, id, &title, &model, &pin, nil); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSession(ctx, id)
	if err != nil || got.Title != "renamed" || got.Model != "provider/model" || !got.Pinned {
		t.Fatalf("session = %+v, err = %v", got, err)
	}
	if got.UpdatedAt < before.UpdatedAt {
		t.Fatalf("updated_at went backwards: %d < %d", got.UpdatedAt, before.UpdatedAt)
	}
	if err := st.UpdateSessionMeta(ctx, "ses_missing", &title, nil, nil, nil); err == nil {
		t.Fatal("expected error for a missing session")
	}
}

func TestMessagesUniqueSeqIndexExists(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='messages_session_seq_uniq'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("unique seq index = %d, err = %v", n, err)
	}
}
