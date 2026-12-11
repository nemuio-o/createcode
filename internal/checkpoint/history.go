package checkpoint

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Version is one saved file snapshot in a path's history. The unexported
// content is used by Restore; JSON output only carries metadata.
type Version struct {
	Index     int    `json:"index"`
	Path      string `json:"path"`
	SessionID string `json:"session_id"`
	RunID     string `json:"run_id,omitempty"`
	CreatedAt int64  `json:"created_at"`
	Time      string `json:"time"`
	Size      int    `json:"size"`
	Hash      string `json:"hash"`
	Operation string `json:"operation"`
	Existed   bool   `json:"existed"`
	Binary    bool   `json:"binary"`
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	// Origin is who caused the row: "agent", "user" or "restore". Rows written
	// before the column existed report "agent".
	Origin string `json:"origin"`

	ID            int64 `json:"-"`
	content       []byte
	workspaceRoot string
	origin        string
	afterState    int
	afterContent  []byte
}

// RestoreResult describes a restore (or, when apply is false, a preview).
type RestoreResult struct {
	Path      string `json:"path"`
	SessionID string `json:"session_id"`
	RunID     string `json:"run_id,omitempty"`
	Operation string `json:"operation"`
	Hash      string `json:"hash"`
	Size      int    `json:"size"`
	Time      string `json:"time"`
	Changed   bool   `json:"changed"`
	Restored  bool   `json:"restored"`
	UndoSaved bool   `json:"undo_saved"`
	Binary    bool   `json:"binary"`
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
}

// historyRel validates and normalizes a workspace-relative checkpoint path.
func historyRel(path string) (string, error) {
	rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(path)))
	if rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("path escapes the workspace: %q", path)
	}
	return rel, nil
}

// historyRecord is one checkpoint row for a workspace path, already filtered to
// the current workspace identity.
type historyRecord struct {
	id            int64
	sessionID     string
	path          string
	existed       bool
	content       []byte
	createdAt     int64
	runID         string
	operation     string
	workspaceRoot string
	sessionRoot   string
	origin        string
	afterState    int
	afterContent  []byte
}

