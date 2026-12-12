package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func sessionIDs(list []Session) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

func TestSetPinnedOrdersSessionsFirst(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	id1, err := st.CreateSession(ctx, "one", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	id2, err := st.CreateSession(ctx, "two", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	id3, err := st.CreateSession(ctx, "three", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}

	list, err := st.ListSessions(ctx)
	if err != nil || len(list) != 3 || list[0].ID != id3 {
		t.Fatalf("default order = %v, err = %v", sessionIDs(list), err)
	}

	if err := st.SetPinned(ctx, id1, true); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListSessions(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("list = %v, err = %v", sessionIDs(list), err)
	}
	if list[0].ID != id1 || !list[0].Pinned {
		t.Fatalf("pinned session should sort first: %v pinned=%v", sessionIDs(list), list[0].Pinned)
	}
	if list[1].ID != id3 || list[2].ID != id2 {
		t.Fatalf("non-pinned sessions should stay newest-first: %v", sessionIDs(list))
	}
	if g, err := st.GetSession(ctx, id1); err != nil || !g.Pinned {
		t.Fatalf("GetSession pinned = %v, err = %v", g, err)
	}

	if err := st.SetPinned(ctx, id1, false); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListSessions(ctx)
	if err != nil || list[0].ID != id3 {
		t.Fatalf("after unpin = %v, err = %v", sessionIDs(list), err)
	}
}
