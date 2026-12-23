package session

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
)

func createToolIntentTable(t *testing.T, st *Store) {
	t.Helper()
	if _, err := st.DB().Exec(`CREATE TABLE IF NOT EXISTS tool_intent (
  id TEXT PRIMARY KEY,
  run_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  tool TEXT NOT NULL,
  started_at INTEGER NOT NULL,
  outcome TEXT,
  ended_at INTEGER,
  actor TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildSearchIndexSkipsDeletedSessionLogs(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	createToolIntentTable(t, st)
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "vanishing", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	live, err := st.CreateSession(ctx, "living", "/b", "m")
	if err != nil {
		t.Fatal(err)
	}
	logEventID, err := st.AppendEvent(ctx, id, "log", `{"output":"orphanlogword"}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, id, "audit", `{"detail":"auditword"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, "", "log", `{"output":"globallogword"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO tool_intent(id,run_id,session_id,tool,started_at,outcome,ended_at) VALUES(?,?,?,?,?,?,?)`,
		"int_orphan", "run_orphan", id, "orphanintenttool", 1, "ok", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO tool_intent(id,run_id,session_id,tool,started_at,outcome,ended_at) VALUES(?,?,?,?,?,?,?)`,
		"int_live", "run_live", live, "liveintenttool", 1, "ok", 2); err != nil {
		t.Fatal(err)
	}

	hits, _, _, err := st.SearchDocuments(ctx, "orphanlogword", SearchRequest{})
	if err != nil || len(hits) != 1 {
		t.Fatalf("log search = %+v, %v, want one hit", hits, err)
	}
	hits, _, _, err = st.SearchDocuments(ctx, "auditword", SearchRequest{})
	if err != nil || len(hits) != 0 {
		t.Fatalf("audit search = %+v, %v; want no hits", hits, err)
	}

	if _, err := st.DeleteSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM search_documents WHERE session_id=?`, id); n != 0 {
		t.Fatalf("search_documents for deleted session = %d", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM search_ngrams WHERE doc_id NOT IN (SELECT id FROM search_documents)`); n != 0 {
		t.Fatalf("orphan ngrams after delete = %d", n)
	}
	var eventDocTerms int64
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM search_ngrams WHERE doc_id=?`, "event:"+strconv.FormatInt(logEventID, 10)).Scan(&eventDocTerms); err != nil {
		t.Fatal(err)
	}
	if eventDocTerms != 0 {
		t.Fatalf("event ngrams after delete = %d", eventDocTerms)
	}

	if _, err := st.DB().Exec(`INSERT INTO events(session,type,payload,ts) VALUES(?,'log',?,?)`,
		id, `{"output":"legacyorphanword"}`, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO tool_intent(id,run_id,session_id,tool,started_at,outcome,ended_at) VALUES(?,?,?,?,?,?,?)`,
		"int_orphan_late", "run_orphan", id, "lateorphanintenttool", 3, "ok", 4); err != nil {
		t.Fatal(err)
	}

	if err := st.RebuildSearchIndex(ctx); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"legacyorphanword", "lateorphanintenttool", "auditword"} {
		hits, _, _, err := st.SearchDocuments(ctx, query, SearchRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != 0 {
			t.Fatalf("search %q after rebuild = %+v, want no hits", query, hits)
		}
	}
	hits, _, _, err = st.SearchDocuments(ctx, "globallogword", SearchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("global log search = %+v, want one hit", hits)
	}
	hits, _, _, err = st.SearchDocuments(ctx, "liveintenttool", SearchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("live intent search = %+v, want one hit", hits)
	}
}

func TestMigrationDropsStaleLogsFromSearchIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "vanishing", "/a", "m")
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, id, "log", `{"output":"visiblemarker"}`); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, _, _, err := st.SearchDocuments(ctx, "visiblemarker", SearchRequest{}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.DeleteSession(ctx, id); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO events(session,type,payload,ts) VALUES(?,'log',?,?)`,
		id, `{"output":"migrationorphanmarker"}`, 5); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT OR REPLACE INTO search_documents(id,kind,session_id,title,updated_at,body,search_text,indexed) VALUES(?,?,?,?,?,?,?,1)`,
		"event:stale", "log", id, "log", 5, "migrationorphanmarker", "migrationorphanmarker"); err != nil {
		st.Close()
		t.Fatal(err)
	}
	live, err := st.CreateSession(ctx, "staying", "/a", "m")
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, live, "log", `{"output":"livelogmarker"}`); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, _, _, err := st.SearchDocuments(ctx, "livelogmarker", SearchRequest{}); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO search_documents(id,kind,session_id,role,title,updated_at,body,search_text,indexed) VALUES('event:audit','log',?,'audit','audit',5,'auditmarker','auditmarker',1)`, live); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE search_index_health SET needs_rebuild=0 WHERE id=1`); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`DELETE FROM schema_migrations WHERE version=22`); err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if n := countQuery(t, reopened, `SELECT COUNT(*) FROM search_documents WHERE id IN ('event:stale','event:audit')`); n != 0 {
		t.Fatalf("stale documents after the migration: %d", n)
	}
	// A rebuild of a large index takes minutes, so an update must not ask for one.
	if n := countQuery(t, reopened, `SELECT needs_rebuild FROM search_index_health WHERE id=1`); n != 0 {
		t.Fatal("the migration asked for a rebuild of the whole index")
	}
	if hits, _, _, err := reopened.SearchDocuments(ctx, "livelogmarker", SearchRequest{}); err != nil || len(hits) != 1 {
		t.Fatalf("log of a thread that is still there: %+v, %v", hits, err)
	}
	hits, _, _, err := reopened.SearchDocuments(ctx, "migrationorphanmarker", SearchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("orphan marker indexed after migration: %+v", hits)
	}
}
