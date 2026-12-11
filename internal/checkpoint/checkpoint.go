// Package checkpoint records file contents before the agent overwrites them so
// a session's edits can be reverted (undo to the pre-session state).
package checkpoint

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nemuio-o/createcode/internal/migrate"
)

// MaxAfterBytes is the largest post-write snapshot stored in after_content. A
// larger file keeps after_content NULL so the "back to the AI's proposal" action
// reports that the file is too large instead of storing a huge blob.
const MaxAfterBytes = 1 << 20

// Origin values for a checkpoint row.
const (
	OriginAgent   = "agent"
	OriginUser    = "user"
	OriginRestore = "restore"
)

type Store struct{ db *sql.DB }

type Entry struct {
	Path          string
	Existed       bool
	Content       []byte
	WorkspaceRoot string
}

func New(db *sql.DB) (*Store, error) {
	ctx := context.Background()
	const schema = `
CREATE TABLE IF NOT EXISTS checkpoints (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL,
  path       TEXT NOT NULL,
  existed    INTEGER NOT NULL,
  content    BLOB NOT NULL,
  created_at INTEGER NOT NULL,
  run_id     TEXT NOT NULL DEFAULT '',
  operation  TEXT NOT NULL DEFAULT ''
);
`
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, err
	}
	for _, column := range [][2]string{
		{"run_id", "run_id TEXT NOT NULL DEFAULT ''"},
		{"operation", "operation TEXT NOT NULL DEFAULT ''"},
		{"workspace_root", "workspace_root TEXT NOT NULL DEFAULT ''"},
		{"origin", "origin TEXT NOT NULL DEFAULT ''"},
		{"after_content", "after_content BLOB"},
		{"after_state", "after_state INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := migrate.AddColumn(ctx, db, "checkpoints", column[0], column[1]); err != nil {
			return nil, err
		}
	}
	const indexes = `
CREATE INDEX IF NOT EXISTS checkpoints_session_idx ON checkpoints(session_id, path, id);
CREATE INDEX IF NOT EXISTS checkpoints_path_idx ON checkpoints(path, created_at, id);
`
	if _, err := db.ExecContext(ctx, indexes); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Save(ctx context.Context, sessionID, path string, existed bool, content []byte) error {
	return s.SaveAt(ctx, sessionID, path, existed, content, time.Now())
}

// SaveAt records a checkpoint with an explicit time, so a rewind can target a
// point in a session's history deterministically.
func (s *Store) SaveAt(ctx context.Context, sessionID, path string, existed bool, content []byte, at time.Time) error {
	return s.SaveVersion(ctx, sessionID, path, existed, content, at, "", "")
}

// SaveAtRoot records a checkpoint bound to the workspace root that was open
// when the file was changed. This prevents a later symlink or junction retarget
// from applying the snapshot to a different directory.
func (s *Store) SaveAtRoot(ctx context.Context, sessionID, root, path string, existed bool, content []byte, at time.Time) error {
	return s.SaveVersionAtRoot(ctx, sessionID, root, path, existed, content, at, "", "")
}

// SaveOp records a checkpoint with the run and tool operation that caused it.
func (s *Store) SaveOp(ctx context.Context, sessionID, path string, existed bool, content []byte, runID, operation string) error {
	return s.SaveVersion(ctx, sessionID, path, existed, content, time.Now(), runID, operation)
}

// SaveOpAtRoot is SaveOp bound to the physical workspace root used for the
// write. Rows it creates carry an empty origin, which readers treat as an agent
// proposal.
func (s *Store) SaveOpAtRoot(ctx context.Context, sessionID, root, path string, existed bool, content []byte, runID, operation string) error {
	return s.SaveVersionAtRoot(ctx, sessionID, root, path, existed, content, time.Now(), runID, operation)
}

// SaveOpAtRootID is SaveOpAtRoot with an explicit origin that returns the new
// row id, so the caller can fill in after_content/after_state once the write
// finishes (see SetAfter).
func (s *Store) SaveOpAtRootID(ctx context.Context, sessionID, root, path string, existed bool, content []byte, runID, operation, origin string) (int64, error) {
	rootIdentity, err := WorkspaceRootIdentity(root)
	if err != nil {
		return 0, err
	}
	return s.insertVersion(ctx, sessionID, path, existed, content, time.Now(), runID, operation, rootIdentity, origin)
}

