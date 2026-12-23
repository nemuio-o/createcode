package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/nemuio-o/createcode/internal/migrate"
)

type SearchDocument struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	SessionID   string `json:"sessionId,omitempty"`
	ProjectPath string `json:"projectPath,omitempty"`
	Seq         *int   `json:"seq,omitempty"`
	EventID     *int64 `json:"eventId,omitempty"`
	RunID       string `json:"runId,omitempty"`
	IntentID    string `json:"intentId,omitempty"`
	Tool        string `json:"tool,omitempty"`
	Actor       string `json:"actor,omitempty"`
	Outcome     string `json:"outcome,omitempty"`
	Role        string `json:"role,omitempty"`
	Title       string `json:"title,omitempty"`
	UpdatedAt   int64  `json:"updatedAt"`
	Snippet     string `json:"snippet"`
	MatchCount  int    `json:"matchCount"`
}

type SearchRequest struct {
	SessionID               string
	Project                 string
	Kinds                   []string
	Since                   int64
	Until                   int64
	Speaker                 string
	Status                  string
	Sort                    string
	Limit                   int
	Cursor                  string
	TemporarySessionSubject string
	IncludeTrashed          bool
}

// searchNgramsDeletedTrigger flags terms that were removed while their document is still indexed.
// Removing a document removes its terms through the foreign key, which does not set the flag.
const searchNgramsDeletedTrigger = `CREATE TRIGGER IF NOT EXISTS search_ngrams_deleted AFTER DELETE ON search_ngrams WHEN EXISTS(SELECT 1 FROM search_documents WHERE id=OLD.doc_id) AND NOT EXISTS(SELECT 1 FROM search_index_dirty WHERE id=OLD.doc_id) BEGIN UPDATE search_index_health SET needs_rebuild=1 WHERE id=1; END;`

