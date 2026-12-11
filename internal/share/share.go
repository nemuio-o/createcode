// Package share stores read-only, expiring snapshots of sessions.
package share

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/gitops"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

const (
	// DefaultTTL is the lifetime used when no TTL is requested.
	DefaultTTL = 7 * 24 * time.Hour
	// MaxTTL is the longest lifetime a share may have.
	MaxTTL = 30 * 24 * time.Hour

	tokenBytes = 32
	tokenLen   = 52
)

var (
	// ErrNotFound means no share exists for the token.
	ErrNotFound = errors.New("share not found")
	// ErrExpired means the share existed but its TTL has elapsed.
	ErrExpired = errors.New("share expired")
	// ErrInvalidToken means the token is not a well-formed share token.
	ErrInvalidToken = errors.New("invalid share token")
	// ErrInvalidTTL means the requested lifetime is not positive.
	ErrInvalidTTL = errors.New("invalid share ttl")
	// ErrTTLTooLong means the requested lifetime exceeds MaxTTL.
	ErrTTLTooLong = fmt.Errorf("share ttl exceeds %s", MaxTTL)
)

var tokenEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// Message is one sanitized entry of the shared conversation. Only the role,
// the text, and tool names are retained; tool arguments are never stored.
type Message struct {
	Role  string   `json:"role"`
	Text  string   `json:"text,omitempty"`
	Tools []string `json:"tools,omitempty"`
}

// DiffFile is one changed file in the session's workspace at snapshot time.
type DiffFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

// DiffSummary is the change summary captured with the snapshot.
type DiffSummary struct {
	Files        []DiffFile `json:"files,omitempty"`
	FilesChanged int        `json:"files_changed"`
}

// Snapshot is the persisted form of a shared session.
type Snapshot struct {
	Token     string      `json:"token"`
	SessionID string      `json:"session_id"`
	Title     string      `json:"title"`
	CreatedAt int64       `json:"created_at"`
	ExpiresAt int64       `json:"expires_at"`
	Messages  []Message   `json:"messages"`
	Diff      DiffSummary `json:"diff"`
}

// Entry is the list view of a share, without its conversation.
type Entry struct {
	Token     string `json:"token"`
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"`
}

// ListResponse is the body returned by the shares list endpoint.
type ListResponse struct {
	Items []Entry `json:"items"`
}

// CreateRequest is the body accepted by the share create endpoint. Either
// session_id or session names the session to snapshot.
type CreateRequest struct {
	SessionID string `json:"session_id,omitempty"`
	Session   string `json:"session,omitempty"`
	TTL       string `json:"ttl,omitempty"`
}

// CreateResponse is returned after a share is created.
type CreateResponse struct {
	Token     string `json:"token"`
	SessionID string `json:"session_id"`
	ExpiresAt int64  `json:"expires_at"`
	URL       string `json:"url"`
}

// RevokeResponse confirms that a share was revoked.
type RevokeResponse struct {
	Token   string `json:"token"`
	Revoked bool   `json:"revoked"`
}

// Source supplies the session data a snapshot is built from. *session.Store
// satisfies it.
type Source interface {
	GetSession(ctx context.Context, id string) (*session.Session, error)
	Messages(ctx context.Context, id string) ([]session.StoredMessage, error)
}

// Store persists snapshots as JSON files in one directory.
type Store struct {
	dir string
}

// DefaultDir returns the snapshot directory (CREATECODE_SHARES_DIR or
// ~/.createcode/shares).
func DefaultDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("CREATECODE_SHARES_DIR")); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".createcode", "shares"), nil
}

// Open returns a Store using DefaultDir.
func Open() (*Store, error) {
	dir, err := DefaultDir()
	if err != nil {
		return nil, err
	}
	return NewStore(dir), nil
}

// NewStore returns a Store rooted at dir. The directory is created on the
// first successful write.
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

// Dir reports the directory snapshots are stored in.
func (s *Store) Dir() string { return s.dir }

