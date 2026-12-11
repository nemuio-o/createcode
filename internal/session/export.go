package session

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/attach"
	"github.com/nemuio-o/createcode/internal/provider"
)

// Export is the portable form of one session.
type Export struct {
	Session               Session                      `json:"session"`
	Messages              []provider.Message           `json:"messages"`
	MessageAttachments    [][]string                   `json:"message_attachments,omitempty"`
	InlineImages          []InlineImageAttachment      `json:"inline_images,omitempty"`
	MessageCreatedAt      []int64                      `json:"message_created_at,omitempty"`
	DiffComments          []DiffComment                `json:"diff_comments,omitempty"`
	DiffCommentPromptRefs []DiffCommentPromptReference `json:"diff_comment_prompt_refs,omitempty"`
	ProjectAssociation    *string                      `json:"project_association,omitempty"`
	TrashedAt             *int64                       `json:"trashed_at,omitempty"`
}

// InlineImageAttachment carries the bounded bytes of a browser upload in a
// portable session export. Workspace-path attachments remain references.
type InlineImageAttachment struct {
	MessageIndex    int    `json:"message_index"`
	AttachmentIndex int    `json:"attachment_index"`
	Path            string `json:"path"`
	MediaType       string `json:"media_type"`
	Data            []byte `json:"data"`
}

type DiffCommentPromptReference struct {
	CommentID    int64 `json:"comment_id"`
	MessageIndex int   `json:"message_index"`
}

type ExportPage struct {
	Items      []*Export `json:"items"`
	Total      int       `json:"total"`
	Limit      int       `json:"limit"`
	Offset     int       `json:"offset"`
	NextOffset *int      `json:"next_offset,omitempty"`
	Complete   bool      `json:"complete"`
	Snapshot   int64     `json:"snapshot"`
}

var ErrExportSnapshotChanged = errors.New("export snapshot changed; restart the export")
var ErrExportSnapshotRequired = errors.New("export continuation requires a snapshot revision")