// after_state values. A row's after_state says what the file looked like after
// the operation that created it:
//   - AfterUnknown (0): not recorded. Legacy rows from before the column, and
//     rows whose write failed or whose tool has no after hook. Never restorable:
//     NULL after_content here must not be read as "deleted" or "empty".
//   - AfterWritten (1): the file existed; after_content holds it (NULL or empty
//     both mean an empty file).
//   - AfterDeleted (2): the operation removed the file.
//   - AfterTooLarge (3): the file existed but was over MaxAfterBytes, so
//     after_content stays NULL.
const (
	AfterUnknown  = 0
	AfterWritten  = 1
	AfterDeleted  = 2
	AfterTooLarge = 3
)

// SetAfter records what the file looked like after the operation that created
// row id (see the after_state values above).
func (s *Store) SetAfter(ctx context.Context, id int64, exists bool, data []byte) error {
	state := AfterDeleted
	var content []byte
	switch {
	case !exists:
	case len(data) > MaxAfterBytes:
		state = AfterTooLarge
	default:
		state = AfterWritten
		content = data
		if content == nil {
			content = []byte{}
		}
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE checkpoints SET after_state=?, after_content=? WHERE id=?`,
		state, content, id)
	return err
}

// SaveVersion records a checkpoint with explicit time and metadata.
func (s *Store) SaveVersion(ctx context.Context, sessionID, path string, existed bool, content []byte, at time.Time, runID, operation string) error {
	return s.saveVersion(ctx, sessionID, path, existed, content, at, runID, operation, "")
}

// SaveVersionAtRoot records the canonical workspace root alongside the file
// snapshot. Root resolution happens before the write, at the same boundary as
// the captured previous contents.
func (s *Store) SaveVersionAtRoot(ctx context.Context, sessionID, root, path string, existed bool, content []byte, at time.Time, runID, operation string) error {
	rootIdentity, err := WorkspaceRootIdentity(root)
	if err != nil {
		return err
	}
	return s.saveVersion(ctx, sessionID, path, existed, content, at, runID, operation, rootIdentity)
}

func (s *Store) saveVersion(ctx context.Context, sessionID, path string, existed bool, content []byte, at time.Time, runID, operation, workspaceRoot string) error {
	_, err := s.insertVersion(ctx, sessionID, path, existed, content, at, runID, operation, workspaceRoot, "")
	return err
}

func (s *Store) insertVersion(ctx context.Context, sessionID, path string, existed bool, content []byte, at time.Time, runID, operation, workspaceRoot, origin string) (int64, error) {
	flag := 0
	if existed {
		flag = 1
	}
	if content == nil {
		content = []byte{}
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO checkpoints(session_id,path,existed,content,created_at,run_id,operation,workspace_root,origin) VALUES(?,?,?,?,?,?,?,?,?)`,
		sessionID, path, flag, content, at.UnixMilli(), runID, operation, workspaceRoot, origin)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Original returns each path's earliest checkpoint (the state before the session).
func (s *Store) Original(ctx context.Context, sessionID string) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT path, existed, content, workspace_root FROM checkpoints c
WHERE session_id=?
  AND id=(SELECT MIN(id) FROM checkpoints WHERE session_id=c.session_id AND path=c.path)
ORDER BY path`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var (
			path          string
			existed       int
			content       []byte
			workspaceRoot string
		)
		if err := rows.Scan(&path, &existed, &content, &workspaceRoot); err != nil {
			return nil, err
		}
		out = append(out, Entry{Path: path, Existed: existed == 1, Content: content, WorkspaceRoot: workspaceRoot})
	}
	return out, rows.Err()
}

// Snapshot returns each path's newest checkpoint created at or before at, i.e.
// the file state as of that moment. An empty result means no checkpoint was
// recorded yet.
func (s *Store) Snapshot(ctx context.Context, sessionID string, at int64) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT c.path, c.existed, c.content, c.workspace_root FROM checkpoints c
WHERE c.session_id=? AND c.created_at<=?
  AND c.id=(SELECT MAX(id) FROM checkpoints x
            WHERE x.session_id=c.session_id AND x.path=c.path AND x.created_at<=?)
ORDER BY c.path`, sessionID, at, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var (
			path          string
			existed       int
			content       []byte
			workspaceRoot string
		)
		if err := rows.Scan(&path, &existed, &content, &workspaceRoot); err != nil {
			return nil, err
		}
		out = append(out, Entry{Path: path, Existed: existed == 1, Content: content, WorkspaceRoot: workspaceRoot})
	}
	return out, rows.Err()
}

