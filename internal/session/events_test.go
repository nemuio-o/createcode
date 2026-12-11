package session

import (
	"context"
	"path/filepath"
	"testing"
)

func TestEventsPersistAndQuery(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	for _, typ := range []string{"a", "b", "c"} {
		if _, err := st.AppendEvent(ctx, "", typ, `{"n":1}`); err != nil {
			t.Fatal(err)
		}
	}
	last, err := st.LastEventID(ctx)
	if err != nil || last != 3 {
		t.Fatalf("last = %d, err = %v", last, err)
	}
	all, err := st.EventsSince(ctx, "", 0, 0)
	if err != nil || len(all) != 3 || all[0].Type != "a" || all[2].ID != 3 {
		t.Fatalf("events = %+v, err = %v", all, err)
	}
	some, err := st.EventsSince(ctx, "", 1, 0)
	if err != nil || len(some) != 2 || some[0].ID != 2 {
		t.Fatalf("since 1 = %+v, err = %v", some, err)
	}
}