func (s *Store) Export(ctx context.Context, id string) (*Export, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	sess, err := getSessionFrom(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	exp, err := exportSessionFrom(ctx, tx, *sess)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return exp, nil
}

func (s *Store) ExportAll(ctx context.Context, limit, offset int, snapshot *int64) (*ExportPage, error) {
	return s.exportAll(ctx, limit, offset, snapshot, nil)
}

// ExportAllForSubject exports sessions visible to an authenticated API subject:
// ordinary sessions are shared, while temporary sessions are owner-only.
func (s *Store) ExportAllForSubject(ctx context.Context, limit, offset int, snapshot *int64, subject string) (*ExportPage, error) {
	return s.exportAll(ctx, limit, offset, snapshot, &subject)
}

func (s *Store) exportAll(ctx context.Context, limit, offset int, snapshot *int64, subject *string) (*ExportPage, error) {
	if limit <= 0 || offset < 0 {
		return nil, fmt.Errorf("invalid export page")
	}
	if offset > 0 && snapshot == nil {
		return nil, ErrExportSnapshotRequired
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var revision int64
	if err := tx.QueryRowContext(ctx, `SELECT revision FROM export_revision WHERE id=1`).Scan(&revision); err != nil {
		return nil, err
	}
	if snapshot != nil && *snapshot != revision {
		return nil, ErrExportSnapshotChanged
	}

	where := ""
	args := make([]any, 0, 3)
	if subject != nil {
		where = ` WHERE (id NOT IN (SELECT session_id FROM temporary_session_operations) OR id IN (SELECT session_id FROM temporary_session_operations WHERE owner_subject=?))`
		args = append(args, *subject)
	}
	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	args = append(args, limit, offset)
	rows, err := tx.QueryContext(ctx, `SELECT id,title,cwd,model,mode,pinned,archived,tokens_in,tokens_out,created_at,updated_at FROM sessions`+where+` ORDER BY pinned DESC,updated_at DESC,id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	sessions := make([]Session, 0, limit)
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.Title, &sess.CWD, &sess.Model, &sess.Mode, &sess.Pinned, &sess.Archived, &sess.TokensIn, &sess.TokensOut, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		sessions = append(sessions, sess)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	items := make([]*Export, 0, len(sessions))
	for _, sess := range sessions {
		exp, err := exportSessionFrom(ctx, tx, sess)
		if err != nil {
			return nil, err
		}
		items = append(items, exp)
	}
	page := &ExportPage{Items: items, Total: total, Limit: limit, Offset: offset, Complete: offset+len(items) >= total, Snapshot: revision}
	if !page.Complete {
		next := offset + len(items)
		page.NextOffset = &next
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return page, nil
}

type sessionQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func getSessionFrom(ctx context.Context, queryer sessionQueryer, id string) (*Session, error) {
	var sess Session
	err := queryer.QueryRowContext(ctx, `SELECT id,title,cwd,model,mode,pinned,archived,tokens_in,tokens_out,created_at,updated_at FROM sessions WHERE id=?`, id).
		Scan(&sess.ID, &sess.Title, &sess.CWD, &sess.Model, &sess.Mode, &sess.Pinned, &sess.Archived, &sess.TokensIn, &sess.TokensOut, &sess.CreatedAt, &sess.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

func exportSessionFrom(ctx context.Context, queryer interface {
	sessionQueryer
	messageQueryer
}, sess Session) (*Export, error) {
	msgs, messageCreatedAt, err := historyWithTimesFrom(ctx, queryer, sess.ID)
	if err != nil {
		return nil, err
	}
	commentRows, err := queryer.QueryContext(ctx, `SELECT `+diffCommentColumns+` FROM diff_comments WHERE session_id=? ORDER BY file,line,id`, sess.ID)
	if err != nil {
		return nil, err
	}
	comments := make([]DiffComment, 0)
	for commentRows.Next() {
		var comment DiffComment
		if err := scanDiffComment(commentRows, &comment); err != nil {
			commentRows.Close()
			return nil, err
		}
		comments = append(comments, comment)
	}
	if err := commentRows.Err(); err != nil {
		commentRows.Close()
		return nil, err
	}
	if err := commentRows.Close(); err != nil {
		return nil, err
	}
	var trashedAt sql.NullInt64
	if err := queryer.QueryRowContext(ctx, `SELECT trashed_at FROM trashed_sessions WHERE session_id=?`, sess.ID).Scan(&trashedAt); err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	exp := &Export{Session: sess, Messages: msgs, MessageCreatedAt: messageCreatedAt, DiffComments: comments}
	hasMessageAttachments := false
	for _, message := range msgs {
		attachments := append([]string(nil), message.Attachments...)
		exp.MessageAttachments = append(exp.MessageAttachments, attachments)
		hasMessageAttachments = hasMessageAttachments || len(attachments) > 0
	}
	if !hasMessageAttachments {
		exp.MessageAttachments = nil
	}
	exp.InlineImages, err = inlineImageExportsFrom(ctx, queryer, sess.ID)
	if err != nil {
		return nil, err
	}
	refRows, err := queryer.QueryContext(ctx, `SELECT comment_id,(SELECT COUNT(*) FROM messages before WHERE before.session_id=refs.session_id AND before.seq<refs.message_seq) FROM diff_comment_prompts refs WHERE session_id=? ORDER BY message_seq`, sess.ID)
	if err != nil {
		return nil, err
	}
	for refRows.Next() {
		var ref DiffCommentPromptReference
		if err := refRows.Scan(&ref.CommentID, &ref.MessageIndex); err != nil {
			refRows.Close()
			return nil, err
		}
		exp.DiffCommentPromptRefs = append(exp.DiffCommentPromptRefs, ref)
	}
	if err := refRows.Err(); err != nil {
		refRows.Close()
		return nil, err
	}
	if err := refRows.Close(); err != nil {
		return nil, err
	}
	refByIndex := make(map[int]bool, len(exp.DiffCommentPromptRefs))
	for _, ref := range exp.DiffCommentPromptRefs {
		refByIndex[ref.MessageIndex] = true
	}
	for messageIndex, message := range msgs {
		if message.Role != provider.RoleUser || refByIndex[messageIndex] {
			continue
		}
		for _, comment := range comments {
			if message.Content == DiffCommentPrompt(comment) {
				exp.DiffCommentPromptRefs = append(exp.DiffCommentPromptRefs, DiffCommentPromptReference{CommentID: comment.ID, MessageIndex: messageIndex})
				refByIndex[messageIndex] = true
				break
			}
		}
	}
	var association string
	if err := queryer.QueryRowContext(ctx, `SELECT project_path FROM session_project_associations WHERE session_id=?`, sess.ID).Scan(&association); err != nil && err != sql.ErrNoRows {
		return nil, err
	} else if err == nil {
		exp.ProjectAssociation = &association
	}
	if trashedAt.Valid {
		exp.TrashedAt = &trashedAt.Int64
	}
	return exp, nil
}

func inlineImageExportsFrom(ctx context.Context, queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, sessionID string) ([]InlineImageAttachment, error) {
	rows, err := queryer.QueryContext(ctx, `SELECT attachment_path,media_type,image_data,attachment_index,(
  SELECT COUNT(*) FROM messages before WHERE before.session_id=images.session_id AND before.seq<images.message_seq
)
FROM message_inline_images images WHERE session_id=? ORDER BY message_seq,attachment_index`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InlineImageAttachment
	for rows.Next() {
		var image InlineImageAttachment
		if err := rows.Scan(&image.Path, &image.MediaType, &image.Data, &image.AttachmentIndex, &image.MessageIndex); err != nil {
			return nil, err
		}
		out = append(out, image)
	}
	return out, rows.Err()
}

// Import writes an export as a new session (preserving tokens and timestamps)
// and returns its id.
func (s *Store) Import(ctx context.Context, exp *Export) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	id, err := importSessionTx(ctx, tx, exp)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) ImportAll(ctx context.Context, exports []*Export) ([]string, error) {
	if len(exports) == 0 {
		return nil, errors.New("at least one session is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids := make([]string, 0, len(exports))
	for i, exp := range exports {
		if exp == nil {
			return nil, fmt.Errorf("item %d is null", i)
		}
		id, err := importSessionTx(ctx, tx, exp)
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		}
		ids = append(ids, id)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

func importSessionTx(ctx context.Context, tx *sql.Tx, exp *Export) (string, error) {
	if exp == nil {
		return "", errors.New("export is required")
	}
	id := newID()
	pinned, archived := 0, 0
	if exp.Session.Pinned {
		pinned = 1
	}
	if exp.Session.Archived {
		archived = 1
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sessions(id,title,cwd,model,mode,pinned,archived,tokens_in,tokens_out,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		id, exp.Session.Title, exp.Session.CWD, exp.Session.Model, exp.Session.Mode, pinned, archived, exp.Session.TokensIn, exp.Session.TokensOut, exp.Session.CreatedAt, exp.Session.UpdatedAt); err != nil {
		return "", err
	}
	registerProject := func(path string) error {
		if path == "" {
			return nil
		}
		now := time.Now().UnixMilli()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO projects(path,name,favorite,created_at,last_used) VALUES(?,?,0,?,?)
			 ON CONFLICT(path) DO UPDATE SET
			   name=CASE WHEN excluded.name<>'' THEN excluded.name ELSE projects.name END,
			   last_used=excluded.last_used`,
			path, "", now, now); err != nil {
			return err
		}
		return nil
	}
	if err := registerProject(exp.Session.CWD); err != nil {
		return "", err
	}
	if exp.TrashedAt != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO trashed_sessions(session_id,trashed_at) VALUES(?,?)`, id, *exp.TrashedAt); err != nil {
			return "", err
		}
	}
	if exp.ProjectAssociation != nil {
		if err := registerProject(*exp.ProjectAssociation); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO session_project_associations(session_id,project_path) VALUES(?,?)`, id, *exp.ProjectAssociation); err != nil {
			return "", err
		}
	}
	commentIDs := make(map[int64]int64, len(exp.DiffComments))
	for _, comment := range exp.DiffComments {
		result, err := tx.ExecContext(ctx,
			`INSERT INTO diff_comments(session_id,file,line,side,author,body,created_at,old_line,new_line,code,revision,resolved,anchor_state,response_run_id,response_state,version) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, comment.File, comment.Line, comment.Side, comment.Author, comment.Body, comment.CreatedAt, comment.OldLine, comment.NewLine, comment.Code, comment.Revision, comment.Resolved, comment.AnchorState, comment.ResponseRunID, comment.ResponseState, comment.Version)
		if err != nil {
			return "", err
		}
		newCommentID, err := result.LastInsertId()
		if err != nil {
			return "", err
		}
		commentIDs[comment.ID] = newCommentID
	}
	messages := append([]provider.Message(nil), exp.Messages...)
	if len(exp.MessageAttachments) > 0 && len(exp.MessageAttachments) != len(messages) {
		return "", fmt.Errorf("message attachment count does not match message count")
	}
	for i := range exp.MessageAttachments {
		messages[i].Attachments = append([]string(nil), exp.MessageAttachments[i]...)
	}
	refs := append([]DiffCommentPromptReference(nil), exp.DiffCommentPromptRefs...)
	if len(refs) == 0 {
		for messageIndex, message := range messages {
			if message.Role != provider.RoleUser {
				continue
			}
			for _, comment := range exp.DiffComments {
				if message.Content == DiffCommentPrompt(comment) {
					refs = append(refs, DiffCommentPromptReference{CommentID: comment.ID, MessageIndex: messageIndex})
					break
				}
			}
		}
	}
	seenMessageIndexes := make(map[int]bool, len(refs))
	seenCommentIDs := make(map[int64]bool, len(refs))
	importedRefs := make([]DiffCommentPromptReference, 0, len(refs))
	for _, ref := range refs {
		if ref.MessageIndex < 0 || ref.MessageIndex >= len(messages) || seenMessageIndexes[ref.MessageIndex] || seenCommentIDs[ref.CommentID] {
			return "", fmt.Errorf("invalid diff comment prompt reference at message index %d", ref.MessageIndex)
		}
		newCommentID, found := commentIDs[ref.CommentID]
		if !found {
			return "", fmt.Errorf("diff comment prompt references missing comment %d", ref.CommentID)
		}
		if messages[ref.MessageIndex].Role == provider.RoleUser {
			content := remapDiffCommentPromptID(messages[ref.MessageIndex].Content, ref.CommentID, newCommentID)
			if content != messages[ref.MessageIndex].Content {
				messages[ref.MessageIndex].Content = content
				importedRefs = append(importedRefs, DiffCommentPromptReference{CommentID: newCommentID, MessageIndex: ref.MessageIndex})
			}
		}
		seenMessageIndexes[ref.MessageIndex] = true
		seenCommentIDs[ref.CommentID] = true
	}
	if err := appendMessagesTxWithTimes(ctx, tx, id, messages, exp.MessageCreatedAt); err != nil {
		return "", err
	}
	for _, image := range exp.InlineImages {
		if image.MessageIndex < 0 || image.MessageIndex >= len(messages) {
			return "", fmt.Errorf("inline image references invalid message index %d", image.MessageIndex)
		}
		message := messages[image.MessageIndex]
		if image.AttachmentIndex < 0 || image.AttachmentIndex >= len(message.Attachments) || message.Attachments[image.AttachmentIndex] != image.Path {
			return "", fmt.Errorf("inline image attachment reference does not match message %d", image.MessageIndex)
		}
		validated, err := attach.FromBytes(image.Path, image.Data)
		if err != nil {
			return "", fmt.Errorf("invalid inline image attachment at message %d: %w", image.MessageIndex, err)
		}
		if validated.MediaType != image.MediaType {
			return "", fmt.Errorf("inline image media type does not match its data at message %d", image.MessageIndex)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_inline_images(session_id,message_seq,attachment_index,attachment_path,media_type,image_data) VALUES(?,?,?,?,?,?)`,
			id, image.MessageIndex, image.AttachmentIndex, image.Path, image.MediaType, image.Data); err != nil {
			return "", err
		}
	}
	for _, ref := range importedRefs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO diff_comment_prompts(session_id,comment_id,message_seq) VALUES(?,?,?)`, id, ref.CommentID, ref.MessageIndex); err != nil {
			return "", err
		}
	}
	if len(exp.Messages) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET updated_at=? WHERE id=?`, time.Now().UnixMilli(), id); err != nil {
			return "", err
		}
	}
	return id, nil
}

