package session

import (
	"context"
	"reflect"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestCompactionRoundTrip(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.LatestCompaction(ctx, id); err != nil || got != nil {
		t.Fatalf("latest without compaction = %+v, %v", got, err)
	}
	first := Compaction{ThroughSeq: 1, Summary: "first", CreatedAt: 100}
	if err := st.SaveCompaction(ctx, id, first); err != nil {
		t.Fatal(err)
	}
	second := Compaction{ThroughSeq: 5, Summary: "second", CreatedAt: 200}
	if err := st.SaveCompaction(ctx, id, second); err != nil {
		t.Fatal(err)
	}
	got, err := st.LatestCompaction(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != second {
		t.Fatalf("latest = %+v, want %+v", got, second)
	}
}

func TestCompactionRejectsInvalid(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCompaction(ctx, id, Compaction{ThroughSeq: 0, Summary: "   "}); err == nil {
		t.Fatal("empty summary was accepted")
	}
	if err := st.SaveCompaction(ctx, id, Compaction{ThroughSeq: -1, Summary: "s"}); err == nil {
		t.Fatal("negative through seq was accepted")
	}
	if got, err := st.LatestCompaction(ctx, id); err != nil || got != nil {
		t.Fatalf("latest after rejected saves = %+v, %v", got, err)
	}
}

func TestCompactionMalformedNewestPayload(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, id, "compaction", "{not json"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LatestCompaction(ctx, id); err == nil {
		t.Fatal("malformed newest payload did not return an error")
	}
}

func TestCompactionHistoryAfterCutoff(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "u0"},
		{Role: provider.RoleAssistant, Content: "a1"},
		{Role: provider.RoleUser, Content: "u2"},
		{Role: provider.RoleAssistant, Content: "a3"},
		{Role: provider.RoleUser, Content: "u4"},
	}
	if err := st.AppendMessages(ctx, id, msgs); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCompaction(ctx, id, Compaction{ThroughSeq: 2, Summary: "earlier work"}); err != nil {
		t.Fatal(err)
	}
	got, c, err := st.HistoryAfterCompaction(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if c == nil || c.ThroughSeq != 2 {
		t.Fatalf("compaction = %+v", c)
	}
	want := []provider.Message{
		{Role: provider.RoleSystem, Content: "Earlier conversation summary:\nearlier work"},
		msgs[3],
		msgs[4],
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %+v, want %+v", got, want)
	}
}

func TestCompactionHistoryWithoutCompactionEqualsHistory(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "hello"},
		{Role: provider.RoleAssistant, Content: "hi"},
	}
	if err := st.AppendMessages(ctx, id, msgs); err != nil {
		t.Fatal(err)
	}
	plain, err := st.History(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	got, c, err := st.HistoryAfterCompaction(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if c != nil {
		t.Fatalf("compaction = %+v, want nil", c)
	}
	if !reflect.DeepEqual(got, plain) {
		t.Fatalf("history = %#v, want %#v", got, plain)
	}
}
