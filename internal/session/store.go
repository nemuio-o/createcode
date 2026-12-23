package session

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/migrate"
	_ "modernc.org/sqlite"

	"github.com/nemuio-o/createcode/internal/provider"
)

type Store struct {
	db        *sql.DB
	ftsSearch bool
	dbPath    string
}

type DisplayImageAttachment struct {
	Path      string
	MediaType string
	Data      []byte
}

type Session struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CWD       string `json:"cwd"`
	Model     string `json:"model"`
	Mode      string `json:"mode"`
	Pinned    bool   `json:"pinned"`
	Archived  bool   `json:"archived"`
	TokensIn  int64  `json:"tokens_in"`
	TokensOut int64  `json:"tokens_out"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type Project struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Favorite  bool   `json:"favorite"`
	CreatedAt int64  `json:"created_at"`
	LastUsed  int64  `json:"last_used"`
	Sessions  int    `json:"sessions"`
}

type AgentDef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Model     string `json:"model"`
	CWD       string `json:"cwd"`
	Mode      string `json:"mode"`
	System    string `json:"system"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func DefaultPath() (string, error) {
	if p := os.Getenv("CREATECODE_DB"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".createcode", "createcode.db"), nil
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)
	s := &Store{db: db, dbPath: path}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) migrate(ctx context.Context) error {
	const schema = `
PRAGMA busy_timeout = 5000;
PRAGMA foreign_keys = ON;
CREATE TABLE IF NOT EXISTS sessions (
  id         TEXT PRIMARY KEY,
  title      TEXT NOT NULL DEFAULT '',
  cwd        TEXT NOT NULL DEFAULT '',
  model      TEXT NOT NULL DEFAULT '',
  tokens_in  INTEGER NOT NULL DEFAULT 0,
  tokens_out INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS temporary_session_operations (
  operation_hash TEXT PRIMARY KEY,
  request_hash   TEXT NOT NULL,
  session_id     TEXT NOT NULL UNIQUE,
  owner_subject  TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS messages (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id   TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  seq          INTEGER NOT NULL,
  role         TEXT NOT NULL,
  content      TEXT NOT NULL DEFAULT '',
  tool_calls   TEXT NOT NULL DEFAULT '',
  tool_call_id TEXT NOT NULL DEFAULT '',
  name         TEXT NOT NULL DEFAULT '',
  attachments  TEXT NOT NULL DEFAULT '[]',
  created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS messages_session_seq ON messages(session_id, seq);
CREATE TABLE IF NOT EXISTS agents (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  model      TEXT NOT NULL DEFAULT '',
  cwd        TEXT NOT NULL DEFAULT '',
  mode       TEXT NOT NULL DEFAULT '',
  system     TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS projects (
  path       TEXT PRIMARY KEY,
  name       TEXT NOT NULL DEFAULT '',
  favorite   INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  last_used  INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS trashed_sessions (
  session_id TEXT PRIMARY KEY,
  trashed_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS diff_comments (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  file       TEXT NOT NULL,
  line       INTEGER NOT NULL DEFAULT 0,
  side       TEXT NOT NULL DEFAULT 'new',
  author     TEXT NOT NULL DEFAULT '',
  body       TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS diff_comments_session ON diff_comments(session_id, file, line, id);
`
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return err
	}
	if err := migrate.Apply(ctx, s.db, sessionMigrations(), false); err != nil {
		return err
	}
	if err := s.ensureSearchIndex(ctx); err != nil {
		return err
	}
	s.ftsSearch = supportsFTS5(ctx, s.db)
	if err := ensureMessageFTS(ctx, s.db); err != nil {
		return err
	}
	return s.ensureExportRevision(ctx)
}