func remapDiffCommentPromptID(content string, oldID, newID int64) string {
	prefix := fmt.Sprintf("Review comment #%d on ", oldID)
	if !strings.HasPrefix(content, prefix) || !strings.Contains(content, ")\n\n") || !strings.Contains(content, "\n\nReferenced code:\n```\n") || !strings.HasSuffix(content, "\n```") {
		return content
	}
	return fmt.Sprintf("Review comment #%d on %s", newID, strings.TrimPrefix(content, prefix))
}

// Backup writes a transactionally consistent copy via SQLite VACUUM INTO.
// It never overwrites an existing file.
func (s *Store) Backup(ctx context.Context, dest string) error {
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("refusing to overwrite existing file: %s", dest)
	}
	escaped := strings.ReplaceAll(dest, "'", "''")
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		return err
	}
	return nil
}

// DatabaseBackupClassification distinguishes readable unrelated content from
// recognized backups and SQLite content that could not be inspected safely.
type DatabaseBackupClassification uint8

const (
	DatabaseBackupIndeterminate DatabaseBackupClassification = iota
	DatabaseBackupUnrelated
	DatabaseBackupRecognized
)

// IsDatabaseBackupContent reports positively recognized CreateCode backups.
// Authorization callers must use ClassifyDatabaseBackupContent to also deny
// indeterminate SQLite content.
func IsDatabaseBackupContent(ctx context.Context, data []byte) bool {
	return ClassifyDatabaseBackupContent(ctx, data) == DatabaseBackupRecognized
}

