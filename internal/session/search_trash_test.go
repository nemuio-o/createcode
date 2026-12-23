package session

import (
	"context"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func searchHitCount(t *testing.T, st *Store, query string, req SearchRequest) int {
	t.Helper()
	hits, _, _, err := st.SearchDocuments(context.Background(), query, req)
	if err != nil {
		t.Fatalf("SearchDocuments(%q): %v", query, err)
	}
	return len(hits)
}

func TestSearchDocumentsExcludesTrashedSessions(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	trashed, err := st.CreateSession(ctx, "will be trashed", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	archived, err := st.CreateSession(ctx, "stays archived", "/b", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, trashed, []provider.Message{{Role: provider.RoleUser, Content: "trashbodymarker"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, archived, []provider.Message{{Role: provider.RoleUser, Content: "archivemarkermessage"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, trashed, "log", `{"output":"trashlogmarker"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, archived, "log", `{"output":"archivelogmarker"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, "", "log", `{"output":"globallogmarker"}`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetArchived(ctx, archived, true); err != nil {
		t.Fatal(err)
	}

	for _, query := range []string{"trashbodymarker", "trashlogmarker", "archivemarkermessage", "archivelogmarker", "globallogmarker"} {
		if n := searchHitCount(t, st, query, SearchRequest{}); n != 1 {
			t.Fatalf("before trash %q hits = %d, want 1", query, n)
		}
	}

	if err := st.SetTrashed(ctx, trashed); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"trashbodymarker", "trashlogmarker"} {
		if n := searchHitCount(t, st, query, SearchRequest{}); n != 0 {
			t.Fatalf("trashed %q hits = %d, want 0", query, n)
		}
		if n := searchHitCount(t, st, query, SearchRequest{IncludeTrashed: true}); n != 1 {
			t.Fatalf("include-trashed %q hits = %d, want 1", query, n)
		}
	}
	for _, query := range []string{"archivemarkermessage", "archivelogmarker", "globallogmarker"} {
		if n := searchHitCount(t, st, query, SearchRequest{}); n != 1 {
			t.Fatalf("visible %q hits = %d, want 1", query, n)
		}
	}

	if _, err := st.Untrash(ctx, trashed); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"trashbodymarker", "trashlogmarker"} {
		if n := searchHitCount(t, st, query, SearchRequest{}); n != 1 {
			t.Fatalf("restored %q hits = %d, want 1", query, n)
		}
	}
}