// Touched reports whether the session recorded any checkpoint in the inclusive
// range [from, to], so a conversation turn can be marked when it changed files.
func (s *Store) Touched(ctx context.Context, sessionID string, from, to int64) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM checkpoints WHERE session_id=? AND created_at>=? AND created_at<=?`,
		sessionID, from, to).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// DeleteAfter removes checkpoints recorded after a rewind target. They belong
// to the conversation branch that was discarded.
func (s *Store) DeleteAfter(ctx context.Context, sessionID string, at int64) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM checkpoints WHERE session_id=? AND created_at>?`, sessionID, at)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// Change is one file difference between the workspace and a checkpoint
// snapshot. Action is "restored" (file is missing and will be recreated),
// "modified" (content differs) or "deleted" (the session created the file).
type Change struct {
	Path   string `json:"path"`
	Action string `json:"action"`
}

// Preview computes the changes that Revert would make and a revision for the
// exact current workspace state and checkpoint set. Callers must submit this
// revision when applying a restore so edits made after review are not silently
// overwritten and a lost response cannot be replayed against a newer state.
func Preview(root, sessionID string, entries []Entry) (string, []Change, error) {
	rootIdentity, err := validateRecordedWorkspaceRoot(root, entries)
	if err != nil {
		return "", nil, err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", nil, err
	}
	defer dir.Close()

	h := sha256.New()
	_, _ = h.Write([]byte("createcode-checkpoint-preview-v1\x00"))
	writeRevisionField(h, []byte(sessionID))
	writeRevisionField(h, []byte(rootIdentity))
	writeRevisionField(h, []byte(strconv.Itoa(len(entries))))
	var changes []Change
	for _, e := range entries {
		rel := filepath.FromSlash(e.Path)
		if !filepath.IsLocal(rel) {
			return "", nil, fmt.Errorf("checkpoint path escapes workspace: %q", e.Path)
		}
		writeRevisionField(h, []byte(e.Path))
		writeRevisionField(h, []byte(e.WorkspaceRoot))
		writeRevisionBool(h, e.Existed)
		writeRevisionField(h, e.Content)

		f, err := dir.Open(rel)
		if err != nil {
			if !isMissing(err) {
				return "", nil, err
			}
			writeRevisionBool(h, false)
			if e.Existed {
				changes = append(changes, Change{Path: e.Path, Action: "restored"})
			}
			continue
		}
		current, readErr := io.ReadAll(f)
		closeErr := f.Close()
		if readErr != nil {
			return "", nil, readErr
		}
		if closeErr != nil {
			return "", nil, closeErr
		}
		writeRevisionBool(h, true)
		writeRevisionField(h, current)
		switch {
		case !e.Existed:
			changes = append(changes, Change{Path: e.Path, Action: "deleted"})
		case !bytes.Equal(current, e.Content):
			changes = append(changes, Change{Path: e.Path, Action: "modified"})
		}
	}
	return hex.EncodeToString(h.Sum(nil)), changes, nil
}

func writeRevisionField(w io.Writer, value []byte) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	_, _ = w.Write(size[:])
	_, _ = w.Write(value)
}

func writeRevisionBool(w io.Writer, value bool) {
	if value {
		_, _ = w.Write([]byte{1})
		return
	}
	_, _ = w.Write([]byte{0})
}

// WorkspaceRootIdentity returns a stable identity for an existing workspace
// directory. On Windows this includes the resolved handle path and file ID so
// a retargeted junction or a replaced directory at the same path is detected.
func WorkspaceRootIdentity(root string) (string, error) {
	_, identity, err := resolveWorkspaceRoot(root)
	return identity, err
}