func (s *Store) ensureSearchIndex(ctx context.Context) error {
	var gramsTableExists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='search_ngrams'`).Scan(&gramsTableExists); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS search_documents (
 id TEXT PRIMARY KEY, kind TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '',
 project_path TEXT NOT NULL DEFAULT '', seq INTEGER, event_id INTEGER,
 role TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', updated_at INTEGER NOT NULL DEFAULT 0,
 body TEXT NOT NULL DEFAULT '', search_text TEXT NOT NULL DEFAULT '', run_id TEXT NOT NULL DEFAULT '', intent_id TEXT NOT NULL DEFAULT '', tool TEXT NOT NULL DEFAULT '', actor TEXT NOT NULL DEFAULT '', outcome TEXT NOT NULL DEFAULT '', indexed INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS search_index_dirty(id TEXT PRIMARY KEY);
CREATE INDEX IF NOT EXISTS search_documents_kind_time ON search_documents(kind,updated_at,id);
CREATE INDEX IF NOT EXISTS search_documents_session ON search_documents(session_id,kind,updated_at);
CREATE INDEX IF NOT EXISTS search_documents_project ON search_documents(project_path,kind,updated_at);
DROP TRIGGER IF EXISTS search_message_insert;
DROP TRIGGER IF EXISTS search_message_update;
DROP TRIGGER IF EXISTS search_message_delete;
DROP TRIGGER IF EXISTS search_session_insert;
DROP TRIGGER IF EXISTS search_session_update;
DROP TRIGGER IF EXISTS search_session_delete;
DROP TRIGGER IF EXISTS search_event_insert;
DROP TRIGGER IF EXISTS search_event_update;
DROP TRIGGER IF EXISTS search_event_delete;
DROP TRIGGER IF EXISTS search_project_insert;
DROP TRIGGER IF EXISTS search_project_update;
DROP TRIGGER IF EXISTS search_project_delete;
DROP TRIGGER IF EXISTS search_ngrams_deleted;
DROP TRIGGER IF EXISTS search_ngrams_updated;
INSERT OR IGNORE INTO search_documents(id,kind,session_id,project_path,seq,role,updated_at,body)
 SELECT 'message:'||m.session_id||':'||m.seq,'message',m.session_id,s.cwd,m.seq,m.role,m.created_at,m.content FROM messages m JOIN sessions s ON s.id=m.session_id;
INSERT OR IGNORE INTO search_documents(id,kind,session_id,project_path,title,updated_at)
 SELECT 'session:'||id,'session',id,cwd,title,updated_at FROM sessions;
INSERT OR IGNORE INTO search_documents(id,kind,session_id,project_path,event_id,role,title,updated_at,body)
 SELECT 'event:'||e.id,'log',e.session,COALESCE(s.cwd,''),e.id,e.type,e.type,e.ts,e.payload FROM events e LEFT JOIN sessions s ON s.id=e.session WHERE e.type<>'audit' AND (e.session='' OR s.id IS NOT NULL);
INSERT OR IGNORE INTO search_documents(id,kind,project_path,title,updated_at,body)
 SELECT 'project:'||path,'project',path,name,last_used,path FROM projects;
CREATE TRIGGER IF NOT EXISTS search_message_insert AFTER INSERT ON messages BEGIN
 INSERT INTO search_documents(id,kind,session_id,project_path,seq,role,updated_at,body)
 SELECT 'message:'||NEW.session_id||':'||NEW.seq,'message',NEW.session_id,s.cwd,NEW.seq,NEW.role,NEW.created_at,NEW.content FROM sessions s WHERE s.id=NEW.session_id;
 INSERT INTO search_index_dirty(id) VALUES('message:'||NEW.session_id||':'||NEW.seq) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_message_update AFTER UPDATE OF session_id,seq,role,content,created_at ON messages BEGIN
 DELETE FROM search_index_dirty WHERE id='message:'||OLD.session_id||':'||OLD.seq;
 DELETE FROM search_documents WHERE kind='message' AND session_id=OLD.session_id AND seq=OLD.seq;
 DELETE FROM search_ngrams WHERE doc_id='message:'||OLD.session_id||':'||OLD.seq;
 INSERT INTO search_documents(id,kind,session_id,project_path,seq,role,updated_at,body)
 SELECT 'message:'||NEW.session_id||':'||NEW.seq,'message',NEW.session_id,s.cwd,NEW.seq,NEW.role,NEW.created_at,NEW.content FROM sessions s WHERE s.id=NEW.session_id;
 INSERT INTO search_index_dirty(id) VALUES('message:'||NEW.session_id||':'||NEW.seq) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_message_delete AFTER DELETE ON messages BEGIN
 DELETE FROM search_documents WHERE id='message:'||OLD.session_id||':'||OLD.seq;
 DELETE FROM search_ngrams WHERE doc_id='message:'||OLD.session_id||':'||OLD.seq;
 DELETE FROM search_index_dirty WHERE id='message:'||OLD.session_id||':'||OLD.seq;
END;
CREATE TRIGGER IF NOT EXISTS search_session_insert AFTER INSERT ON sessions BEGIN
 INSERT INTO search_documents(id,kind,session_id,project_path,title,updated_at) VALUES('session:'||NEW.id,'session',NEW.id,NEW.cwd,NEW.title,NEW.updated_at);
 INSERT INTO search_index_dirty(id) VALUES('session:'||NEW.id) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_session_update AFTER UPDATE OF title,cwd,updated_at ON sessions BEGIN
 UPDATE search_documents SET project_path=NEW.cwd,title=NEW.title,updated_at=NEW.updated_at WHERE id='session:'||NEW.id;
 UPDATE search_documents SET project_path=NEW.cwd WHERE kind='message' AND session_id=NEW.id;
 UPDATE search_documents SET project_path=NEW.cwd WHERE kind='log' AND session_id=NEW.id;
 INSERT INTO search_index_dirty(id) VALUES('session:'||NEW.id) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_session_delete AFTER DELETE ON sessions BEGIN
 DELETE FROM search_index_dirty WHERE id IN (SELECT id FROM search_documents WHERE session_id=OLD.id);
 DELETE FROM search_documents WHERE session_id=OLD.id;
END;
CREATE TRIGGER IF NOT EXISTS search_event_insert AFTER INSERT ON events BEGIN
 INSERT INTO search_documents(id,kind,session_id,project_path,event_id,role,title,updated_at,body)
 SELECT 'event:'||NEW.id,'log',NEW.session,COALESCE(s.cwd,''),NEW.id,NEW.type,NEW.type,NEW.ts,NEW.payload FROM (SELECT 1) LEFT JOIN sessions s ON s.id=NEW.session WHERE NEW.type<>'audit' AND (NEW.session='' OR s.id IS NOT NULL);
 INSERT INTO search_index_dirty(id) SELECT 'event:'||NEW.id WHERE NEW.type<>'audit' AND (NEW.session='' OR EXISTS(SELECT 1 FROM sessions WHERE id=NEW.session)) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_event_update AFTER UPDATE OF session,type,payload,ts ON events BEGIN
 DELETE FROM search_index_dirty WHERE id='event:'||OLD.id;
 DELETE FROM search_ngrams WHERE doc_id='event:'||OLD.id;
 DELETE FROM search_documents WHERE id='event:'||OLD.id;
 INSERT INTO search_documents(id,kind,session_id,project_path,event_id,role,title,updated_at,body)
 SELECT 'event:'||NEW.id,'log',NEW.session,COALESCE(s.cwd,''),NEW.id,NEW.type,NEW.type,NEW.ts,NEW.payload FROM (SELECT 1) LEFT JOIN sessions s ON s.id=NEW.session WHERE NEW.type<>'audit' AND (NEW.session='' OR s.id IS NOT NULL);
 INSERT INTO search_index_dirty(id) SELECT 'event:'||NEW.id WHERE NEW.type<>'audit' AND (NEW.session='' OR EXISTS(SELECT 1 FROM sessions WHERE id=NEW.session)) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_event_delete AFTER DELETE ON events BEGIN DELETE FROM search_documents WHERE id='event:'||OLD.id; DELETE FROM search_ngrams WHERE doc_id='event:'||OLD.id; DELETE FROM search_index_dirty WHERE id='event:'||OLD.id; END;
CREATE TRIGGER IF NOT EXISTS search_project_insert AFTER INSERT ON projects BEGIN
 INSERT INTO search_documents(id,kind,project_path,title,updated_at,body) VALUES('project:'||NEW.path,'project',NEW.path,NEW.name,NEW.last_used,NEW.path);
 INSERT INTO search_index_dirty(id) VALUES('project:'||NEW.path) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_project_update AFTER UPDATE OF path,name,last_used ON projects BEGIN
 DELETE FROM search_index_dirty WHERE id='project:'||OLD.path;
 DELETE FROM search_ngrams WHERE doc_id='project:'||OLD.path;
 DELETE FROM search_documents WHERE id='project:'||OLD.path;
 INSERT INTO search_documents(id,kind,project_path,title,updated_at,body) VALUES('project:'||NEW.path,'project',NEW.path,NEW.name,NEW.last_used,NEW.path);
 INSERT INTO search_index_dirty(id) VALUES('project:'||NEW.path) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_project_delete AFTER DELETE ON projects BEGIN DELETE FROM search_documents WHERE id='project:'||OLD.path; DELETE FROM search_ngrams WHERE doc_id='project:'||OLD.path; DELETE FROM search_index_dirty WHERE id='project:'||OLD.path; END;`)
	if err != nil {
		return err
	}
	if err := ensureSearchColumns(ctx, s.db); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS search_ngrams(term TEXT NOT NULL,doc_id TEXT NOT NULL REFERENCES search_documents(id) ON DELETE CASCADE,PRIMARY KEY(term,doc_id)); DROP INDEX IF EXISTS search_ngrams_term; CREATE INDEX IF NOT EXISTS search_ngrams_doc ON search_ngrams(doc_id); INSERT OR IGNORE INTO search_index_dirty(id) SELECT id FROM search_documents WHERE indexed=0;`)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS search_index_health(id INTEGER PRIMARY KEY CHECK(id=1),needs_rebuild INTEGER NOT NULL DEFAULT 0);
INSERT OR IGNORE INTO search_index_health(id,needs_rebuild) VALUES(1,0);
`+searchNgramsDeletedTrigger+`
CREATE TRIGGER IF NOT EXISTS search_ngrams_updated AFTER UPDATE ON search_ngrams BEGIN UPDATE search_index_health SET needs_rebuild=1 WHERE id=1; END;`); err != nil {
		return err
	}
	if gramsTableExists == 0 {
		if _, err := s.db.ExecContext(ctx, `UPDATE search_index_health SET needs_rebuild=1 WHERE id=1`); err != nil {
			return err
		}
		return s.RebuildSearchIndex(ctx)
	}
	if err := s.ensureSearchIndexIntegrity(ctx); err != nil {
		return err
	}
	return s.reindexDirtySearchDocs(ctx)
}

