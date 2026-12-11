package session

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/nemuio-o/createcode/internal/migrate"
)

// SessionSearchHit is one matching session returned by SearchSessions. Snippet
// is plain text (never HTML) and is redacted with Redact.
type SessionSearchHit struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title"`
	UpdatedAt int64  `json:"updatedAt"`
	Snippet   string `json:"snippet"`
	Role      string `json:"role"`
}

// SessionSearchOptions narrows SearchSessions. Zero values mean "defaults":
// archived and trashed sessions are excluded and Limit falls back to 50.
type SessionSearchOptions struct {
	All     bool
	Limit   int
	Subject string
}

// SearchSessionOptions is an alias kept for callers that phrase the type after
// the method name.
type SearchSessionOptions = SessionSearchOptions

// SearchSessions finds sessions by title or message body. Each session appears
// at most once; the snippet comes from its earliest matching message, or from
// the title when only the title matches. Archived and trashed sessions are
// hidden unless opts.All is set.
func (s *Store) SearchSessions(ctx context.Context, query string, opts SessionSearchOptions) ([]SessionSearchHit, error) {
	if !utf8.ValidString(query) {
		return nil, invalidSearch("query must be valid UTF-8")
	}
	if strings.TrimSpace(query) == "" {
		return nil, invalidSearch("query is required")
	}
	if utf8.RuneCountInString(query) > 512 {
		return nil, invalidSearch("query exceeds 512 characters")
	}
	if opts.Limit <= 0 {
		opts.Limit = 50
	}
	if opts.Limit > 200 {
		opts.Limit = 200
	}
	useFTS := s.ftsSearch && utf8.RuneCountInString(query) >= 3

	messageHits, err := s.searchSessionMessages(ctx, query, opts, useFTS)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(messageHits))
	for _, hit := range messageHits {
		seen[hit.SessionID] = true
	}
	titleHits, err := s.searchSessionTitles(ctx, query, opts, useFTS, seen)
	if err != nil {
		return nil, err
	}
	hits := append(messageHits, titleHits...)
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].UpdatedAt != hits[j].UpdatedAt {
			return hits[i].UpdatedAt > hits[j].UpdatedAt
		}
		return hits[i].SessionID < hits[j].SessionID
	})
	if len(hits) > opts.Limit {
		hits = hits[:opts.Limit]
	}
	return hits, nil
}