// ValidateWorkspaceRoot ensures saved entries still refer to the root that
// contained their original files. Legacy entries without a saved identity are
// allowed only when the session path itself is already the resolved path.
func ValidateWorkspaceRoot(root, sessionRoot string, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	rootPath, rootIdentity, err := resolveWorkspaceRoot(root)
	if err != nil {
		return err
	}
	if strings.TrimSpace(sessionRoot) == "" {
		sessionRoot = root
	}
	legacySessionRoot, err := filepath.Abs(strings.TrimSpace(sessionRoot))
	if err != nil {
		return err
	}
	legacySessionRoot = filepath.Clean(legacySessionRoot)
	for _, entry := range entries {
		if entry.WorkspaceRoot == "" {
			if !sameRootPath(legacySessionRoot, rootPath) {
				return fmt.Errorf("checkpoint workspace identity is not recorded and the session path is an alias")
			}
			continue
		}
		if !sameRootIdentity(entry.WorkspaceRoot, rootIdentity) {
			return fmt.Errorf("checkpoint workspace identity does not match the session workspace")
		}
	}
	return nil
}

func validateRecordedWorkspaceRoot(root string, entries []Entry) (string, error) {
	if len(entries) == 0 {
		return WorkspaceRootIdentity(root)
	}
	rootIdentity, err := WorkspaceRootIdentity(root)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.WorkspaceRoot != "" && !sameRootIdentity(entry.WorkspaceRoot, rootIdentity) {
			return "", fmt.Errorf("checkpoint workspace identity does not match the current workspace")
		}
	}
	return rootIdentity, nil
}

func sameRootIdentity(left, right string) bool {
	left, right = filepath.Clean(left), filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func sameRootPath(left, right string) bool {
	left, right = filepath.Clean(left), filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

// Diff reports which files under root would change if entries were applied.
func Diff(root string, entries []Entry) ([]Change, error) {
	if _, err := validateRecordedWorkspaceRoot(root, entries); err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	var out []Change
	for _, e := range entries {
		rel := filepath.FromSlash(e.Path)
		if !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("checkpoint path escapes workspace: %q", e.Path)
		}
		f, err := dir.Open(rel)
		if err != nil {
			if !isMissing(err) {
				return nil, err
			}
			if e.Existed {
				out = append(out, Change{Path: e.Path, Action: "restored"})
			}
			continue
		}
		current, readErr := io.ReadAll(f)
		f.Close()
		if readErr != nil {
			return nil, readErr
		}
		switch {
		case !e.Existed:
			out = append(out, Change{Path: e.Path, Action: "deleted"})
		case !bytes.Equal(current, e.Content):
			out = append(out, Change{Path: e.Path, Action: "modified"})
		}
	}
	return out, nil
}

// Revert restores each file to its earliest checkpoint; files the session
// created are deleted.
type RevertError struct {
	path     string
	Restored int
	Deleted  int
	cause    error
}

func (e *RevertError) Error() string {
	return fmt.Sprintf("checkpoint restore failed at %q after restoring %d and deleting %d file(s): %v", e.path, e.Restored, e.Deleted, e.cause)
}

func (e *RevertError) Unwrap() error { return e.cause }

func Revert(root string, entries []Entry) (restored, deleted int, err error) {
	if _, err := validateRecordedWorkspaceRoot(root, entries); err != nil {
		return 0, 0, err
	}
	for _, e := range entries {
		rel := filepath.FromSlash(e.Path)
		if !filepath.IsLocal(rel) {
			return 0, 0, fmt.Errorf("checkpoint path escapes workspace: %q", e.Path)
		}
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return 0, 0, err
	}
	defer dir.Close()
	for _, e := range entries {
		rel := filepath.FromSlash(e.Path)
		if !e.Existed {
			if rmErr := dir.Remove(rel); rmErr == nil {
				deleted++
			} else if !isMissing(rmErr) {
				return restored, deleted, &RevertError{path: e.Path, Restored: restored, Deleted: deleted, cause: rmErr}
			}
			continue
		}
		if err := dir.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
			return restored, deleted, &RevertError{path: e.Path, Restored: restored, Deleted: deleted, cause: err}
		}
		if err := dir.WriteFile(rel, e.Content, 0o644); err != nil {
			return restored, deleted, &RevertError{path: e.Path, Restored: restored, Deleted: deleted, cause: err}
		}
		restored++
	}
	return restored, deleted, nil
}

// isMissing reports whether err means the path is not there. On Unix, a path
// whose parent is a regular file ("z/blocked.txt" with "z" a file) fails with
// ENOTDIR rather than ENOENT; Windows reports the same case as not found.
func isMissing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