func (s *Store) ensureRunIntentSearchIndex(ctx context.Context) error {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='tool_intent'`).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return nil
	}
	var triggerCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name IN ('search_intent_insert','search_intent_update','search_intent_delete')`).Scan(&triggerCount); err != nil {
		return err
	}
	if triggerCount == 3 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
INSERT OR IGNORE INTO search_documents(id,kind,session_id,project_path,role,title,updated_at,body,run_id,intent_id,tool,actor,outcome)
 SELECT 'intent:'||i.id,'log',i.session_id,COALESCE(s.cwd,''),COALESCE(i.actor,''),'tool-intent',COALESCE(i.ended_at,i.started_at),json_object('tool',i.tool,'outcome',COALESCE(i.outcome,''),'actor',COALESCE(i.actor,'')),i.run_id,i.id,i.tool,COALESCE(i.actor,''),COALESCE(i.outcome,'') FROM tool_intent i LEFT JOIN sessions s ON s.id=i.session_id WHERE i.session_id='' OR s.id IS NOT NULL;
INSERT INTO search_index_dirty(id) SELECT id FROM search_documents WHERE kind='log' AND id LIKE 'intent:%' AND indexed=0;
DROP TRIGGER IF EXISTS search_intent_insert; DROP TRIGGER IF EXISTS search_intent_update; DROP TRIGGER IF EXISTS search_intent_delete;
 CREATE TRIGGER IF NOT EXISTS search_intent_insert AFTER INSERT ON tool_intent BEGIN
 INSERT INTO search_documents(id,kind,session_id,project_path,role,title,updated_at,body,run_id,intent_id,tool,actor,outcome)
 SELECT 'intent:'||NEW.id,'log',NEW.session_id,COALESCE(s.cwd,''),COALESCE(NEW.actor,''),'tool-intent',COALESCE(NEW.ended_at,NEW.started_at),json_object('tool',NEW.tool,'outcome',COALESCE(NEW.outcome,''),'actor',COALESCE(NEW.actor,'')),NEW.run_id,NEW.id,NEW.tool,COALESCE(NEW.actor,''),COALESCE(NEW.outcome,'') FROM (SELECT 1) LEFT JOIN sessions s ON s.id=NEW.session_id WHERE NEW.session_id='' OR s.id IS NOT NULL;
 INSERT INTO search_index_dirty(id) SELECT 'intent:'||NEW.id WHERE NEW.session_id='' OR EXISTS(SELECT 1 FROM sessions WHERE id=NEW.session_id) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_intent_update AFTER UPDATE OF session_id,tool,actor,started_at,outcome,ended_at ON tool_intent BEGIN
	DELETE FROM search_documents WHERE id='intent:'||OLD.id; DELETE FROM search_ngrams WHERE doc_id='intent:'||OLD.id; DELETE FROM search_index_dirty WHERE id='intent:'||OLD.id;
 INSERT INTO search_documents(id,kind,session_id,project_path,role,title,updated_at,body,run_id,intent_id,tool,actor,outcome)
 SELECT 'intent:'||NEW.id,'log',NEW.session_id,COALESCE(s.cwd,''),COALESCE(NEW.actor,''),'tool-intent',COALESCE(NEW.ended_at,NEW.started_at),json_object('tool',NEW.tool,'outcome',COALESCE(NEW.outcome,''),'actor',COALESCE(NEW.actor,'')),NEW.run_id,NEW.id,NEW.tool,COALESCE(NEW.actor,''),COALESCE(NEW.outcome,'') FROM (SELECT 1) LEFT JOIN sessions s ON s.id=NEW.session_id WHERE NEW.session_id='' OR s.id IS NOT NULL;
 INSERT INTO search_index_dirty(id) SELECT 'intent:'||NEW.id WHERE NEW.session_id='' OR EXISTS(SELECT 1 FROM sessions WHERE id=NEW.session_id) ON CONFLICT(id) DO NOTHING;