// ParseTTL parses a lifetime such as "7d", "168h", or "30m".
func ParseTTL(raw string) (time.Duration, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return DefaultTTL, nil
	}
	if strings.HasSuffix(strings.ToLower(value), "d") {
		days, err := strconv.Atoi(value[:len(value)-1])
		if err != nil {
			return 0, ErrInvalidTTL
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	ttl, err := time.ParseDuration(value)
	if err != nil {
		return 0, ErrInvalidTTL
	}
	return ttl, nil
}

// NormalizeTTL applies the default and enforces the maximum.
func NormalizeTTL(ttl time.Duration) (time.Duration, error) {
	if ttl == 0 {
		return DefaultTTL, nil
	}
	if ttl < 0 {
		return 0, ErrInvalidTTL
	}
	if ttl > MaxTTL {
		return 0, ErrTTLTooLong
	}
	return ttl, nil
}

// ValidToken reports whether token is a well-formed share token.
func ValidToken(token string) bool {
	if len(token) != tokenLen {
		return false
	}
	_, err := tokenEncoding.DecodeString(token)
	return err == nil
}

// Create builds and persists a snapshot for sessionID.
func (s *Store) Create(ctx context.Context, src Source, sessionID string, ttl time.Duration) (*Snapshot, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("session id required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ttl, err := NormalizeTTL(ttl)
	if err != nil {
		return nil, err
	}
	sess, err := src.GetSession(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("load session %s: %w", sessionID, err)
	}
	stored, err := src.Messages(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("load session messages: %w", err)
	}
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	snap := &Snapshot{
		Token:     token,
		SessionID: sess.ID,
		Title:     MaskText(sess.Title),
		CreatedAt: now.UnixMilli(),
		ExpiresAt: now.Add(ttl).UnixMilli(),
		Messages:  buildMessages(stored),
		Diff:      summarizeDiff(ctx, sess.CWD),
	}
	if err := s.write(snap); err != nil {
		return nil, err
	}
	return snap, nil
}

// Get returns a live snapshot. An expired snapshot is deleted and reported as
// ErrExpired.
func (s *Store) Get(ctx context.Context, token string) (*Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snap, err := s.read(token)
	if err != nil {
		return nil, err
	}
	if time.Now().UnixMilli() >= snap.ExpiresAt {
		_ = s.remove(token)
		return nil, ErrExpired
	}
	return snap, nil
}

// List returns live shares, newest first, pruning expired files as it goes.
func (s *Store) List(ctx context.Context) ([]Entry, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Entry{}, nil
		}
		return nil, err
	}
	now := time.Now().UnixMilli()
	out := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		token := strings.TrimSuffix(entry.Name(), ".json")
		snap, readErr := s.read(token)
		if readErr != nil {
			continue
		}
		if now >= snap.ExpiresAt {
			_ = s.remove(token)
			continue
		}
		out = append(out, Entry{
			Token:     snap.Token,
			SessionID: snap.SessionID,
			Title:     snap.Title,
			CreatedAt: snap.CreatedAt,
			ExpiresAt: snap.ExpiresAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt == out[j].CreatedAt {
			return out[i].Token < out[j].Token
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out, nil
}

// Revoke deletes a share immediately.
func (s *Store) Revoke(token string) error {
	if !ValidToken(token) {
		return ErrInvalidToken
	}
	err := os.Remove(filepath.Join(s.dir, token+".json"))
	if err != nil {
		if os.IsNotExist(err) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (s *Store) read(token string) (*Snapshot, error) {
	if !ValidToken(token) {
		return nil, ErrInvalidToken
	}
	data, err := os.ReadFile(filepath.Join(s.dir, token+".json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("decode share: %w", err)
	}
	if snap.Token != token {
		return nil, ErrNotFound
	}
	return &snap, nil
}

func (s *Store) remove(token string) error {
	return os.Remove(filepath.Join(s.dir, token+".json"))
}

func (s *Store) write(snap *Snapshot) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(s.dir, ".share-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpName, filepath.Join(s.dir, snap.Token+".json"))
}

func newToken() (string, error) {
	buf := make([]byte, tokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return tokenEncoding.EncodeToString(buf), nil
}

func buildMessages(stored []session.StoredMessage) []Message {
	out := make([]Message, 0, len(stored))
	for _, item := range stored {
		msg := Message{Role: string(item.Message.Role)}
		if item.Message.Content != "" {
			msg.Text = MaskText(item.Message.Content)
		}
		if len(item.Message.ToolCalls) > 0 {
			msg.Tools = make([]string, 0, len(item.Message.ToolCalls))
			for _, call := range item.Message.ToolCalls {
				if name := strings.TrimSpace(call.Function.Name); name != "" {
					msg.Tools = append(msg.Tools, name)
				}
			}
		}
		if len(msg.Tools) == 0 && item.Message.Role == provider.Role("tool") {
			if name := strings.TrimSpace(item.Message.Name); name != "" {
				msg.Tools = []string{name}
			}
		}
		if msg.Text == "" && len(msg.Tools) == 0 {
			continue
		}
		out = append(out, msg)
	}
	return out
}

func summarizeDiff(ctx context.Context, cwd string) DiffSummary {
	out := DiffSummary{}
	if strings.TrimSpace(cwd) == "" || !gitops.IsRepo(ctx, cwd) {
		return out
	}
	status, err := gitops.Status(ctx, cwd)
	if err != nil {
		return out
	}
	for _, file := range status.Files {
		out.Files = append(out.Files, DiffFile{Path: file.Path, Status: fileStatus(file)})
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Path < out.Files[j].Path })
	out.FilesChanged = len(out.Files)
	return out
}

func fileStatus(file gitops.FileStatus) string {
	if file.Untracked() {
		return "untracked"
	}
	if file.Index != ' ' && file.Index != '?' {
		return string(file.Index)
	}
	if file.Worktree != ' ' && file.Worktree != '?' {
		return string(file.Worktree)
	}
	return "modified"
}
