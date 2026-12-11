package session

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestSearchSessionsFTSAndLike(t *testing.T) {
	for _, fts := range []bool{true, false} {
		t.Run(map[bool]string{true: "fts", false: "like"}[fts], func(t *testing.T) {
			st := openTemp(t)
			defer st.Close()
			ctx := context.Background()
			body, err := st.CreateSession(ctx, "Alpha notes", "/repo/a", "m")
			if err != nil {
				t.Fatal(err)
			}
			if err := st.AppendMessages(ctx, body, []provider.Message{{Role: provider.RoleUser, Content: "needle in body 東京で検索"}}); err != nil {
				t.Fatal(err)
			}
			archived, err := st.CreateSession(ctx, "Archived", "/repo/arch", "m")
			if err != nil {
				t.Fatal(err)
			}
			if err := st.AppendMessages(ctx, archived, []provider.Message{{Role: provider.RoleAssistant, Content: "needle archived"}}); err != nil {
				t.Fatal(err)
			}
			if err := st.SetArchived(ctx, archived, true); err != nil {
				t.Fatal(err)
			}
			trashed, err := st.CreateSession(ctx, "Trashed", "/repo/trash", "m")
			if err != nil {
				t.Fatal(err)
			}
			if err := st.AppendMessages(ctx, trashed, []provider.Message{{Role: provider.RoleUser, Content: "needle trashed"}}); err != nil {
				t.Fatal(err)
			}
			if err := st.SetTrashed(ctx, trashed); err != nil {
				t.Fatal(err)
			}
			titleOnly, err := st.CreateSession(ctx, "Needle title only", "/repo/title", "m")
			if err != nil {
				t.Fatal(err)
			}

			st.ftsSearch = fts
			hits, err := st.SearchSessions(ctx, "needle", SessionSearchOptions{})
			if err != nil {
				t.Fatalf("search: %v", err)
			}
			if len(hits) != 2 {
				t.Fatalf("default hits = %+v", hits)
			}
			byID := map[string]SessionSearchHit{}
			for _, hit := range hits {
				byID[hit.SessionID] = hit
			}
			if hit := byID[body]; hit.Role != "user" || !strings.Contains(hit.Snippet, "needle") {
				t.Fatalf("body hit = %+v", hit)
			}
			if hit := byID[titleOnly]; hit.Role != "" || !strings.Contains(hit.Snippet, "Needle") {
				t.Fatalf("title hit = %+v", hit)
			}

			hits, err = st.SearchSessions(ctx, "needle", SessionSearchOptions{All: true, Limit: 2})
			if err != nil || len(hits) != 2 {
				t.Fatalf("all limit hits = %+v err=%v", hits, err)
			}
			hits, err = st.SearchSessions(ctx, "needle", SessionSearchOptions{All: true})
			if err != nil || len(hits) != 4 {
				t.Fatalf("all hits = %+v err=%v", hits, err)
			}
			found := map[string]bool{}
			for _, hit := range hits {
				found[hit.SessionID] = true
			}
			for _, id := range []string{body, archived, trashed, titleOnly} {
				if !found[id] {
					t.Fatalf("all hits missing %s: %+v", id, hits)
				}
			}

			hits, err = st.SearchSessions(ctx, "東京で", SessionSearchOptions{})
			if err != nil || len(hits) != 1 || !strings.Contains(hits[0].Snippet, "東京で検索") {
				t.Fatalf("japanese hits = %+v err=%v", hits, err)
			}
			hits, err = st.SearchSessions(ctx, "検索", SessionSearchOptions{})
			if err != nil || len(hits) != 1 {
				t.Fatalf("short japanese hits = %+v err=%v", hits, err)
			}
			if _, err := st.SearchSessions(ctx, "  ", SessionSearchOptions{}); err == nil {
				t.Fatal("empty query should fail")
			} else {
				var validation *SearchValidationError
				if !errors.As(err, &validation) {
					t.Fatalf("empty query error = %T %v", err, err)
				}
			}
		})
	}
}

func TestSearchSessionsSnippetAndMask(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "snippet", "/repo", "m")
	if err != nil {
		t.Fatal(err)
	}
	content := strings.Repeat("a", 200) + " needle token=supersecretvalue " + strings.Repeat("b", 200)
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: content}}); err != nil {
		t.Fatal(err)
	}
	hits, err := st.SearchSessions(ctx, "needle", SessionSearchOptions{})
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits = %+v err=%v", hits, err)
	}
	snippet := hits[0].Snippet
	if !strings.Contains(snippet, "needle") || !strings.HasPrefix(snippet, "…") || !strings.HasSuffix(snippet, "…") {
		t.Fatalf("snippet = %q", snippet)
	}
	if utf8.RuneCountInString(snippet) > 120+len("needle")+120+2 {
		t.Fatalf("snippet too long: %d", utf8.RuneCountInString(snippet))
	}
	if strings.Contains(snippet, "supersecretvalue") || !strings.Contains(snippet, redacted) {
		t.Fatalf("snippet not masked: %q", snippet)
	}
}

func TestSearchSessionsMigratesExistingMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE sessions (id TEXT PRIMARY KEY,title TEXT NOT NULL DEFAULT '',cwd TEXT NOT NULL DEFAULT '',model TEXT NOT NULL DEFAULT '',created_at INTEGER NOT NULL,updated_at INTEGER NOT NULL);
CREATE TABLE messages (id INTEGER PRIMARY KEY AUTOINCREMENT,session_id TEXT NOT NULL,seq INTEGER NOT NULL,role TEXT NOT NULL,content TEXT NOT NULL DEFAULT '',tool_calls TEXT NOT NULL DEFAULT '',tool_call_id TEXT NOT NULL DEFAULT '',name TEXT NOT NULL DEFAULT '',created_at INTEGER NOT NULL);
INSERT INTO sessions(id,title,cwd,model,created_at,updated_at) VALUES('ses_legacy','legacy','/old','m',1,1);
INSERT INTO messages(session_id,seq,role,content,created_at) VALUES('ses_legacy',0,'user','legacy needle',1);`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if !st.ftsSearch {
		t.Skip("build has no FTS5")
	}
	hits, err := st.SearchSessions(context.Background(), "needle", SessionSearchOptions{})
	if err != nil || len(hits) != 1 || hits[0].SessionID != "ses_legacy" {
		t.Fatalf("migrated hits = %+v err=%v", hits, err)
	}
	var count int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM messages_fts`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("fts count = %d err=%v", count, err)
	}
}

func TestSearchSessionsUpdatesFTSOnEditAndDelete(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	if !st.ftsSearch {
		t.Skip("build has no FTS5")
	}
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "fts sync", "/repo", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "old needle"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateMessageContent(ctx, id, 0, "new marker"); err != nil {
		t.Fatal(err)
	}
	if hits, err := st.SearchSessions(ctx, "needle", SessionSearchOptions{}); err != nil || len(hits) != 0 {
		t.Fatalf("stale fts hits = %+v err=%v", hits, err)
	}
	if hits, err := st.SearchSessions(ctx, "marker", SessionSearchOptions{}); err != nil || len(hits) != 1 {
		t.Fatalf("updated fts hits = %+v err=%v", hits, err)
	}
	if _, err := st.DB().Exec(`DELETE FROM messages WHERE session_id=?`, id); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM messages_fts`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("fts after delete = %d err=%v", count, err)
	}
}