// ClassifyDatabaseBackupContent inspects an in-memory copy without modifying
// the source. SQLite inspection errors are indeterminate, never unrelated.
// Detection uses content rather than filenames or extensions.
func ClassifyDatabaseBackupContent(ctx context.Context, data []byte) DatabaseBackupClassification {
	if !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) {
		return DatabaseBackupUnrelated
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return DatabaseBackupIndeterminate
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return DatabaseBackupIndeterminate
	}
	defer conn.Close()
	err = conn.Raw(func(raw any) error {
		deserializer, ok := raw.(interface{ Deserialize([]byte) error })
		if !ok {
			return errors.New("sqlite connection does not support deserialization")
		}
		return deserializer.Deserialize(data)
	})
	if err != nil {
		return DatabaseBackupIndeterminate
	}
	// Session/message content remains sensitive in copies without operation metadata.
	for table, required := range map[string][]string{
		"sessions": {"id", "title", "cwd", "model", "created_at", "updated_at"},
		"messages": {"id", "session_id", "seq", "role", "content", "created_at"},
	} {
		// SQLite lower() folds ASCII casing, matching identifier lookup semantics.
		rows, err := conn.QueryContext(ctx, "SELECT lower(name) FROM pragma_table_info(?)", table)
		if err != nil {
			return DatabaseBackupIndeterminate
		}
		columns := make(map[string]bool, len(required))
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return DatabaseBackupIndeterminate
			}
			columns[name] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return DatabaseBackupIndeterminate
		}
		if err := rows.Close(); err != nil {
			return DatabaseBackupIndeterminate
		}
		for _, column := range required {
			if !columns[column] {
				return DatabaseBackupUnrelated
			}
		}
	}
	return DatabaseBackupRecognized
}