func (s *Store) ensureExportRevision(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS export_revision (
  id INTEGER PRIMARY KEY CHECK(id=1),
  revision INTEGER NOT NULL
);
INSERT OR IGNORE INTO export_revision(id,revision) VALUES(1,1);
CREATE TRIGGER IF NOT EXISTS export_revision_sessions_insert AFTER INSERT ON sessions BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_sessions_update AFTER UPDATE ON sessions BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_sessions_delete AFTER DELETE ON sessions BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_messages_insert AFTER INSERT ON messages BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_messages_update AFTER UPDATE ON messages BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_messages_delete AFTER DELETE ON messages BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_trash_insert AFTER INSERT ON trashed_sessions BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_trash_update AFTER UPDATE ON trashed_sessions BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_trash_delete AFTER DELETE ON trashed_sessions BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_comments_insert AFTER INSERT ON diff_comments BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_comments_update AFTER UPDATE ON diff_comments BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_comments_delete AFTER DELETE ON diff_comments BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_associations_insert AFTER INSERT ON session_project_associations BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_associations_update AFTER UPDATE ON session_project_associations BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_associations_delete AFTER DELETE ON session_project_associations BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_comment_prompts_insert AFTER INSERT ON diff_comment_prompts BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_comment_prompts_update AFTER UPDATE ON diff_comment_prompts BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER IF NOT EXISTS export_revision_comment_prompts_delete AFTER DELETE ON diff_comment_prompts BEGIN UPDATE export_revision SET revision=revision+1 WHERE id=1; END;
`)
	return err
}

func sessionMigrations() []migrate.Step {
	return []migrate.Step{
		{Version: 1, Name: "session columns", Run: func(ctx context.Context, r migrate.Runner) error {
			cols := [][2]string{
				{"tokens_in", "tokens_in INTEGER NOT NULL DEFAULT 0"},
				{"tokens_out", "tokens_out INTEGER NOT NULL DEFAULT 0"},
				{"mode", "mode TEXT NOT NULL DEFAULT ''"},
				{"pinned", "pinned INTEGER NOT NULL DEFAULT 0"},
				{"archived", "archived INTEGER NOT NULL DEFAULT 0"},
			}
			for _, c := range cols {
				if err := migrate.AddColumn(ctx, r, "sessions", c[0], c[1]); err != nil {
					return err
				}
			}
			return nil
		}},
		{Version: 2, Name: "aux tables", Run: func(ctx context.Context, r migrate.Runner) error {
			for _, ddl := range auxTables {
				if err := migrate.CreateTable(ctx, r, ddl); err != nil {
					return err
				}
			}
			return nil
		}},
		{Version: 3, Name: "messages unique seq", Run: ensureUniqueSeq},
		{Version: 4, Name: "desktop UI settings", Run: migrateUISettings},
		{Version: 5, Name: "diff comment lifecycle", Run: migrateDiffComments},
		{Version: 6, Name: "session project associations", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.CreateTable(ctx, r, `CREATE TABLE IF NOT EXISTS session_project_associations (
  session_id   TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
  project_path TEXT NOT NULL)`)
		}},
		{Version: 7, Name: "temporary workspace owner", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.AddColumn(ctx, r, "temporary_session_operations", "owner_subject", "owner_subject TEXT NOT NULL DEFAULT ''")
		}},
		{Version: 8, Name: "diff comment prompt references", Run: func(ctx context.Context, r migrate.Runner) error {
			if _, err := r.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS diff_comments_session_id_id ON diff_comments(session_id,id)`); err != nil {
				return err
			}
			return migrate.CreateTable(ctx, r, `CREATE TABLE IF NOT EXISTS diff_comment_prompts (
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  comment_id INTEGER NOT NULL,
  message_seq INTEGER NOT NULL,
  PRIMARY KEY(session_id,comment_id),
  UNIQUE(session_id,message_seq),
  FOREIGN KEY(session_id,comment_id) REFERENCES diff_comments(session_id,id) ON DELETE CASCADE,
  FOREIGN KEY(session_id,message_seq) REFERENCES messages(session_id,seq) ON DELETE CASCADE
)`)
		}},
		{Version: 9, Name: "message search fts index", Run: ensureMessageFTS},
		{Version: 10, Name: "unknown token usage", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.AddColumn(ctx, r, "sessions", "tokens_unknown", "tokens_unknown INTEGER NOT NULL DEFAULT 0")
		}},
		{Version: 11, Name: "session plans", Run: func(ctx context.Context, r migrate.Runner) error {
			for _, ddl := range planTables {
				if err := migrate.CreateTable(ctx, r, ddl); err != nil {
					return err
				}
			}
			return nil
		}},
		{Version: 12, Name: "message attachments", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.AddColumn(ctx, r, "messages", "attachments", "attachments TEXT NOT NULL DEFAULT '[]'")
		}},
		{Version: 13, Name: "approval request metadata", Run: func(ctx context.Context, r migrate.Runner) error {
			if err := migrate.AddColumn(ctx, r, "approvals", "reason_code", "reason_code TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
			return migrate.AddColumn(ctx, r, "approvals", "requested_at", "requested_at INTEGER NOT NULL DEFAULT 0")
		}},
		{Version: 14, Name: "notification classification and lifecycle", Run: func(ctx context.Context, r migrate.Runner) error {
			cols := [][2]string{
				{"category", "category TEXT NOT NULL DEFAULT ''"},
				{"severity", "severity TEXT NOT NULL DEFAULT ''"},
				{"incident_id", "incident_id TEXT NOT NULL DEFAULT ''"},
				{"opened_at", "opened_at INTEGER NOT NULL DEFAULT 0"},
				{"resolved_at", "resolved_at INTEGER NOT NULL DEFAULT 0"},
			}
			for _, col := range cols {
				if err := migrate.AddColumn(ctx, r, "notifications", col[0], col[1]); err != nil {
					return err
				}
			}
			return nil
		}},
		{Version: 15, Name: "explicit notification incident correlation", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.AddColumn(ctx, r, "notifications", "correlation_id", "correlation_id TEXT NOT NULL DEFAULT ''")
		}},
		{Version: 16, Name: "persistent inline image attachments", Run: func(ctx context.Context, r migrate.Runner) error {
			if _, err := r.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS message_inline_images (
  session_id TEXT NOT NULL,
  message_seq INTEGER NOT NULL,
  attachment_index INTEGER NOT NULL,
  attachment_path TEXT NOT NULL,
  media_type TEXT NOT NULL,
  image_data BLOB NOT NULL,
  PRIMARY KEY(session_id,message_seq,attachment_index),
  FOREIGN KEY(session_id,message_seq) REFERENCES messages(session_id,seq) ON DELETE CASCADE
)`); err != nil {
				return err
			}
			_, err := r.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS message_inline_images_path ON message_inline_images(session_id,attachment_path,message_seq)`)
			return err
		}},
		{Version: 17, Name: "message uncertain-answer metadata", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.AddColumn(ctx, r, "messages", "meta", "meta TEXT")
		}},
		{Version: 18, Name: "persisted ask_user questions", Run: func(ctx context.Context, r migrate.Runner) error {
			if err := migrate.CreateTable(ctx, r, questionTable); err != nil {
				return err
			}
			_, err := r.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS questions_session_status ON questions(session_id, status)`)
			return err
		}},
		{Version: 19, Name: "daily usage buckets", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.CreateTable(ctx, r, usageDailyTable)
		}},
		{Version: 20, Name: "session fork lineage", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.CreateTable(ctx, r, `CREATE TABLE IF NOT EXISTS session_forks (
  child_id   TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
  parent_id  TEXT NOT NULL,
  seq        INTEGER NOT NULL,
  created_at INTEGER NOT NULL)`)
		}},
		{Version: 21, Name: "push subscriptions", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.CreateTable(ctx, r, pushSubscriptionTable)
		}},
		{Version: 22, Name: "audit and orphaned logs out of the search index", Run: func(ctx context.Context, r migrate.Runner) error {
			for _, table := range []string{"search_documents", "search_ngrams", "search_index_dirty"} {
				if exists, err := migrate.TableExists(ctx, r, table); err != nil || !exists {
					return err
				}
			}
			const stale = `kind='log' AND ((id LIKE 'event:%' AND role='audit') OR (session_id<>'' AND session_id NOT IN (SELECT id FROM sessions)))`
			for _, stmt := range []string{
				// Every removed document looks up its terms by document.
				`CREATE INDEX IF NOT EXISTS search_ngrams_doc ON search_ngrams(doc_id)`,
				`DELETE FROM search_index_dirty WHERE id IN (SELECT id FROM search_documents WHERE ` + stale + `)`,
				`DELETE FROM search_documents WHERE ` + stale,
			} {
				if _, err := r.ExecContext(ctx, stmt); err != nil {
					return err
				}
			}
			return nil
		}},
		{Version: 23, Name: "folders of deleted temporary threads", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.CreateTable(ctx, r, `CREATE TABLE IF NOT EXISTS deleted_temporary_workspaces (session_id TEXT PRIMARY KEY)`)
		}},
	}
}

// deletedTemporaryUsage prefixes the usage_daily session id that keeps the usage
// of one API subject's deleted temporary threads, so it stays hidden from others.
const deletedTemporaryUsage = "deleted-temporary:"

const usageDailyTable = `CREATE TABLE IF NOT EXISTS usage_daily (
  day           TEXT NOT NULL,
  session_id    TEXT NOT NULL,
  model         TEXT NOT NULL DEFAULT '',
  input_tokens  INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  unknown       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(day, session_id, model))`

var planTables = []string{
	`CREATE TABLE IF NOT EXISTS session_plans (
  session_id         TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  version            INTEGER NOT NULL,
  summary            TEXT NOT NULL DEFAULT '',
  steps              TEXT NOT NULL DEFAULT '[]',
  files              TEXT NOT NULL DEFAULT '[]',
  verification       TEXT NOT NULL DEFAULT '[]',
  status             TEXT NOT NULL DEFAULT 'draft',
  comment            TEXT NOT NULL DEFAULT '',
  decision           TEXT NOT NULL DEFAULT '',
  decided_by         TEXT NOT NULL DEFAULT '',
  created_at         INTEGER NOT NULL,
  updated_at         INTEGER NOT NULL,
  decided_at         INTEGER NOT NULL DEFAULT 0,
  approved_after_seq INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(session_id,version))`,
	`CREATE TABLE IF NOT EXISTS session_plan_events (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  version    INTEGER NOT NULL,
  decision   TEXT NOT NULL,
  status     TEXT NOT NULL,
  comment    TEXT NOT NULL DEFAULT '',
  actor      TEXT NOT NULL DEFAULT '',
  ts         INTEGER NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS session_plan_events_session ON session_plan_events(session_id,version,id)`,
}

func ApplyManualMigrations(ctx context.Context, db *sql.DB) error {
	return migrate.Apply(ctx, db, sessionMigrations(), true)
}

var auxTables = []string{
	`CREATE TABLE IF NOT EXISTS events (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  session TEXT NOT NULL DEFAULT '',
  type    TEXT NOT NULL,
  payload TEXT NOT NULL DEFAULT '',
  ts      INTEGER NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS events_audit_session_id ON events(session, id DESC) WHERE type = 'audit'`,
	`CREATE TABLE IF NOT EXISTS approvals (
  id         TEXT PRIMARY KEY,
  run_id     TEXT NOT NULL DEFAULT '',
  session    TEXT NOT NULL DEFAULT '',
  tool       TEXT NOT NULL DEFAULT '',
  args       TEXT NOT NULL DEFAULT '',
  status     TEXT NOT NULL DEFAULT 'pending',
	  reason_code TEXT NOT NULL DEFAULT '',
	  requested_at INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0,
  decided_by TEXT NOT NULL DEFAULT '',
  decided_at INTEGER NOT NULL DEFAULT 0)`,
	`CREATE TABLE IF NOT EXISTS api_tokens (
  subject     TEXT PRIMARY KEY,
  scopes      TEXT NOT NULL DEFAULT '',
  secret_hash TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL DEFAULT 0,
  revoked_at  INTEGER NOT NULL DEFAULT 0)`,
	`CREATE TABLE IF NOT EXISTS idempotency (
  scope      TEXT NOT NULL,
  key        TEXT NOT NULL,
  req_hash   TEXT NOT NULL DEFAULT '',
  run_id     TEXT NOT NULL DEFAULT '',
  status     TEXT NOT NULL DEFAULT '',
  response   TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (scope, key))`,
	`CREATE TABLE IF NOT EXISTS notifications (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session    TEXT NOT NULL DEFAULT '',
  type       TEXT NOT NULL DEFAULT '',
  payload    TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  read_at    INTEGER NOT NULL DEFAULT 0,
  category   TEXT NOT NULL DEFAULT '',
  severity   TEXT NOT NULL DEFAULT '',
  incident_id TEXT NOT NULL DEFAULT '',
  opened_at INTEGER NOT NULL DEFAULT 0,
  resolved_at INTEGER NOT NULL DEFAULT 0)`,
	`CREATE TABLE IF NOT EXISTS errors (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session    TEXT NOT NULL DEFAULT '',
  run_id     TEXT NOT NULL DEFAULT '',
  message    TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0)`,
}

func ensureUniqueSeq(ctx context.Context, r migrate.Runner) error {
	if _, err := r.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS messages_session_seq_uniq ON messages(session_id, seq)`); err == nil {
		return nil
	}
	if _, err := r.ExecContext(ctx, `UPDATE messages SET seq = (
		SELECT rn FROM (SELECT id AS mid, ROW_NUMBER() OVER (PARTITION BY session_id ORDER BY id) - 1 AS rn FROM messages) WHERE mid = messages.id)`); err != nil {
		return err
	}
	_, err := r.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS messages_session_seq_uniq ON messages(session_id, seq)`)
	return err
}

func (s *Store) AddUsage(ctx context.Context, id string, in, out int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now()
	if _, err := tx.ExecContext(ctx,
		`UPDATE sessions SET tokens_in=tokens_in+?, tokens_out=tokens_out+?, updated_at=? WHERE id=?`,
		in, out, now.UnixMilli(), id); err != nil {
		return err
	}
	if err := addDailyUsage(ctx, tx, id, now, in, out, 0); err != nil {
		return err
	}
	return tx.Commit()
}

func addDailyUsage(ctx context.Context, tx *sql.Tx, sessionID string, now time.Time, in, out, unknown int) error {
	model := ""
	err := tx.QueryRowContext(ctx, `SELECT model FROM sessions WHERE id=?`, sessionID).Scan(&model)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO usage_daily(day, session_id, model, input_tokens, output_tokens, unknown)
		VALUES(?,?,?,?,?,?)
		ON CONFLICT(day, session_id, model) DO UPDATE SET
			input_tokens=usage_daily.input_tokens+excluded.input_tokens,
			output_tokens=usage_daily.output_tokens+excluded.output_tokens,
			unknown=usage_daily.unknown+excluded.unknown`,
		now.Format("2006-01-02"), sessionID, model, in, out, unknown)
	return err
}

func (s *Store) Usage(ctx context.Context, id string) (in, out int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT tokens_in,tokens_out FROM sessions WHERE id=?`, id).Scan(&in, &out)
	return
}

func (s *Store) TotalUsage(ctx context.Context) (in, out int, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(tokens_in),0), COALESCE(SUM(tokens_out),0) FROM sessions`).Scan(&in, &out)
	return
}

