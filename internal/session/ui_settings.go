package session

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/migrate"
)

type UISettings struct {
	NotificationRetentionDays int      `json:"notificationRetentionDays"`
	HomeSections              []string `json:"homeSections"`
	RestoreTabs               bool     `json:"restoreTabs"`
	NewsFeedURL               string   `json:"newsFeedURL"`
}

var ErrUISettingsConflict = errors.New("UI settings changed")
var ErrUISettingsIdempotency = errors.New("idempotency key reused with different settings")

func DefaultUISettings() UISettings {
	return UISettings{NotificationRetentionDays: 30, HomeSections: []string{"tasks", "projects", "news"}, RestoreTabs: true}
}

func (settings UISettings) Validate() error {
	if settings.NotificationRetentionDays < 1 || settings.NotificationRetentionDays > 3650 {
		return errors.New("notificationRetentionDays must be between 1 and 3650")
	}
	if len(settings.HomeSections) > 3 {
		return errors.New("homeSections contains too many sections")
	}
	seen := map[string]bool{}
	for _, section := range settings.HomeSections {
		if (section != "tasks" && section != "projects" && section != "news") || seen[section] {
			return errors.New("homeSections must contain distinct tasks, projects, or news entries")
		}
		seen[section] = true
	}
	if settings.NewsFeedURL != "" {
		u, err := url.Parse(settings.NewsFeedURL)
		if err != nil || len(settings.NewsFeedURL) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
			return errors.New("newsFeedURL must be a public HTTPS URL without credentials, query, or fragment")
		}
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || strings.HasSuffix(host, ".localhost") || !strings.Contains(host, ".") {
			return errors.New("newsFeedURL must use a public hostname")
		}
		if ip := net.ParseIP(host); ip != nil && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback()) {
			return errors.New("newsFeedURL must use a public host")
		}
	}
	return nil
}

func migrateUISettings(ctx context.Context, r migrate.Runner) error {
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS ui_settings (subject TEXT PRIMARY KEY, payload TEXT NOT NULL, revision INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS ui_settings_requests (key TEXT PRIMARY KEY, request_hash TEXT NOT NULL, payload TEXT NOT NULL, revision INTEGER NOT NULL, expires_at INTEGER NOT NULL)`,
	} {
		if _, err := r.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	return nil
}

func uiSettingsETag(revision int64) string { return fmt.Sprintf(`"ui-%d"`, revision) }

func (s *Store) ReadUISettings(ctx context.Context) (UISettings, string, error) {
	settings := DefaultUISettings()
	var raw string
	var revision int64
	err := s.db.QueryRowContext(ctx, `SELECT payload,revision FROM ui_settings WHERE subject='desktop'`).Scan(&raw, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, uiSettingsETag(0), nil
	}
	if err != nil {
		return settings, "", err
	}
	if err = json.Unmarshal([]byte(raw), &settings); err != nil {
		return settings, "", err
	}
	return settings, uiSettingsETag(revision), nil
}

func (s *Store) WriteUISettings(ctx context.Context, expected string, settings UISettings, key string) (UISettings, string, error) {
	if err := settings.Validate(); err != nil {
		return settings, "", err
	}
	if key == "" || len(key) > 200 {
		return settings, "", errors.New("idempotency key must be between 1 and 200 characters")
	}
	raw, _ := json.Marshal(settings)
	sum := sha256.Sum256(raw)
	fingerprint := hex.EncodeToString(sum[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return settings, "", err
	}
	defer tx.Rollback()
	var replayHash, replayRaw string
	var replayRevision int64
	err = tx.QueryRowContext(ctx, `SELECT request_hash,payload,revision FROM ui_settings_requests WHERE key=? AND expires_at>?`, key, time.Now().UnixMilli()).Scan(&replayHash, &replayRaw, &replayRevision)
	if err == nil {
		if replayHash != fingerprint {
			return settings, "", ErrUISettingsIdempotency
		}
		if err = json.Unmarshal([]byte(replayRaw), &settings); err != nil {
			return settings, "", err
		}
		return settings, uiSettingsETag(replayRevision), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return settings, "", err
	}
	var revision int64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM ui_settings WHERE subject='desktop'`).Scan(&revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return settings, "", err
	}
	if expected != uiSettingsETag(revision) {
		return settings, "", ErrUISettingsConflict
	}
	revision++
	if _, err = tx.ExecContext(ctx, `INSERT INTO ui_settings(subject,payload,revision) VALUES('desktop',?,?) ON CONFLICT(subject) DO UPDATE SET payload=excluded.payload,revision=excluded.revision`, string(raw), revision); err != nil {
		return settings, "", err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM ui_settings_requests WHERE expires_at<=?`, time.Now().UnixMilli()); err != nil {
		return settings, "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ui_settings_requests(key,request_hash,payload,revision,expires_at) VALUES(?,?,?,?,?)`, key, fingerprint, string(raw), revision, time.Now().Add(24*time.Hour).UnixMilli()); err != nil {
		return settings, "", err
	}
	if err = tx.Commit(); err != nil {
		return settings, "", err
	}
	return settings, uiSettingsETag(revision), nil
}

func (s *Store) PruneReadNotifications(ctx context.Context, days int, now time.Time) (int64, error) {
	if days < 1 || days > 3650 {
		return 0, errors.New("invalid notification retention")
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM notifications WHERE read_at>0 AND read_at<? AND (incident_id='' OR resolved_at>0)`, now.Add(-time.Duration(days)*24*time.Hour).UnixMilli())
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