// VerifySQLite opens a database read-only and runs PRAGMA integrity_check.
func VerifySQLite(path string) error {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if strings.ToLower(result) != "ok" {
		return fmt.Errorf("integrity_check returned %q", result)
	}
	return nil
}

// Counts returns session and message counts (read-only).
func (s *Store) Counts(ctx context.Context) (sessions, messages int, err error) {
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&sessions); err != nil {
		return 0, 0, err
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages`).Scan(&messages); err != nil {
		return 0, 0, err
	}
	return sessions, messages, nil
}

// CountsForSubject includes ordinary shared sessions and the caller's own
// temporary sessions, matching the subject-visible session list contract.
func (s *Store) CountsForSubject(ctx context.Context, subject string) (sessions, messages int, err error) {
	const visible = `NOT EXISTS (
		SELECT 1 FROM temporary_session_operations tso
		WHERE tso.session_id=s.id AND (COALESCE(tso.owner_subject,'')<>? OR ?='')
	)`
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions s WHERE `+visible, subject, subject).Scan(&sessions); err != nil {
		return 0, 0, err
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages m JOIN sessions s ON s.id=m.session_id WHERE `+visible, subject, subject).Scan(&messages); err != nil {
		return 0, 0, err
	}
	return sessions, messages, nil
}