func (s *Store) AddUsageUnknown(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now()
	if _, err := tx.ExecContext(ctx,
		`UPDATE sessions SET tokens_unknown=tokens_unknown+1, updated_at=? WHERE id=?`,
		now.UnixMilli(), id); err != nil {
		return err
	}
	if err := addDailyUsage(ctx, tx, id, now, 0, 0, 1); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) UsageUnknown(ctx context.Context, id string) (n int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT tokens_unknown FROM sessions WHERE id=?`, id).Scan(&n)
	return
}

type UsageModelTotals struct {
	Model        string
	InputTokens  int64
	OutputTokens int64
	Unknown      int64
	Runs         int64
}

type UsageTotals struct {
	InputTokens  int64
	OutputTokens int64
	Unknown      int64
	Runs         int64
	Models       []UsageModelTotals
}

func (s *Store) UsageTotals(ctx context.Context, sessionID string, since int64) (UsageTotals, error) {
	return s.usageTotals(ctx, sessionID, since, "", false)
}

func (s *Store) UsageTotalsForSubject(ctx context.Context, sessionID, subject string, since int64) (UsageTotals, error) {
	return s.usageTotals(ctx, sessionID, since, subject, true)
}

func (s *Store) usageTotals(ctx context.Context, sessionID string, since int64, subject string, subjectScoped bool) (UsageTotals, error) {
	var where []string
	var args []any
	if sessionID != "" {
		where = append(where, "id=?")
		args = append(args, sessionID)
	}
	if subjectScoped {
		where = append(where, `NOT EXISTS (
			SELECT 1 FROM temporary_session_operations tso
			WHERE tso.session_id=sessions.id AND (COALESCE(tso.owner_subject,'')<>? OR ?='')
		)`)
		args = append(args, subject, subject)
	}
	if since > 0 {
		where = append(where, "updated_at>=?")
		args = append(args, since)
	}
	query := `SELECT COALESCE(model,''), COALESCE(SUM(tokens_in),0), COALESCE(SUM(tokens_out),0), COALESCE(SUM(tokens_unknown),0) FROM sessions`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " GROUP BY COALESCE(model,'') ORDER BY COALESCE(model,'')"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return UsageTotals{}, err
	}
	defer rows.Close()
	byModel := map[string]*UsageModelTotals{}
	var total UsageTotals
	found := false
	for rows.Next() {
		var m UsageModelTotals
		if err := rows.Scan(&m.Model, &m.InputTokens, &m.OutputTokens, &m.Unknown); err != nil {
			return UsageTotals{}, err
		}
		found = true
		total.InputTokens += m.InputTokens
		total.OutputTokens += m.OutputTokens
		total.Unknown += m.Unknown
		copy := m
		byModel[m.Model] = &copy
	}
	if err := rows.Err(); err != nil {
		return UsageTotals{}, err
	}
	if sessionID != "" && !found {
		return UsageTotals{}, sql.ErrNoRows
	}

	hasRun, err := migrate.TableExists(ctx, s.db, "run")
	if err != nil {
		return UsageTotals{}, err
	}
	if hasRun {
		var runWhere []string
		var runArgs []any
		runWhere = append(runWhere, "COALESCE(r.kind,'agent')!='job'")
		if sessionID != "" {
			runWhere = append(runWhere, "r.session_id=?")
			runArgs = append(runArgs, sessionID)
		}
		if subjectScoped {
			runWhere = append(runWhere, `EXISTS (
				SELECT 1 FROM sessions visible_session
				WHERE visible_session.id=r.session_id AND NOT EXISTS (
					SELECT 1 FROM temporary_session_operations tso
					WHERE tso.session_id=visible_session.id AND (COALESCE(tso.owner_subject,'')<>? OR ?='')
				)
			)`)
			runArgs = append(runArgs, subject, subject)
		}
		if since > 0 {
			runWhere = append(runWhere, "r.time_created>=?")
			runArgs = append(runArgs, since)
		}
		runQuery := `SELECT COALESCE(s.model,''), COUNT(*) FROM run r LEFT JOIN sessions s ON s.id=r.session_id WHERE ` +
			strings.Join(runWhere, " AND ") + ` GROUP BY COALESCE(s.model,'')`
		runRows, err := s.db.QueryContext(ctx, runQuery, runArgs...)
		if err != nil {
			return UsageTotals{}, err
		}
		defer runRows.Close()
		for runRows.Next() {
			var model string
			var n int64
			if err := runRows.Scan(&model, &n); err != nil {
				return UsageTotals{}, err
			}
			m, ok := byModel[model]
			if !ok {
				m = &UsageModelTotals{Model: model}
				byModel[model] = m
			}
			m.Runs += n
			total.Runs += n
		}
		if err := runRows.Err(); err != nil {
			return UsageTotals{}, err
		}
	}

	total.Models = make([]UsageModelTotals, 0, len(byModel))
	for _, m := range byModel {
		total.Models = append(total.Models, *m)
	}
	sort.Slice(total.Models, func(i, j int) bool { return total.Models[i].Model < total.Models[j].Model })
	return total, nil
}

type DailyUsageRow struct {
	Day          string
	Model        string
	InputTokens  int64
	OutputTokens int64
	Unknown      int64
}

func (s *Store) DailyUsage(ctx context.Context, sinceDay, subject string, subjectScoped bool) ([]DailyUsageRow, error) {
	var where []string
	var args []any
	if sinceDay != "" {
		where = append(where, "ud.day>=?")
		args = append(args, sinceDay)
	}
	if subjectScoped {
		where = append(where, `NOT EXISTS (
			SELECT 1 FROM temporary_session_operations tso
			WHERE tso.session_id=ud.session_id AND (COALESCE(tso.owner_subject,'')<>? OR ?='')
		) AND (ud.session_id NOT LIKE '`+deletedTemporaryUsage+`%' OR (?<>'' AND ud.session_id='`+deletedTemporaryUsage+`'||?))`)
		args = append(args, subject, subject, subject, subject)
	}
	query := `SELECT ud.day, ud.model, COALESCE(SUM(ud.input_tokens),0), COALESCE(SUM(ud.output_tokens),0), COALESCE(SUM(ud.unknown),0)
		FROM usage_daily ud LEFT JOIN sessions s ON s.id=ud.session_id`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " GROUP BY ud.day, ud.model ORDER BY ud.day, ud.model"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DailyUsageRow{}
	for rows.Next() {
		var r DailyUsageRow
		if err := rows.Scan(&r.Day, &r.Model, &r.InputTokens, &r.OutputTokens, &r.Unknown); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) RecordingSince(ctx context.Context, subject string, subjectScoped bool) (string, error) {
	query := `SELECT COALESCE(MIN(ud.day),'') FROM usage_daily ud LEFT JOIN sessions s ON s.id=ud.session_id`
	var args []any
	if subjectScoped {
		query += ` WHERE NOT EXISTS (
			SELECT 1 FROM temporary_session_operations tso
			WHERE tso.session_id=ud.session_id AND (COALESCE(tso.owner_subject,'')<>? OR ?='')
		) AND (ud.session_id NOT LIKE '` + deletedTemporaryUsage + `%' OR (?<>'' AND ud.session_id='` + deletedTemporaryUsage + `'||?))`
		args = append(args, subject, subject, subject, subject)
	}
	var day string
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&day)
	return day, err
}

type Hit struct {
	SessionID string
	Seq       int
	Role      string
	Snippet   string
}

type SearchOptions struct {
	SessionID string
	Role      string
	Since     int64
	Limit     int
}

func (s *Store) SearchFiltered(ctx context.Context, query string, opts SearchOptions) ([]Hit, error) {
	if opts.Limit <= 0 {
		opts.Limit = 50
	}
	where := []string{`content LIKE ? ESCAPE '\'`}
	args := []any{"%" + escapeLike(query) + "%"}
	if opts.SessionID != "" {
		where = append(where, "session_id = ?")
		args = append(args, opts.SessionID)
	}
	if opts.Role != "" {
		where = append(where, "role = ?")
		args = append(args, opts.Role)
	}
	if opts.Since > 0 {
		where = append(where, "created_at >= ?")
		args = append(args, opts.Since)
	}
	args = append(args, opts.Limit)
	rows, err := s.db.QueryContext(ctx,
		`SELECT session_id, seq, role, content FROM messages WHERE `+strings.Join(where, " AND ")+` ORDER BY session_id, seq LIMIT ?`,
		args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Hit
	for rows.Next() {
		var h Hit
		var content string
		if err := rows.Scan(&h.SessionID, &h.Seq, &h.Role, &content); err != nil {
			return nil, err
		}
		h.Snippet = snippet(content, query)
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) Search(ctx context.Context, query string, limit int) ([]Hit, error) {
	return s.SearchFiltered(ctx, query, SearchOptions{Limit: limit})
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func snippet(content, query string) string {
	line := content
	if idx := strings.Index(strings.ToLower(content), strings.ToLower(query)); idx >= 0 {
		start := idx - 30
		if start < 0 {
			start = 0
		}
		end := idx + len(query) + 60
		if end > len(content) {
			end = len(content)
		}
		line = content[start:end]
	}
	line = strings.ReplaceAll(line, "\n", " ")
	if len(line) > 200 {
		line = line[:200]
	}
	return line
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "ses_" + hex.EncodeToString(b)
}

func (s *Store) CreateSession(ctx context.Context, title, cwd, model string) (string, error) {
	id := newID()
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions(id,title,cwd,model,created_at,updated_at) VALUES(?,?,?,?,?,?)`,
		id, title, cwd, model, now, now)
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) CreateProjectSession(ctx context.Context, title, cwd, model string) (string, error) {
	if cwd == "" {
		return "", errors.New("project workspace is required")
	}
	id := newID()
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO sessions(id,title,cwd,model,created_at,updated_at) VALUES(?,?,?,?,?,?)`, id, title, cwd, model, now, now); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO projects(path,name,favorite,created_at,last_used) VALUES(?,?,0,?,?)
		 ON CONFLICT(path) DO UPDATE SET last_used=excluded.last_used`, cwd, "", now, now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

var ErrTemporarySessionRequestMismatch = errors.New("temporary session operation was reused with different input")
var ErrTemporarySessionOwnerMismatch = errors.New("temporary session operation belongs to another API subject")

func (s *Store) CreateTemporarySession(ctx context.Context, operationHash, requestHash, root, title, model, ownerSubject string) (Session, error) {
	if operationHash == "" || requestHash == "" || root == "" {
		return Session{}, errors.New("temporary session identity is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	var existingHash, existingID, existingOwner string
	err = tx.QueryRowContext(ctx, `SELECT request_hash,session_id,owner_subject FROM temporary_session_operations WHERE operation_hash=?`, operationHash).Scan(&existingHash, &existingID, &existingOwner)
	if err == nil {
		if existingHash != requestHash {
			return Session{}, ErrTemporarySessionRequestMismatch
		}
		if existingOwner != ownerSubject && !(existingOwner == "" && ownerSubject == "admin") {
			return Session{}, ErrTemporarySessionOwnerMismatch
		}
		var sess Session
		err = tx.QueryRowContext(ctx, `SELECT id,title,cwd,model,mode,pinned,archived,tokens_in,tokens_out,created_at,updated_at FROM sessions WHERE id=?`, existingID).Scan(&sess.ID, &sess.Title, &sess.CWD, &sess.Model, &sess.Mode, &sess.Pinned, &sess.Archived, &sess.TokensIn, &sess.TokensOut, &sess.CreatedAt, &sess.UpdatedAt)
		if err != nil {
			return Session{}, err
		}
		return sess, tx.Commit()
	}
	if err != sql.ErrNoRows {
		return Session{}, err
	}
	id := newID()
	now := time.Now().UnixMilli()
	cwd := filepath.Join(root, id)
	if _, err = tx.ExecContext(ctx, `INSERT INTO sessions(id,title,cwd,model,created_at,updated_at) VALUES(?,?,?,?,?,?)`, id, title, cwd, model, now, now); err != nil {
		return Session{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO temporary_session_operations(operation_hash,request_hash,session_id,owner_subject) VALUES(?,?,?,?)`, operationHash, requestHash, id, ownerSubject); err != nil {
		return Session{}, err
	}
	if err = tx.Commit(); err != nil {
		return Session{}, err
	}
	return Session{ID: id, Title: title, CWD: cwd, Model: model, CreatedAt: now, UpdatedAt: now}, nil
}

func (s *Store) GetTemporarySessionByOperation(ctx context.Context, operationHash string) (*Session, error) {
	var id string
	if err := s.db.QueryRowContext(ctx, `SELECT session_id FROM temporary_session_operations WHERE operation_hash=?`, operationHash).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	var sess Session
	err := s.db.QueryRowContext(ctx, `SELECT id,title,cwd,model,mode,pinned,archived,tokens_in,tokens_out,created_at,updated_at FROM sessions WHERE id=?`, id).Scan(&sess.ID, &sess.Title, &sess.CWD, &sess.Model, &sess.Mode, &sess.Pinned, &sess.Archived, &sess.TokensIn, &sess.TokensOut, &sess.CreatedAt, &sess.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *Store) SetSessionMode(ctx context.Context, id, mode string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET mode=? WHERE id=?`, mode, id)
	return err
}

func (s *Store) GetSession(ctx context.Context, id string) (*Session, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,title,cwd,model,mode,pinned,archived,tokens_in,tokens_out,created_at,updated_at FROM sessions WHERE id=?`, id)
	var sess Session
	if err := row.Scan(&sess.ID, &sess.Title, &sess.CWD, &sess.Model, &sess.Mode, &sess.Pinned, &sess.Archived, &sess.TokensIn, &sess.TokensOut, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *Store) TemporaryWorkspaceOwner(ctx context.Context, cwd string) (string, bool, error) {
	resolvedCWD, err := resolveWorkspacePath(cwd)
	if err != nil {
		return "", false, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT s.id,s.cwd FROM sessions s JOIN temporary_session_operations o ON o.session_id=s.id`)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	owner := ""
	for rows.Next() {
		var sessionID, workspace string
		if err := rows.Scan(&sessionID, &workspace); err != nil {
			return "", false, err
		}
		resolvedWorkspace, err := resolveWorkspacePath(workspace)
		if err != nil {
			return "", false, err
		}
		if !workspacePathWithin(resolvedWorkspace, resolvedCWD) {
			continue
		}
		if owner != "" && owner != sessionID {
			return "", true, errors.New("temporary workspace path has multiple owners")
		}
		owner = sessionID
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	return owner, owner != "", nil
}

func sameWorkspacePath(left, right string) bool {
	leftResolved, leftErr := resolveWorkspacePath(left)
	rightResolved, rightErr := resolveWorkspacePath(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	if leftResolved == rightResolved {
		return true
	}
	leftInfo, leftErr := os.Stat(leftResolved)
	rightInfo, rightErr := os.Stat(rightResolved)
	if leftErr == nil && rightErr == nil {
		return os.SameFile(leftInfo, rightInfo)
	}
	return runtime.GOOS == "windows" && strings.EqualFold(leftResolved, rightResolved)
}

func resolveWorkspacePath(path string) (string, error) {
	if path == "" {
		return "", errors.New("workspace path is empty")
	}
	path = filepath.FromSlash(path)
	volume := filepath.VolumeName(path)
	if !filepath.IsAbs(path) {
		if volume != "" {
			return "", errors.New("drive-relative workspace path is not supported")
		}
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = cwd + string(filepath.Separator) + path
		volume = filepath.VolumeName(path)
	} else if runtime.GOOS == "windows" && volume == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = filepath.VolumeName(cwd) + path
		volume = filepath.VolumeName(path)
	}
	root := string(filepath.Separator)
	if volume != "" {
		root = volume + string(filepath.Separator)
	}
	rest := strings.TrimLeft(path[len(volume):], string(filepath.Separator))
	current := root
	missing := make([]string, 0)
	for _, part := range strings.Split(rest, string(filepath.Separator)) {
		switch part {
		case "", ".":
			continue
		case "..":
			if len(missing) > 0 {
				missing = missing[:len(missing)-1]
			} else {
				current = filepath.Dir(current)
			}
		default:
			if len(missing) > 0 {
				missing = append(missing, part)
				continue
			}
			resolved, err := resolveExistingWorkspacePath(filepath.Join(current, part))
			if err == nil {
				current = filepath.Clean(resolved)
				continue
			}
			if errors.Is(err, os.ErrNotExist) {
				missing = append(missing, part)
				continue
			}
			return "", err
		}
	}
	for _, part := range missing {
		current = filepath.Join(current, part)
	}
	return filepath.Clean(current), nil
}

func workspacePathWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func (s *Store) IsTemporaryWorkspaceRoot(ctx context.Context, sessionID, cwd string) (bool, error) {
	var workspace string
	err := s.db.QueryRowContext(ctx, `SELECT s.cwd FROM sessions s JOIN temporary_session_operations o ON o.session_id=s.id WHERE s.id=?`, sessionID).Scan(&workspace)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return sameWorkspacePath(workspace, cwd), nil
}

func (s *Store) TemporaryWorkspaceSubject(ctx context.Context, sessionID string) (string, error) {
	var subject string
	err := s.db.QueryRowContext(ctx, `SELECT owner_subject FROM temporary_session_operations WHERE session_id=?`, sessionID).Scan(&subject)
	return subject, err
}

func (s *Store) IsTemporarySession(ctx context.Context, sessionID string) (bool, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM temporary_session_operations WHERE session_id=?`, sessionID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) ListSessionIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM sessions`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// DeletedSessionIDs returns the ids that no longer have a thread. A purge can leave out
// a thread that changed after the caller listed it.
func (s *Store) DeletedSessionIDs(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	known, err := s.ListSessionIDs(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		if !known[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// DeletedTemporaryWorkspaceIDs lists the deleted temporary threads of this database whose folder may
// still be there. Another database can keep its folders in the same place, so a folder that this
// database never had is not in the list.
func (s *Store) DeletedTemporaryWorkspaceIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT session_id FROM (
		SELECT session_id FROM deleted_temporary_workspaces UNION SELECT session_id FROM temporary_session_operations
	) WHERE session_id NOT IN (SELECT id FROM sessions)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Store) ForgetDeletedTemporaryWorkspace(ctx context.Context, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM deleted_temporary_workspaces WHERE session_id=?`, sessionID)
	return err
}

func (s *Store) TemporarySessionIDsInTrash(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.session_id FROM temporary_session_operations o JOIN trashed_sessions t ON t.session_id=o.session_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) TemporarySessionIDsBefore(ctx context.Context, before int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.session_id FROM temporary_session_operations o JOIN sessions s ON s.id=o.session_id WHERE s.updated_at < ?`, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) InsertSession(ctx context.Context, sess Session) (string, error) {
	id := newID()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions(id,title,cwd,model,mode,tokens_in,tokens_out,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		id, sess.Title, sess.CWD, sess.Model, sess.Mode, sess.TokensIn, sess.TokensOut, sess.CreatedAt, sess.UpdatedAt)
	if err != nil {
		return "", err
	}
	if sess.CWD != "" {
		if err := s.UpsertProject(ctx, sess.CWD, ""); err != nil {
			return "", err
		}
	}
	return id, nil
}

func (s *Store) SetTitle(ctx context.Context, id, title string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET title=?, updated_at=? WHERE id=?`, title, time.Now().UnixMilli(), id)
	return err
}