END;
CREATE TRIGGER IF NOT EXISTS search_intent_delete AFTER DELETE ON tool_intent BEGIN
 DELETE FROM search_index_dirty WHERE id='intent:'||OLD.id; DELETE FROM search_ngrams WHERE doc_id='intent:'||OLD.id; DELETE FROM search_documents WHERE id='intent:'||OLD.id;
END;`)
	return err
}

func ensureSearchColumns(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(search_documents)`)
	if err != nil {
		return err
	}
	found := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var def any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		found[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for name, ddl := range map[string]string{"search_text": "search_text TEXT NOT NULL DEFAULT ''", "run_id": "run_id TEXT NOT NULL DEFAULT ''", "intent_id": "intent_id TEXT NOT NULL DEFAULT ''", "tool": "tool TEXT NOT NULL DEFAULT ''", "actor": "actor TEXT NOT NULL DEFAULT ''", "outcome": "outcome TEXT NOT NULL DEFAULT ''", "indexed": "indexed INTEGER NOT NULL DEFAULT 0"} {
		if !found[name] {
			if err := migrate.AddColumn(ctx, db, "search_documents", name, ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) reindexDirtySearchDocs(ctx context.Context) error {
	type doc struct{ id, kind, title, body string }
	for {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT d.id,d.kind,d.title,d.body FROM search_documents d JOIN search_index_dirty x ON x.id=d.id LIMIT 64`)
		if err != nil {
			tx.Rollback()
			return err
		}
		docs := []doc{}
		for rows.Next() {
			var d doc
			if err := rows.Scan(&d.id, &d.kind, &d.title, &d.body); err != nil {
				rows.Close()
				tx.Rollback()
				return err
			}
			docs = append(docs, d)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			tx.Rollback()
			return err
		}
		rows.Close()
		if len(docs) == 0 {
			return tx.Rollback()
		}
		for _, d := range docs {
			body := d.body
			foldSource := d.title + " " + body
			if d.kind == "log" {
				body = eventSearchText(d.title, d.body)
				foldSource = body
			}
			fold := strings.ToLower(foldSource)
			if _, err := tx.ExecContext(ctx, `UPDATE search_documents SET body=?,search_text=?,indexed=1 WHERE id=?`, body, fold, d.id); err != nil {
				tx.Rollback()
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM search_ngrams WHERE doc_id=?`, d.id); err != nil {
				tx.Rollback()
				return err
			}
			grams := map[string]struct{}{}
			r := []rune(fold)
			for n := 1; n <= 3; n++ {
				for i := 0; i+n <= len(r); i++ {
					grams[searchGram(n, r[i:i+n])] = struct{}{}
				}
			}
			gramList := make([]string, 0, len(grams))
			for gram := range grams {
				gramList = append(gramList, gram)
			}
			for start := 0; start < len(gramList); start += 400 {
				end := start + 400
				if end > len(gramList) {
					end = len(gramList)
				}
				var values strings.Builder
				insertArgs := make([]any, 0, (end-start)*2)
				for i := start; i < end; i++ {
					if i > start {
						values.WriteByte(',')
					}
					values.WriteString("(?,?)")
					insertArgs = append(insertArgs, gramList[i], d.id)
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO search_ngrams(term,doc_id) VALUES `+values.String(), insertArgs...); err != nil {
					tx.Rollback()
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM search_index_dirty WHERE id=?`, d.id); err != nil {
				tx.Rollback()
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
}

func (s *Store) ensureSearchIndexIntegrity(ctx context.Context) error {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='search_ngrams'`).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return errors.New("search index schema is missing; restart the application to rebuild it")
	}
	var integrityTriggers int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name IN ('search_ngrams_deleted','search_ngrams_updated')`).Scan(&integrityTriggers); err != nil {
		return err
	}
	if integrityTriggers != 2 {
		return errors.New("search index integrity triggers are missing; restart the application to rebuild it")
	}
	var needsRebuild int
	if err := s.db.QueryRowContext(ctx, `SELECT needs_rebuild FROM search_index_health WHERE id=1`).Scan(&needsRebuild); err != nil {
		return err
	}
	if needsRebuild != 0 {
		return s.RebuildSearchIndex(ctx)
	}
	return nil
}

func (s *Store) RebuildSearchIndex(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		// Without its trigger SQLite empties the table at once instead of row by row.
		`DROP TRIGGER IF EXISTS search_ngrams_deleted`,
		`DELETE FROM search_ngrams`, `DELETE FROM search_documents`, `DELETE FROM search_index_dirty`,
		searchNgramsDeletedTrigger,
		`INSERT INTO search_documents(id,kind,session_id,project_path,seq,role,updated_at,body) SELECT 'message:'||m.session_id||':'||m.seq,'message',m.session_id,s.cwd,m.seq,m.role,m.created_at,m.content FROM messages m JOIN sessions s ON s.id=m.session_id`,
		`INSERT INTO search_documents(id,kind,session_id,project_path,title,updated_at) SELECT 'session:'||id,'session',id,cwd,title,updated_at FROM sessions`,
		`INSERT INTO search_documents(id,kind,session_id,project_path,event_id,role,title,updated_at,body) SELECT 'event:'||e.id,'log',e.session,COALESCE(s.cwd,''),e.id,e.type,e.type,e.ts,e.payload FROM events e LEFT JOIN sessions s ON s.id=e.session WHERE e.type<>'audit' AND (e.session='' OR s.id IS NOT NULL)`,
		`INSERT INTO search_documents(id,kind,project_path,title,updated_at,body) SELECT 'project:'||path,'project',path,name,last_used,path FROM projects`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	var intents int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='tool_intent'`).Scan(&intents); err != nil {
		return err
	}
	if intents > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO search_documents(id,kind,session_id,project_path,role,title,updated_at,body,run_id,intent_id,tool,actor,outcome) SELECT 'intent:'||i.id,'log',i.session_id,COALESCE(s.cwd,''),COALESCE(i.actor,''),'tool-intent',COALESCE(i.ended_at,i.started_at),json_object('tool',i.tool,'outcome',COALESCE(i.outcome,''),'actor',COALESCE(i.actor,'')),i.run_id,i.id,i.tool,COALESCE(i.actor,''),COALESCE(i.outcome,'') FROM tool_intent i LEFT JOIN sessions s ON s.id=i.session_id WHERE i.session_id='' OR s.id IS NOT NULL`); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO search_index_dirty(id) SELECT id FROM search_documents`); err != nil {
		return err
	}
	// The dirty list now holds all the work that is left, so a stop from here on does not start it over.
	if _, err := tx.ExecContext(ctx, `UPDATE search_index_health SET needs_rebuild=0 WHERE id=1`); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.reindexDirtySearchDocs(ctx)
}

func eventSearchText(kind, payload string) string {
	switch kind {
	case "token", "message", "log", "error", "tool", "tool-intent":
	default:
		return ""
	}
	var value any
	if json.Unmarshal([]byte(payload), &value) != nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	parts := []string{}
	for _, key := range []string{"content", "text", "message", "output", "command", "detail", "error", "tool", "outcome", "actor"} {
		if v, ok := obj[key]; ok {
			if text, ok := v.(string); ok && text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, " ")
}

func countFold(text, query string) int {
	t, q := []rune(strings.ToLower(text)), []rune(strings.ToLower(query))
	if len(q) == 0 {
		return 0
	}
	n := 0
	for i := 0; i+len(q) <= len(t); {
		same := true
		for j := range q {
			if t[i+j] != q[j] {
				same = false
				break
			}
		}
		if same {
			n++
			i += len(q)
		} else {
			i++
		}
	}
	return n
}
func searchSnippet(text, query string) string {
	r := []rune(text)
	q := []rune(strings.ToLower(query))
	lower := []rune(strings.ToLower(text))
	at := 0
	for i := 0; i+len(q) <= len(lower); i++ {
		ok := true
		for j := range q {
			if lower[i+j] != q[j] {
				ok = false
				break
			}
		}
		if ok {
			at = i
			break
		}
	}
	start := at - 60
	if start < 0 {
		start = 0
	}
	end := at + len(q) + 90
	if end > len(r) {
		end = len(r)
	}
	out := string(r[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(r) {
		out += "…"
	}
	return out
}
