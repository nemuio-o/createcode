package session

import (
	"context"
	"errors"
	"fmt"
	"github.com/nemuio-o/createcode/internal/migrate"
	"strings"
	"time"
)

// DiffComment is a review comment anchored to a line of a file changed in a
// session's diff. Side is "new" (default) or "old".
type DiffComment struct {
	ID            int64  `json:"id"`
	SessionID     string `json:"session_id"`
	File          string `json:"file"`
	Line          int    `json:"line"`
	Side          string `json:"side"`
	Author        string `json:"author"`
	Body          string `json:"body"`
	CreatedAt     int64  `json:"created_at"`
	OldLine       int    `json:"old_line"`
	NewLine       int    `json:"new_line"`
	Code          string `json:"code"`
	Revision      string `json:"revision"`
	Resolved      bool   `json:"resolved"`
	AnchorState   string `json:"anchor_state"`
	ResponseRunID string `json:"response_run_id"`
	ResponseState string `json:"response_state"`
	Version       int64  `json:"version"`
}

func migrateDiffComments(ctx context.Context, r migrate.Runner) error {
	for _, column := range [][2]string{
		{"old_line", "old_line INTEGER NOT NULL DEFAULT 0"},
		{"new_line", "new_line INTEGER NOT NULL DEFAULT 0"},
		{"code", "code TEXT NOT NULL DEFAULT ''"},
		{"revision", "revision TEXT NOT NULL DEFAULT ''"},
		{"resolved", "resolved INTEGER NOT NULL DEFAULT 0"},
		{"anchor_state", "anchor_state TEXT NOT NULL DEFAULT 'matched'"},
		{"response_run_id", "response_run_id TEXT NOT NULL DEFAULT ''"},
		{"response_state", "response_state TEXT NOT NULL DEFAULT 'pending'"},
		{"version", "version INTEGER NOT NULL DEFAULT 1"},
	} {
		if err := migrate.AddColumn(ctx, r, "diff_comments", column[0], column[1]); err != nil {
			return err
		}
	}
	return nil
}

// AddDiffComment stores a diff comment and returns its id. The body must be
// non-empty; an empty side defaults to "new".
func (s *Store) AddDiffComment(ctx context.Context, c DiffComment) (int64, error) {
	body := strings.TrimSpace(c.Body)
	if body == "" {
		return 0, errors.New("diff comment body must not be empty")
	}
	side := strings.TrimSpace(c.Side)
	switch side {
	case "":
		side = "new"
	case "new", "old":
	default:
		return 0, fmt.Errorf("invalid diff comment side %q (want new or old)", c.Side)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO diff_comments(session_id,file,line,side,author,body,created_at,old_line,new_line,code,revision) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		c.SessionID, c.File, c.Line, side, c.Author, body, time.Now().UnixMilli(), c.OldLine, c.NewLine, c.Code, c.Revision)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	c.ID = id
	c.Side = side
	c.Body = body
	var seq int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq)+1,0) FROM messages WHERE session_id=?`, c.SessionID).Scan(&seq); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO messages(session_id,seq,role,content,tool_calls,tool_call_id,name,created_at) VALUES(?,?,'user',?,'','','',?)`, c.SessionID, seq, DiffCommentPrompt(c), time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO diff_comment_prompts(session_id,comment_id,message_seq) VALUES(?,?,?)`, c.SessionID, id, seq); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sessions SET updated_at=? WHERE id=?`, time.Now().UnixMilli(), c.SessionID); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func DiffCommentPrompt(c DiffComment) string {
	return fmt.Sprintf("Review comment #%d on %s (%s line %d, old %d / new %d; revision %s)\n\n%s\n\nReferenced code:\n```\n%s\n```", c.ID, c.File, c.Side, c.Line, c.OldLine, c.NewLine, c.Revision, c.Body, c.Code)
}

// ListDiffComments returns a session's diff comments in file/line order. A
// non-empty file filters to that file.
func (s *Store) ListDiffComments(ctx context.Context, sessionID, file string) ([]DiffComment, error) {
	q := `SELECT ` + diffCommentColumns + ` FROM diff_comments WHERE session_id=?`
	args := []any{sessionID}
	if file != "" {
		q += ` AND file=?`
		args = append(args, file)
	}
	q += ` ORDER BY file, line, id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DiffComment
	for rows.Next() {
		var c DiffComment
		if err := scanDiffComment(rows, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const diffCommentColumns = `id,session_id,file,line,side,author,body,created_at,old_line,new_line,code,revision,resolved,anchor_state,response_run_id,response_state,version`

func scanDiffComment(row interface{ Scan(...any) error }, c *DiffComment) error {
	return row.Scan(&c.ID, &c.SessionID, &c.File, &c.Line, &c.Side, &c.Author, &c.Body, &c.CreatedAt, &c.OldLine, &c.NewLine, &c.Code, &c.Revision, &c.Resolved, &c.AnchorState, &c.ResponseRunID, &c.ResponseState, &c.Version)
}

func (s *Store) GetDiffComment(ctx context.Context, sessionID string, id int64) (DiffComment, error) {
	var c DiffComment
	err := scanDiffComment(s.db.QueryRowContext(ctx, `SELECT `+diffCommentColumns+` FROM diff_comments WHERE session_id=? AND id=?`, sessionID, id), &c)
	return c, err
}

func (s *Store) UpdateDiffComment(ctx context.Context, c DiffComment, expectedVersion int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE diff_comments SET file=?,side=?,line=?,old_line=?,new_line=?,code=?,revision=?,resolved=?,anchor_state=?,version=version+1 WHERE id=? AND session_id=? AND version=?`, c.File, c.Side, c.Line, c.OldLine, c.NewLine, c.Code, c.Revision, c.Resolved, c.AnchorState, c.ID, c.SessionID, expectedVersion)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return false, err
	}
	return true, nil
}

// DeleteDiffComment removes one comment. It returns ErrMessageNotFound when no
// such comment belongs to the session.
func (s *Store) DeleteDiffComment(ctx context.Context, sessionID string, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM diff_comments WHERE session_id=? AND id=?`, sessionID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrMessageNotFound
	}
	return nil
}