func (s *Store) UpdateSessionMeta(ctx context.Context, id string, title, model *string, pinned, archived *bool) error {
	var sets []string
	var args []any
	if title != nil {
		sets = append(sets, "title=?")
		args = append(args, *title)
	}
	if model != nil {
		sets = append(sets, "model=?")
		args = append(args, *model)
	}
	if pinned != nil {
		v := 0
		if *pinned {
			v = 1
		}
		sets = append(sets, "pinned=?")
		args = append(args, v)
	}
	if archived != nil {
		v := 0
		if *archived {
			v = 1
		}
		sets = append(sets, "archived=?")
		args = append(args, v)
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at=?")
	args = append(args, time.Now().UnixMilli(), id)
	res, err := s.db.ExecContext(ctx, "UPDATE sessions SET "+strings.Join(sets, ", ")+" WHERE id=?", args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSessionNotFound
	}
	return nil
}

func (s *Store) PinSessionModels(ctx context.Context, providerID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET model = ? || '::' || model WHERE model <> '' AND instr(model, '::') = 0`, providerID)
	return err
}

func (s *Store) SetPinned(ctx context.Context, id string, pinned bool) error {
	v := 0
	if pinned {
		v = 1
	}
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET pinned=? WHERE id=?`, v, id)
	return err
}