func (s *Store) searchSessionMessages(ctx context.Context, query string, opts SessionSearchOptions, useFTS bool) ([]SessionSearchHit, error) {
	filter, filterArgs := sessionSearchFilter(opts)
	var cte, match string
	if useFTS {
		cte = `WITH matches AS (
			SELECT rowid AS mid, session_id, seq, role, content
			FROM messages_fts WHERE messages_fts MATCH ?
		), best AS (
			SELECT session_id, MIN(seq) AS seq FROM matches GROUP BY session_id
		)`
		match = ftsPhrase(query)
	} else {
		cte = `WITH matches AS (
			SELECT id AS mid, session_id, seq, role, content
			FROM messages WHERE content LIKE ? ESCAPE '\'
		), best AS (
			SELECT session_id, MIN(seq) AS seq FROM matches GROUP BY session_id
		)`
		match = "%" + escapeLike(query) + "%"
	}
	args := []any{match}
	args = append(args, filterArgs...)
	args = append(args, opts.Limit)
	rows, err := s.db.QueryContext(ctx, cte+`
		SELECT b.session_id, m.role, m.content, s.title, s.updated_at
		FROM best b
		JOIN matches m ON m.session_id=b.session_id AND m.seq=b.seq
		JOIN sessions s ON s.id=b.session_id
		WHERE `+filter+`
		ORDER BY s.updated_at DESC, b.session_id ASC
		LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := make([]SessionSearchHit, 0, opts.Limit)
	for rows.Next() {
		var hit SessionSearchHit
		var content string
		if err := rows.Scan(&hit.SessionID, &hit.Role, &content, &hit.Title, &hit.UpdatedAt); err != nil {
			return nil, err
		}
		hit.Snippet = sessionSearchSnippet(content, query)
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

func (s *Store) searchSessionTitles(ctx context.Context, query string, opts SessionSearchOptions, useFTS bool, seen map[string]bool) ([]SessionSearchHit, error) {
	filter, filterArgs := sessionSearchFilter(opts)
	titleLike := "%" + escapeLike(query) + "%"
	args := []any{titleLike}
	args = append(args, filterArgs...)
	noMessageMatch := `NOT EXISTS (SELECT 1 FROM messages m WHERE m.session_id=s.id AND m.content LIKE ? ESCAPE '\')`
	if useFTS {
		noMessageMatch = `NOT EXISTS (SELECT 1 FROM messages_fts WHERE messages_fts.session_id=s.id AND messages_fts MATCH ?)`
		args = append(args, ftsPhrase(query))
	} else {
		args = append(args, titleLike)
	}
	args = append(args, opts.Limit)
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.id, s.title, s.updated_at
		FROM sessions s
		WHERE s.title LIKE ? ESCAPE '\' AND `+filter+` AND `+noMessageMatch+`
		ORDER BY s.updated_at DESC, s.id ASC
		LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := make([]SessionSearchHit, 0, opts.Limit)
	for rows.Next() {
		var hit SessionSearchHit
		if err := rows.Scan(&hit.SessionID, &hit.Title, &hit.UpdatedAt); err != nil {
			return nil, err
		}
		if seen[hit.SessionID] {
			continue
		}
		hit.Snippet = sessionSearchSnippet(hit.Title, query)
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

func sessionSearchFilter(opts SessionSearchOptions) (string, []any) {
	where := []string{"1=1"}
	args := []any{}
	if !opts.All {
		where = append(where, "s.archived=0", "s.id NOT IN (SELECT session_id FROM trashed_sessions)")
	}
	if opts.Subject != "" {
		where = append(where, `(s.id NOT IN (SELECT session_id FROM temporary_session_operations) OR s.id IN (SELECT session_id FROM temporary_session_operations WHERE owner_subject=?))`)
		args = append(args, opts.Subject)
	}
	return strings.Join(where, " AND "), args
}

func sessionSearchSnippet(text, query string) string {
	r := []rune(text)
	q := []rune(strings.ToLower(query))
	lower := []rune(strings.ToLower(text))
	at := -1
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
	if at < 0 {
		at = 0
	}
	start := at - 120
	if start < 0 {
		start = 0
	}
	end := at + len(q) + 120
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
	return Redact(out)
}

func ftsPhrase(query string) string {
	return `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
}

func supportsFTS5(ctx context.Context, r migrate.Runner) bool {
	rows, err := r.QueryContext(ctx, `PRAGMA compile_options`)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var option string
		if err := rows.Scan(&option); err != nil {
			return false
		}
		if option == "ENABLE_FTS5" {
			return true
		}
	}
	return false
}

// ensureMessageFTS adds the FTS5 message index when the build supports it and
// rebuilds it only when it is missing rows. Builds without FTS5 fall back to
// LIKE at query time.
func ensureMessageFTS(ctx context.Context, r migrate.Runner) error {
	if !supportsFTS5(ctx, r) {
		return nil
	}
	if _, err := r.ExecContext(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
		session_id UNINDEXED, seq UNINDEXED, role UNINDEXED, content, tokenize='trigram')`); err != nil {
		return err
	}
	if _, err := r.ExecContext(ctx, `
CREATE TRIGGER IF NOT EXISTS messages_fts_ai AFTER INSERT ON messages BEGIN
 INSERT INTO messages_fts(rowid,session_id,seq,role,content) VALUES(NEW.id,NEW.session_id,NEW.seq,NEW.role,NEW.content);
END;
CREATE TRIGGER IF NOT EXISTS messages_fts_au AFTER UPDATE OF session_id,seq,role,content ON messages BEGIN
 DELETE FROM messages_fts WHERE rowid=OLD.id;
 INSERT INTO messages_fts(rowid,session_id,seq,role,content) VALUES(NEW.id,NEW.session_id,NEW.seq,NEW.role,NEW.content);
END;
CREATE TRIGGER IF NOT EXISTS messages_fts_ad AFTER DELETE ON messages BEGIN
 DELETE FROM messages_fts WHERE rowid=OLD.id;
END;
CREATE TRIGGER IF NOT EXISTS messages_fts_session_delete AFTER DELETE ON sessions BEGIN
 DELETE FROM messages_fts WHERE session_id=OLD.id;
END;`); err != nil {
		return err
	}
	var ftsCount, messageCount int
	rows, err := r.QueryContext(ctx, `SELECT (SELECT COUNT(*) FROM messages_fts), (SELECT COUNT(*) FROM messages)`)
	if err != nil {
		return err
	}
	if rows.Next() {
		if err := rows.Scan(&ftsCount, &messageCount); err != nil {
			rows.Close()
			return err
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if ftsCount == messageCount {
		return nil
	}
	if _, err := r.ExecContext(ctx, `DELETE FROM messages_fts`); err != nil {
		return err
	}
	_, err = r.ExecContext(ctx, `INSERT INTO messages_fts(rowid,session_id,seq,role,content)
		SELECT id,session_id,seq,role,content FROM messages`)
	return err
}