// historyRecords loads a path's checkpoint rows in ascending (oldest first)
// order, keeping only rows that belong to the current workspace root. An empty
// sessionID means every session.
func (s *Store) historyRecords(ctx context.Context, root, rel, sessionID string) ([]historyRecord, string, error) {
	rootPath, rootIdentity, err := resolveWorkspaceRoot(root)
	if err != nil {
		return nil, "", err
	}
	legacyRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, "", err
	}
	legacyRoot = filepath.Clean(legacyRoot)
	if !sameRootPath(legacyRoot, rootPath) {
		legacyRoot = ""
	}
	query := `
SELECT c.id, c.session_id, c.path, c.existed, c.content, c.created_at, c.run_id, c.operation, c.workspace_root, COALESCE(s.cwd, ''), c.origin, c.after_state, c.after_content
FROM checkpoints c LEFT JOIN sessions s ON s.id=c.session_id WHERE c.path=?`
	args := []any{filepath.ToSlash(rel)}
	if strings.TrimSpace(sessionID) != "" {
		query += ` AND c.session_id=?`
		args = append(args, sessionID)
	}
	query += ` ORDER BY c.created_at, c.id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var records []historyRecord
	for rows.Next() {
		var (
			rec     historyRecord
			existed int
		)
		if err := rows.Scan(&rec.id, &rec.sessionID, &rec.path, &existed, &rec.content,
			&rec.createdAt, &rec.runID, &rec.operation, &rec.workspaceRoot, &rec.sessionRoot,
			&rec.origin, &rec.afterState, &rec.afterContent); err != nil {
			return nil, "", err
		}
		rec.existed = existed == 1
		if rec.workspaceRoot != "" {
			if sameRootIdentity(rec.workspaceRoot, rootIdentity) {
				records = append(records, rec)
			}
		} else if legacyRoot != "" && filepath.Clean(rec.sessionRoot) == legacyRoot {
			records = append(records, rec)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	return records, rootIdentity, nil
}

// History returns a path's saved snapshots, newest first. An empty sessionID
// means every session. limit <= 0 returns all matching snapshots. Diffs compare
// a snapshot with the next recorded snapshot (or the current file for the
// newest one); binary files report no line statistics.
func (s *Store) History(ctx context.Context, root, path, sessionID string, limit int) ([]Version, error) {
	rel, err := historyRel(path)
	if err != nil {
		return nil, err
	}
	records, rootIdentity, err := s.historyRecords(ctx, root, rel, sessionID)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []Version{}, nil
	}

	current, _, err := readWorkspaceFile(root, rel)
	if err != nil {
		return nil, err
	}

	versions := make([]Version, 0, len(records))
	for i, rec := range records {
		next := current
		if i+1 < len(records) {
			next = records[i+1].content
		}
		added, removed, binary := diffStats(rec.content, next)
		operation := rec.operation
		if operation == "" {
			operation = "write"
		}
		origin := rec.origin
		if origin == "" {
			origin = OriginAgent
		}
		versions = append(versions, Version{
			Path:          filepath.ToSlash(rec.path),
			SessionID:     rec.sessionID,
			RunID:         rec.runID,
			CreatedAt:     rec.createdAt,
			Time:          time.UnixMilli(rec.createdAt).UTC().Format(time.RFC3339),
			Size:          len(rec.content),
			Hash:          contentHash(rec.content),
			Operation:     operation,
			Existed:       rec.existed,
			Binary:        binary,
			Added:         added,
			Removed:       removed,
			Origin:        origin,
			ID:            rec.id,
			content:       rec.content,
			workspaceRoot: rootIdentity,
			origin:        rec.origin,
			afterState:    rec.afterState,
			afterContent:  rec.afterContent,
		})
	}
	if limit > 0 && len(versions) > limit {
		versions = versions[len(versions)-limit:]
	}
	for i, j := 0, len(versions)-1; i < j; i, j = i+1, j-1 {
		versions[i], versions[j] = versions[j], versions[i]
	}
	for i := range versions {
		versions[i].Index = i + 1
	}
	return versions, nil
}

// Proposal is the AI's last written version of a file (the "back to the AI's
// proposal" target), as GET /files/history reports it.
type Proposal struct {
	Available      bool   `json:"available"`
	Index          int    `json:"index"`
	RunID          string `json:"run_id"`
	CreatedAt      int64  `json:"created_at"`
	MatchesCurrent bool   `json:"matches_current"`
	// Reason is "" when available, otherwise "none", "too_large" or "legacy".
	Reason string `json:"reason"`
	ETag   string `json:"etag"`

	ID           int64 `json:"-"`
	afterExisted bool
	afterContent []byte
}

// Proposal selects the newest row for a path whose origin is "agent" (or empty,
// the legacy value) and describes whether its after state can be restored (see
// the after_state values in checkpoint.go). The current file content is read to
// compute MatchesCurrent.
func (s *Store) Proposal(ctx context.Context, root, path, sessionID string) (Proposal, error) {
	rel, err := historyRel(path)
	if err != nil {
		return Proposal{}, err
	}
	records, _, err := s.historyRecords(ctx, root, rel, sessionID)
	if err != nil {
		return Proposal{}, err
	}
	current, currentExists, err := readWorkspaceFile(root, rel)
	if err != nil {
		return Proposal{}, err
	}
	etag := ""
	if currentExists {
		etag = `"` + contentHash(current) + `"`
	}
	// Walk newest first for the last agent/legacy row.
	for i := len(records) - 1; i >= 0; i-- {
		rec := records[i]
		if rec.origin != "" && rec.origin != OriginAgent {
			continue
		}
		p := Proposal{Index: len(records) - i, RunID: rec.runID, CreatedAt: rec.createdAt, ETag: etag, ID: rec.id}
		switch rec.afterState {
		case AfterWritten:
			p.Available = true
			p.afterExisted = true
			p.afterContent = rec.afterContent
			if p.afterContent == nil {
				p.afterContent = []byte{}
			}
			p.MatchesCurrent = currentExists && bytes.Equal(current, p.afterContent)
		case AfterDeleted:
			// The agent deleted the file; going back means deleting it again.
			p.Available = true
			p.MatchesCurrent = !currentExists
		case AfterTooLarge:
			p.Reason = "too_large"
		default:
			// After state not recorded (legacy row, failed write, or a tool
			// without an after hook): unknown, so never restorable.
			p.Reason = "legacy"
		}
		return p, nil
	}
	return Proposal{Available: false, Reason: "none", ETag: etag}, nil
}

// Restore returns a file to the snapshot in v. With apply=false it reports the
// difference without touching the file. Applying saves the current content as a
// new checkpoint first, so the restore itself can be reverted, then replaces
// the file atomically (temporary file in the same directory, then rename).
func (s *Store) Restore(ctx context.Context, root string, v Version, apply bool) (RestoreResult, error) {
	rootPath, rootIdentity, err := resolveWorkspaceRoot(root)
	if err != nil {
		return RestoreResult{}, err
	}
	if v.workspaceRoot != "" {
		if !sameRootIdentity(v.workspaceRoot, rootIdentity) {
			return RestoreResult{}, fmt.Errorf("history workspace identity does not match the current workspace")
		}
	} else {
		legacyRoot, err := filepath.Abs(root)
		if err != nil || !sameRootPath(filepath.Clean(legacyRoot), rootPath) {
			return RestoreResult{}, fmt.Errorf("history workspace identity is not recorded for this path alias")
		}
	}
	rel, err := historyRel(v.Path)
	if err != nil {
		return RestoreResult{}, err
	}
	current, currentExists, err := readWorkspaceFile(root, rel)
	if err != nil {
		return RestoreResult{}, err
	}
	changed := currentExists != v.Existed || (v.Existed && !bytes.Equal(current, v.content))
	added, removed, binary := diffStats(current, v.content)
	if !v.Existed {
		added, removed, binary = diffStats(current, nil)
	}
	res := RestoreResult{
		Path:      filepath.ToSlash(rel),
		SessionID: v.SessionID,
		RunID:     v.RunID,
		Operation: v.Operation,
		Hash:      v.Hash,
		Size:      v.Size,
		Time:      v.Time,
		Changed:   changed,
		Binary:    binary,
		Added:     added,
		Removed:   removed,
	}
	if !apply || !changed {
		return res, nil
	}

	sessionID := v.SessionID
	if strings.TrimSpace(sessionID) == "" {
		sessionID = "history"
	}
	undoOp := "write"
	if !v.Existed {
		undoOp = "delete"
	}
	if _, err := s.SaveOpAtRootID(ctx, sessionID, root, filepath.ToSlash(rel), currentExists, current, "", undoOp, OriginRestore); err != nil {
		return RestoreResult{}, fmt.Errorf("save restore checkpoint: %w", err)
	}
	res.UndoSaved = true

	dir, err := os.OpenRoot(root)
	if err != nil {
		return RestoreResult{}, err
	}
	defer dir.Close()
	if !v.Existed {
		if currentExists {
			if err := dir.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return RestoreResult{}, err
			}
		}
		res.Restored = true
		return res, nil
	}
	if err := writeAtomic(dir, rel, v.content); err != nil {
		return RestoreResult{}, err
	}
	got, err := dir.ReadFile(rel)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("verify restored file: %w", err)
	}
	if !bytes.Equal(got, v.content) {
		return RestoreResult{}, fmt.Errorf("verify restored file: content mismatch")
	}
	res.Restored = true
	return res, nil
}

// ProposalRestoreResult describes applying (or previewing) a proposal restore.
type ProposalRestoreResult struct {
	Path     string
	Session  string
	Restored bool
	ETag     string
}

// RestoreProposal writes the AI's last proposal for a file back over the current
// content. It is the server-side undo for a user edit: the current content is
// saved as an origin "restore" row first, then the proposal is written atomically
// (or the file is deleted when the proposal was a deletion). The caller must
// verify the file did not change between reading the proposal and this call; the
// sessionID only labels the saved undo row.
func (s *Store) RestoreProposal(ctx context.Context, root, path, sessionID string) (ProposalRestoreResult, error) {
	rel, err := historyRel(path)
	if err != nil {
		return ProposalRestoreResult{}, err
	}
	// Same session filter as the Proposal the caller checked the ETag against,
	// so the row restored is the row the user saw.
	proposal, err := s.Proposal(ctx, root, rel, sessionID)
	if err != nil {
		return ProposalRestoreResult{}, err
	}
	if !proposal.Available {
		return ProposalRestoreResult{}, &ProposalUnavailableError{Reason: proposal.Reason}
	}
	current, currentExists, err := readWorkspaceFile(root, rel)
	if err != nil {
		return ProposalRestoreResult{}, err
	}
	undoSession := strings.TrimSpace(sessionID)
	if undoSession == "" {
		undoSession = "files"
	}
	undoOp := "write"
	if !proposal.afterExisted {
		undoOp = "delete"
	}
	if _, err := s.SaveOpAtRootID(ctx, undoSession, root, filepath.ToSlash(rel), currentExists, current, "", undoOp, OriginRestore); err != nil {
		return ProposalRestoreResult{}, fmt.Errorf("save restore checkpoint: %w", err)
	}

	dir, err := os.OpenRoot(root)
	if err != nil {
		return ProposalRestoreResult{}, err
	}
	defer dir.Close()
	res := ProposalRestoreResult{Path: filepath.ToSlash(rel), Session: undoSession, Restored: true}
	if !proposal.afterExisted {
		if currentExists {
			if err := dir.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return ProposalRestoreResult{}, err
			}
		}
		return res, nil
	}
	if err := writeAtomic(dir, rel, proposal.afterContent); err != nil {
		return ProposalRestoreResult{}, err
	}
	got, err := dir.ReadFile(rel)
	if err != nil {
		return ProposalRestoreResult{}, fmt.Errorf("verify restored file: %w", err)
	}
	if !bytes.Equal(got, proposal.afterContent) {
		return ProposalRestoreResult{}, fmt.Errorf("verify restored file: content mismatch")
	}
	res.ETag = `"` + contentHash(proposal.afterContent) + `"`
	return res, nil
}

// ProposalUnavailableError reports why a proposal could not be restored:
// "too_large" or "legacy" (and "none" for a file the AI never wrote).
type ProposalUnavailableError struct{ Reason string }

func (e *ProposalUnavailableError) Error() string {
	return "no restorable AI proposal: " + e.Reason
}

func readWorkspaceFile(root, rel string) ([]byte, bool, error) {
	if strings.TrimSpace(root) == "" {
		return nil, false, nil
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, false, err
	}
	defer dir.Close()
	data, err := dir.ReadFile(rel)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}

func writeAtomic(dir *os.Root, rel string, data []byte) error {
	parent := filepath.Dir(rel)
	if parent != "." {
		if err := dir.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	tmp := filepath.Join(parent, ".filehist-"+hex.EncodeToString(suffix[:])+".tmp")
	if parent == "." {
		tmp = ".filehist-" + hex.EncodeToString(suffix[:]) + ".tmp"
	}
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = dir.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		_ = dir.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = dir.Remove(tmp)
		return err
	}
	if err := dir.Rename(tmp, rel); err != nil {
		_ = dir.Remove(tmp)
		return err
	}
	return nil
}

func contentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func diffStats(old, next []byte) (added, removed int, binary bool) {
	binary = looksBinary(old) || looksBinary(next)
	if binary {
		return 0, 0, true
	}
	counts := map[string]int{}
	for _, line := range splitLines(old) {
		counts[line]++
	}
	for _, line := range splitLines(next) {
		counts[line]--
	}
	for _, n := range counts {
		switch {
		case n > 0:
			removed += n
		case n < 0:
			added -= n
		}
	}
	return added, removed, false
}

func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return []string{""}
	}
	return strings.Split(text, "\n")
}

func looksBinary(data []byte) bool {
	if len(data) > 8000 {
		data = data[:8000]
	}
	return bytes.IndexByte(data, 0) >= 0
}