func (s *Store) SetArchived(ctx context.Context, id string, archived bool) error {
	v := 0
	if archived {
		v = 1
	}
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET archived=? WHERE id=?`, v, id)
	return err
}

func (s *Store) ListSessions(ctx context.Context) ([]Session, error) {
	return s.querySessions(ctx, `WHERE archived=0 AND id NOT IN (SELECT session_id FROM trashed_sessions)`)
}

func (s *Store) ListSessionsPage(ctx context.Context, limit, offset int) ([]Session, error) {
	return s.listSessionsPage(ctx, limit, offset, "", false)
}

func (s *Store) ListSessionsPageForSubject(ctx context.Context, limit, offset int, subject string) ([]Session, error) {
	return s.listSessionsPage(ctx, limit, offset, subject, true)
}

func (s *Store) listSessionsPage(ctx context.Context, limit, offset int, subject string, filterTemporary bool) ([]Session, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	query := `SELECT id,title,cwd,model,mode,pinned,archived,tokens_in,tokens_out,created_at,updated_at FROM sessions
		 WHERE archived=0 AND id NOT IN (SELECT session_id FROM trashed_sessions)`
	args := []any{}
	if filterTemporary {
		query += ` AND (id NOT IN (SELECT session_id FROM temporary_session_operations) OR id IN (SELECT session_id FROM temporary_session_operations WHERE owner_subject=?))`
		args = append(args, subject)
	}
	query += ` ORDER BY pinned DESC, updated_at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var se Session
		if err := rows.Scan(&se.ID, &se.Title, &se.CWD, &se.Model, &se.Mode, &se.Pinned, &se.Archived, &se.TokensIn, &se.TokensOut, &se.CreatedAt, &se.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, se)
	}
	return out, rows.Err()
}

func (s *Store) ListArchivedSessions(ctx context.Context) ([]Session, error) {
	return s.querySessions(ctx, `WHERE archived=1 AND id NOT IN (SELECT session_id FROM trashed_sessions)`)
}

func (s *Store) ListArchivedSessionsForSubject(ctx context.Context, subject string) ([]Session, error) {
	return s.querySessionsForSubject(ctx, `WHERE archived=1 AND id NOT IN (SELECT session_id FROM trashed_sessions)
		AND (id NOT IN (SELECT session_id FROM temporary_session_operations) OR id IN (SELECT session_id FROM temporary_session_operations WHERE owner_subject=?))`, subject)
}

func (s *Store) querySessions(ctx context.Context, where string) ([]Session, error) {
	return s.querySessionsWithArgs(ctx, where)
}

func (s *Store) querySessionsForSubject(ctx context.Context, where, subject string) ([]Session, error) {
	return s.querySessionsWithArgs(ctx, where, subject)
}

func (s *Store) querySessionsWithArgs(ctx context.Context, where string, args ...any) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,title,cwd,model,mode,pinned,archived,tokens_in,tokens_out,created_at,updated_at FROM sessions `+where+` ORDER BY pinned DESC, updated_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.Title, &sess.CWD, &sess.Model, &sess.Mode, &sess.Pinned, &sess.Archived, &sess.TokensIn, &sess.TokensOut, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *Store) AppendMessages(ctx context.Context, sessionID string, msgs []provider.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := appendMessagesTx(ctx, tx, sessionID, msgs); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET updated_at=? WHERE id=?`, time.Now().UnixMilli(), sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) AppendMessagesWithDisplayImages(ctx context.Context, sessionID string, msgs []provider.Message, previews []DisplayImageAttachment) error {
	if len(previews) == 0 {
		return s.AppendMessages(ctx, sessionID, msgs)
	}
	if len(previews) > 4 {
		return fmt.Errorf("at most 4 display previews can be attached to one message")
	}
	userIndex := -1
	for i, message := range msgs {
		if message.Role == provider.RoleUser {
			userIndex = i
			break
		}
	}
	if userIndex < 0 || len(msgs) == 0 {
		return fmt.Errorf("display previews require a persisted user message")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := appendMessagesTx(ctx, tx, sessionID, msgs); err != nil {
		return err
	}
	var last int
	if err := tx.QueryRowContext(ctx, `SELECT MAX(seq) FROM messages WHERE session_id=?`, sessionID).Scan(&last); err != nil {
		return err
	}
	seq := last - len(msgs) + 1 + userIndex
	var rawAttachments string
	if err := tx.QueryRowContext(ctx, `SELECT attachments FROM messages WHERE session_id=? AND seq=?`, sessionID, seq).Scan(&rawAttachments); err != nil {
		return err
	}
	var attachments []string
	if rawAttachments != "" {
		if err := json.Unmarshal([]byte(rawAttachments), &attachments); err != nil {
			return fmt.Errorf("decode message attachments: %w", err)
		}
	}
	totalBytes := 0
	for _, preview := range previews {
		if !strings.HasPrefix(preview.Path, "browser-preview/") || strings.Contains(preview.Path, "..") {
			return fmt.Errorf("display preview path is invalid")
		}
		if !provider.AllowedImageType(preview.MediaType) || len(preview.Data) == 0 || len(preview.Data) > provider.MaxImageBytes {
			return fmt.Errorf("display preview is outside the accepted size or media type")
		}
		totalBytes += len(preview.Data)
		if totalBytes > 20<<20 {
			return fmt.Errorf("display previews exceed the 20 MiB combined limit")
		}
		index := len(attachments)
		attachments = append(attachments, preview.Path)
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_inline_images(session_id,message_seq,attachment_index,attachment_path,media_type,image_data) VALUES(?,?,?,?,?,?)`,
			sessionID, seq, index, preview.Path, preview.MediaType, preview.Data); err != nil {
			return err
		}
	}
	encoded, err := json.Marshal(attachments)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET attachments=? WHERE session_id=? AND seq=?`, string(encoded), sessionID, seq); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET updated_at=? WHERE id=?`, time.Now().UnixMilli(), sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

func appendMessagesTx(ctx context.Context, tx *sql.Tx, sessionID string, msgs []provider.Message) error {
	return appendMessagesTxWithTimes(ctx, tx, sessionID, msgs, nil)
}

func appendMessagesTxWithTimes(ctx context.Context, tx *sql.Tx, sessionID string, msgs []provider.Message, createdAt []int64) error {
	if len(msgs) == 0 {
		if len(createdAt) != 0 {
			return fmt.Errorf("message timestamps provided without messages")
		}
		return nil
	}
	if len(createdAt) != 0 && len(createdAt) != len(msgs) {
		return fmt.Errorf("message timestamp count does not match message count")
	}
	var base int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq)+1,0) FROM messages WHERE session_id=?`, sessionID).Scan(&base); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for i, m := range msgs {
		messageTime := now
		if len(createdAt) > 0 {
			messageTime = createdAt[i]
		}
		toolCalls := ""
		if len(m.ToolCalls) > 0 {
			if b, err := json.Marshal(m.ToolCalls); err == nil {
				toolCalls = string(b)
			}
		}
		attachments := "[]"
		if len(m.Attachments) > 0 {
			if b, err := json.Marshal(m.Attachments); err == nil {
				attachments = string(b)
			}
		}
		var meta any
		if m.Meta != nil {
			if b, err := json.Marshal(m.Meta); err == nil {
				meta = string(b)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO messages(session_id,seq,role,content,tool_calls,tool_call_id,name,attachments,meta,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			sessionID, base+i, string(m.Role), m.Content, toolCalls, m.ToolCallID, m.Name, attachments, meta, messageTime); err != nil {
			return err
		}
		if err := insertInlineMessageImages(ctx, tx, sessionID, base+i, m); err != nil {
			return err
		}
	}
	return nil
}

func insertInlineMessageImages(ctx context.Context, tx *sql.Tx, sessionID string, seq int, message provider.Message) error {
	attachmentIndex := 0
	for _, part := range message.Parts {
		if part.Type != provider.PartImageBase64 {
			continue
		}
		if attachmentIndex < len(message.Attachments) && strings.HasPrefix(message.Attachments[attachmentIndex], "browser-upload/") {
			imageData, err := base64.StdEncoding.DecodeString(part.Data)
			if err != nil {
				return fmt.Errorf("decode inline image attachment: %w", err)
			}
			if len(imageData) > provider.MaxImageBytes || !provider.AllowedImageType(part.MediaType) {
				return fmt.Errorf("inline image attachment is outside the accepted size or media type")
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO message_inline_images(session_id,message_seq,attachment_index,attachment_path,media_type,image_data) VALUES(?,?,?,?,?,?)`,
				sessionID, seq, attachmentIndex, message.Attachments[attachmentIndex], part.MediaType, imageData); err != nil {
				return err
			}
		}
		attachmentIndex++
	}
	return nil
}

func (s *Store) InlineImageByPath(ctx context.Context, sessionID, attachmentPath string) (mediaType string, data []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT media_type,image_data FROM message_inline_images WHERE session_id=? AND attachment_path=? ORDER BY message_seq DESC,attachment_index DESC LIMIT 1`,
		sessionID, attachmentPath).Scan(&mediaType, &data)
	if err == sql.ErrNoRows {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	return mediaType, data, nil
}

func agentID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "agt_" + hex.EncodeToString(b)
}

func (s *Store) CreateAgent(ctx context.Context, name, model, cwd, mode, system string) (string, error) {
	id := agentID()
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO agents(id,name,model,cwd,mode,system,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		id, name, model, cwd, mode, system, now, now)
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) ListAgents(ctx context.Context) ([]AgentDef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,model,cwd,mode,system,created_at,updated_at FROM agents ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentDef
	for rows.Next() {
		var a AgentDef
		if err := rows.Scan(&a.ID, &a.Name, &a.Model, &a.CWD, &a.Mode, &a.System, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

var ErrAgentNotFound = errors.New("agent not found")

var ErrAgentConflict = errors.New("agent changed since it was read")

var ErrSessionNotFound = errors.New("session not found")

func (s *Store) GetAgent(ctx context.Context, name string) (*AgentDef, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,name,model,cwd,mode,system,created_at,updated_at FROM agents WHERE name=?`, name)
	var a AgentDef
	if err := row.Scan(&a.ID, &a.Name, &a.Model, &a.CWD, &a.Mode, &a.System, &a.CreatedAt, &a.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("agent %q: %w", name, ErrAgentNotFound)
		}
		return nil, err
	}
	return &a, nil
}

func (s *Store) UpdateAgent(ctx context.Context, name, model, cwd, mode, system string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE agents SET model=?,cwd=?,mode=?,system=?,updated_at=MAX(?,updated_at+1) WHERE name=?`,
		model, cwd, mode, system, time.Now().UnixMilli(), name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("agent %q: %w", name, ErrAgentNotFound)
	}
	return nil
}

func (s *Store) UpdateAgentIfMatch(ctx context.Context, name, model, cwd, mode, system string, expectedUpdatedAt int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE agents SET model=?,cwd=?,mode=?,system=?,updated_at=MAX(?,updated_at+1) WHERE name=? AND updated_at=?`,
		model, cwd, mode, system, time.Now().UnixMilli(), name, expectedUpdatedAt)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetAgent(ctx, name); err != nil {
			return err
		}
		return ErrAgentConflict
	}
	return nil
}

func (s *Store) DeleteAgent(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM agents WHERE name=?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("agent %q: %w", name, ErrAgentNotFound)
	}
	return nil
}

func (s *Store) DeleteSession(ctx context.Context, id string) (int64, error) {
	if strings.TrimSpace(id) == "" {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := refuseActiveTx(ctx, tx, []string{id}); err != nil {
		return 0, err
	}
	n, err := purgeSessionsTx(ctx, tx, []string{id})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) HasActiveRun(ctx context.Context, sessionID string) (bool, error) {
	exists, err := migrate.TableExists(ctx, s.db, "run")
	if err != nil || !exists {
		return false, err
	}
	var active int
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run WHERE session_id=? AND status IN ('pending','running'))`, sessionID).Scan(&active)
	return active != 0, err
}

func (s *Store) SetTrashed(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := refuseActiveTx(ctx, tx, []string{id}); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO trashed_sessions(session_id,trashed_at) SELECT id, ? FROM sessions WHERE id=?`,
		time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSessionNotFound
	}
	return tx.Commit()
}

func (s *Store) Untrash(ctx context.Context, id string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM trashed_sessions WHERE session_id=?`, id)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Store) ListTrashedSessions(ctx context.Context) ([]Session, error) {
	return s.querySessions(ctx, `WHERE id IN (SELECT session_id FROM trashed_sessions)`)
}

func (s *Store) ListTrashedSessionsForSubject(ctx context.Context, subject string) ([]Session, error) {
	return s.querySessionsForSubject(ctx, `WHERE id IN (SELECT session_id FROM trashed_sessions)
		AND (id NOT IN (SELECT session_id FROM temporary_session_operations) OR id IN (SELECT session_id FROM temporary_session_operations WHERE owner_subject=?))`, subject)
}

func (s *Store) PurgeTrashed(ctx context.Context) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	ids, err := queryStringIDs(ctx, tx, `SELECT session_id FROM trashed_sessions`)
	if err != nil {
		return 0, err
	}
	if err := refuseActiveTx(ctx, tx, ids); err != nil {
		return 0, err
	}
	n, err := purgeSessionsTx(ctx, tx, ids)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM trashed_sessions`); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) PurgeSessionsBefore(ctx context.Context, before int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	ids, err := queryStringIDs(ctx, tx, `SELECT id FROM sessions WHERE updated_at < ?`, before)
	if err != nil {
		return 0, err
	}
	if err := refuseActiveTx(ctx, tx, ids); err != nil {
		return 0, err
	}
	n, err := purgeSessionsTx(ctx, tx, ids)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM trashed_sessions WHERE session_id NOT IN (SELECT id FROM sessions)`); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// purgeChunk keeps one statement far below SQLite's limit of 32,766 bound values.
const purgeChunk = 5000

func purgeSessionsTx(ctx context.Context, tx *sql.Tx, ids []string) (int64, error) {
	ids = uniqueStrings(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	if len(ids) > purgeChunk {
		var total int64
		for chunk := range slices.Chunk(ids, purgeChunk) {
			n, err := purgeSessionsTx(ctx, tx, chunk)
			if err != nil {
				return 0, err
			}
			total += n
		}
		return total, nil
	}
	marks := sqlPlaceholders(len(ids))
	inArgs := stringArgs(ids)

	hasRun, err := tableExistsTx(ctx, tx, "run")
	if err != nil {
		return 0, err
	}
	if hasRun {
		// The runs are looked up inside the statement: a thread can have more runs than SQLite takes as bound values.
		runs := `SELECT id FROM run WHERE session_id IN (` + marks + `)`
		for _, stmt := range []struct {
			table string
			query string
		}{
			{"tool_intent", `DELETE FROM tool_intent WHERE run_id IN (` + runs + `)`},
			{"process_lease", `DELETE FROM process_lease WHERE run_id IN (` + runs + `)`},
			{"run_stop", `DELETE FROM run_stop WHERE run_id IN (` + runs + `)`},
			{"run_resume", `DELETE FROM run_resume WHERE source_run_id IN (` + runs + `) OR resumed_run_id IN (` + runs + `)`},
			{"run_retry", `DELETE FROM run_retry WHERE source_run_id IN (` + runs + `) OR retried_run_id IN (` + runs + `)`},
		} {
			exists, err := tableExistsTx(ctx, tx, stmt.table)
			if err != nil {
				return 0, err
			}
			if !exists {
				continue
			}
			args := inArgs
			if stmt.table == "run_resume" || stmt.table == "run_retry" {
				args = append(append([]any{}, inArgs...), inArgs...)
			}
			if _, err := tx.ExecContext(ctx, stmt.query, args...); err != nil {
				return 0, err
			}
		}
	}
	if exists, err := tableExistsTx(ctx, tx, "tool_intent"); err != nil {
		return 0, err
	} else if exists {
		if _, err := tx.ExecContext(ctx, `DELETE FROM tool_intent WHERE session_id IN (`+marks+`)`, inArgs...); err != nil {
			return 0, err
		}
	}
	if hasRun {
		if _, err := tx.ExecContext(ctx, `DELETE FROM run WHERE session_id IN (`+marks+`)`, inArgs...); err != nil {
			return 0, err
		}
	}
	for _, table := range []string{"checkpoints", "schedules"} {
		exists, err := tableExistsTx(ctx, tx, table)
		if err != nil {
			return 0, err
		}
		if !exists {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE session_id IN (`+marks+`)`, inArgs...); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE session IN (`+marks+`) AND type<>'audit'`, inArgs...); err != nil {
		return 0, err
	}
	for _, stmt := range []string{
		`DELETE FROM approvals WHERE session IN (` + marks + `)`,
		`DELETE FROM errors WHERE session IN (` + marks + `)`,
		`DELETE FROM notifications WHERE session IN (` + marks + `)`,
		`DELETE FROM questions WHERE session_id IN (` + marks + `)`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, inArgs...); err != nil {
			return 0, err
		}
	}
	if err := mergeUsageDailyTx(ctx, tx, marks, inArgs); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id IN (`+marks+`)`, inArgs...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := rememberTemporaryWorkspacesTx(ctx, tx, `session_id IN (`+marks+`)`, inArgs...); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM temporary_session_operations WHERE session_id IN (`+marks+`)`, inArgs...); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM trashed_sessions WHERE session_id IN (`+marks+`)`, inArgs...); err != nil {
		return 0, err
	}
	return n, nil
}

// rememberTemporaryWorkspacesTx keeps the ids of temporary threads that are about to go, until their folders are gone too.
func rememberTemporaryWorkspacesTx(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO deleted_temporary_workspaces(session_id) SELECT session_id FROM temporary_session_operations WHERE `+where, args...)
	return err
}

func mergeUsageDailyTx(ctx context.Context, tx *sql.Tx, marks string, args []any) error {
	if _, err := tx.ExecContext(ctx, `
INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown)
SELECT ud.day,CASE WHEN tso.session_id IS NULL THEN '' ELSE '`+deletedTemporaryUsage+`'||COALESCE(tso.owner_subject,'') END AS kept,
 ud.model,SUM(ud.input_tokens),SUM(ud.output_tokens),SUM(ud.unknown)
FROM usage_daily ud LEFT JOIN temporary_session_operations tso ON tso.session_id=ud.session_id
WHERE ud.session_id IN (`+marks+`)
GROUP BY ud.day,kept,ud.model
ON CONFLICT(day,session_id,model) DO UPDATE SET
 input_tokens=usage_daily.input_tokens+excluded.input_tokens,
 output_tokens=usage_daily.output_tokens+excluded.output_tokens,
 unknown=usage_daily.unknown+excluded.unknown`, args...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM usage_daily WHERE session_id IN (`+marks+`)`, args...)
	return err
}

func sqlPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func stringArgs(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func tableExistsTx(ctx context.Context, tx *sql.Tx, table string) (bool, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func queryStringIDs(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

type OrphanDataCounts struct {
	Events              int64
	Approvals           int64
	Errors              int64
	Questions           int64
	Notifications       int64
	UsageDaily          int64
	Runs                int64
	ToolIntents         int64
	ProcessLeases       int64
	RunStops            int64
	RunResumes          int64
	RunRetries          int64
	Checkpoints         int64
	Schedules           int64
	TemporaryOperations int64
	Trashed             int64
}

type OrphanDataItem struct {
	Label string
	Count int64
}

func (c OrphanDataCounts) Items() []OrphanDataItem {
	return []OrphanDataItem{
		{"events", c.Events},
		{"approvals", c.Approvals},
		{"errors", c.Errors},
		{"questions", c.Questions},
		{"notifications", c.Notifications},
		{"usage_daily", c.UsageDaily},
		{"runs", c.Runs},
		{"tool_intent", c.ToolIntents},
		{"process_lease", c.ProcessLeases},
		{"run_stop", c.RunStops},
		{"run_resume", c.RunResumes},
		{"run_retry", c.RunRetries},
		{"checkpoints", c.Checkpoints},
		{"schedules", c.Schedules},
		{"temporary_session_operations", c.TemporaryOperations},
		{"trashed_sessions", c.Trashed},
	}
}

func (c OrphanDataCounts) Total() int64 {
	var total int64
	for _, item := range c.Items() {
		total += item.Count
	}
	return total
}

func (s *Store) SweepOrphanedData(ctx context.Context, dryRun bool) (OrphanDataCounts, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return OrphanDataCounts{}, err
	}
	defer tx.Rollback()
	var counts OrphanDataCounts
	execCount := func(dst *int64, query string, args ...any) error {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		*dst = n
		return nil
	}

	hasRun, err := tableExistsTx(ctx, tx, "run")
	if err != nil {
		return counts, err
	}
	if hasRun {
		// Looked up inside each statement: there can be more left-over runs than SQLite takes as bound values.
		const orphanRuns = `SELECT id FROM run WHERE session_id<>'' AND session_id NOT IN (SELECT id FROM sessions)`
		for _, stmt := range []struct {
			dst   *int64
			table string
			query string
		}{
			{&counts.ToolIntents, "tool_intent", `DELETE FROM tool_intent WHERE run_id IN (` + orphanRuns + `)`},
			{&counts.ProcessLeases, "process_lease", `DELETE FROM process_lease WHERE run_id IN (` + orphanRuns + `)`},
			{&counts.RunStops, "run_stop", `DELETE FROM run_stop WHERE run_id IN (` + orphanRuns + `)`},
			{&counts.RunResumes, "run_resume", `DELETE FROM run_resume WHERE source_run_id IN (` + orphanRuns + `) OR resumed_run_id IN (` + orphanRuns + `)`},
			{&counts.RunRetries, "run_retry", `DELETE FROM run_retry WHERE source_run_id IN (` + orphanRuns + `) OR retried_run_id IN (` + orphanRuns + `)`},
		} {
			exists, err := tableExistsTx(ctx, tx, stmt.table)
			if err != nil {
				return counts, err
			}
			if !exists {
				continue
			}
			if err := execCount(stmt.dst, stmt.query); err != nil {
				return counts, err
			}
		}
		if err := execCount(&counts.Runs, `DELETE FROM run WHERE session_id<>'' AND session_id NOT IN (SELECT id FROM sessions)`); err != nil {
			return counts, err
		}
	}
	if exists, err := tableExistsTx(ctx, tx, "tool_intent"); err != nil {
		return counts, err
	} else if exists {
		var n int64
		if err := execCount(&n, `DELETE FROM tool_intent WHERE session_id<>'' AND session_id NOT IN (SELECT id FROM sessions)`); err != nil {
			return counts, err
		}
		counts.ToolIntents += n
	}
	if hasRun {
		for _, stmt := range []struct {
			dst   *int64
			table string
			query string
		}{
			{&counts.ProcessLeases, "process_lease", `DELETE FROM process_lease WHERE run_id NOT IN (SELECT id FROM run)`},
			{&counts.RunStops, "run_stop", `DELETE FROM run_stop WHERE run_id NOT IN (SELECT id FROM run)`},
			{&counts.RunResumes, "run_resume", `DELETE FROM run_resume WHERE source_run_id NOT IN (SELECT id FROM run) OR resumed_run_id NOT IN (SELECT id FROM run)`},
			{&counts.RunRetries, "run_retry", `DELETE FROM run_retry WHERE source_run_id NOT IN (SELECT id FROM run) OR retried_run_id NOT IN (SELECT id FROM run)`},
		} {
			exists, err := tableExistsTx(ctx, tx, stmt.table)
			if err != nil {
				return counts, err
			}
			if !exists {
				continue
			}
			var n int64
			if err := execCount(&n, stmt.query); err != nil {
				return counts, err
			}
			*stmt.dst += n
		}
	}
	for _, stmt := range []struct {
		dst   *int64
		table string
		query string
	}{
		{&counts.Checkpoints, "checkpoints", `DELETE FROM checkpoints WHERE session_id<>'' AND session_id NOT IN (SELECT id FROM sessions)`},
		{&counts.Schedules, "schedules", `DELETE FROM schedules WHERE session_id<>'' AND session_id NOT IN (SELECT id FROM sessions)`},
	} {
		exists, err := tableExistsTx(ctx, tx, stmt.table)
		if err != nil {
			return counts, err
		}
		if !exists {
			continue
		}
		if err := execCount(stmt.dst, stmt.query); err != nil {
			return counts, err
		}
	}
	if err := execCount(&counts.Events, `DELETE FROM events WHERE session<>'' AND type<>'audit' AND session NOT IN (SELECT id FROM sessions)`); err != nil {
		return counts, err
	}
	for _, stmt := range []struct {
		dst   *int64
		query string
	}{
		{&counts.Approvals, `DELETE FROM approvals WHERE session<>'' AND session NOT IN (SELECT id FROM sessions)`},
		{&counts.Errors, `DELETE FROM errors WHERE session<>'' AND session NOT IN (SELECT id FROM sessions)`},
		{&counts.Questions, `DELETE FROM questions WHERE session_id<>'' AND session_id NOT IN (SELECT id FROM sessions)`},
		{&counts.Notifications, `DELETE FROM notifications WHERE session<>'' AND session NOT IN (SELECT id FROM sessions)`},
	} {
		if err := execCount(stmt.dst, stmt.query); err != nil {
			return counts, err
		}
	}
	orphanUsage, err := queryStringIDs(ctx, tx, `SELECT DISTINCT session_id FROM usage_daily WHERE session_id<>'' AND session_id NOT LIKE '`+deletedTemporaryUsage+`%' AND session_id NOT IN (SELECT id FROM sessions)`)
	if err != nil {
		return counts, err
	}
	for chunk := range slices.Chunk(orphanUsage, purgeChunk) {
		marks := sqlPlaceholders(len(chunk))
		args := stringArgs(chunk)
		var n int64
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_daily WHERE session_id IN (`+marks+`)`, args...).Scan(&n); err != nil {
			return counts, err
		}
		counts.UsageDaily += n
		if err := mergeUsageDailyTx(ctx, tx, marks, args); err != nil {
			return counts, err
		}
	}
	const orphanOperations = `session_id<>'' AND session_id NOT IN (SELECT id FROM sessions)`
	if err := rememberTemporaryWorkspacesTx(ctx, tx, orphanOperations); err != nil {
		return counts, err
	}
	if err := execCount(&counts.TemporaryOperations, `DELETE FROM temporary_session_operations WHERE `+orphanOperations); err != nil {
		return counts, err
	}
	if err := execCount(&counts.Trashed, `DELETE FROM trashed_sessions WHERE session_id NOT IN (SELECT id FROM sessions)`); err != nil {
		return counts, err
	}
	if dryRun {
		return counts, nil
	}
	if err := tx.Commit(); err != nil {
		return OrphanDataCounts{}, err
	}
	return counts, nil
}

func (s *Store) UpsertProject(ctx context.Context, path, name string) error {
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO projects(path,name,favorite,created_at,last_used) VALUES(?,?,0,?,?)
		 ON CONFLICT(path) DO UPDATE SET
		   name=CASE WHEN excluded.name<>'' THEN excluded.name ELSE projects.name END,
		   last_used=excluded.last_used`,
		path, name, now, now)
	return err
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.path,p.name,p.favorite,p.created_at,p.last_used,
		        (SELECT COUNT(*) FROM sessions s WHERE s.cwd=p.path)
		 FROM projects p ORDER BY p.favorite DESC, p.last_used DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.Path, &p.Name, &p.Favorite, &p.CreatedAt, &p.LastUsed, &p.Sessions); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetProject(ctx context.Context, path string) (*Project, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT p.path,p.name,p.favorite,p.created_at,p.last_used,
		        (SELECT COUNT(*) FROM sessions s WHERE s.cwd=p.path)
		 FROM projects p WHERE p.path=?`, path)
	var p Project
	if err := row.Scan(&p.Path, &p.Name, &p.Favorite, &p.CreatedAt, &p.LastUsed, &p.Sessions); err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) SetProjectFavorite(ctx context.Context, path string, favorite bool) error {
	v := 0
	if favorite {
		v = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET favorite=? WHERE path=?`, v, path)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("project %q not found", path)
	}
	return nil
}

func (s *Store) DeleteProject(ctx context.Context, path string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM projects WHERE path=?`, path).Scan(&exists); err == sql.ErrNoRows {
		return fmt.Errorf("project %q not found", path)
	} else if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_project_associations WHERE project_path=?`, path); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE path=?`, path); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) History(ctx context.Context, sessionID string) ([]provider.Message, error) {
	messages, _, err := historyWithTimesFrom(ctx, s.db, sessionID)
	return messages, err
}

type messageQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func historyWithTimesFrom(ctx context.Context, queryer messageQueryer, sessionID string) ([]provider.Message, []int64, error) {
	rows, err := queryer.QueryContext(ctx,
		`SELECT role,content,tool_calls,tool_call_id,name,attachments,created_at FROM messages WHERE session_id=? ORDER BY seq`, sessionID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []provider.Message
	var createdAt []int64
	for rows.Next() {
		var role, content, toolCalls, toolCallID, name, attachments string
		var messageCreatedAt int64
		if err := rows.Scan(&role, &content, &toolCalls, &toolCallID, &name, &attachments, &messageCreatedAt); err != nil {
			return nil, nil, err
		}
		m := provider.Message{Role: provider.Role(role), Content: content, ToolCallID: toolCallID, Name: name}
		if attachments != "" {
			if err := json.Unmarshal([]byte(attachments), &m.Attachments); err != nil {
				return nil, nil, fmt.Errorf("decode attachments: %w", err)
			}
		}
		if toolCalls != "" {
			if err := json.Unmarshal([]byte(toolCalls), &m.ToolCalls); err != nil {
				return nil, nil, fmt.Errorf("decode tool_calls: %w", err)
			}
		}
		out = append(out, m)
		createdAt = append(createdAt, messageCreatedAt)
	}
	return out, createdAt, rows.Err()
}
