package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	sqlite "modernc.org/sqlite"
)

type sqliteBackupConn interface {
	NewBackup(dstPath string) (*sqlite.Backup, error)
	NewRestore(srcPath string) (*sqlite.Backup, error)
}

// RestoreSQLiteSnapshot replaces the contents of this store's database from a
// previously staged SQLite snapshot. It first writes and verifies a separate
// rollback snapshot at rollbackPath, then runs the regular session migrations
// and validate callback against the restored database. rollbackPath is kept on
// both success and failure so the caller can expose or inspect the pre-restore
// state.
//
// The caller must hold the application's exclusive maintenance gate and must
// have quiesced all work that can mutate this database. This method protects
// against a bad snapshot or migration/validation failure, but it does not stop
// HTTP requests, workers, or other processes by itself.
func (s *Store) RestoreSQLiteSnapshot(ctx context.Context, sourcePath, rollbackPath string, validate func(context.Context, *sql.DB) error) error {
	if s == nil || s.db == nil || s.dbPath == "" {
		return errors.New("session database is unavailable")
	}
	if ctx == nil {
		return errors.New("restore context is required")
	}
	if validate == nil {
		return errors.New("restore validator is required")
	}
	if err := validateRestorePaths(s.dbPath, sourcePath, rollbackPath); err != nil {
		return err
	}
	if err := VerifySQLite(sourcePath); err != nil {
		return fmt.Errorf("selected SQLite snapshot failed integrity verification: %w", err)
	}

	rollbackDir := filepath.Dir(rollbackPath)
	if err := os.MkdirAll(rollbackDir, 0o700); err != nil {
		return fmt.Errorf("create rollback directory: %w", err)
	}
	tmp, err := os.CreateTemp(rollbackDir, ".createcode-rollback-*.db")
	if err != nil {
		return fmt.Errorf("create rollback snapshot: %w", err)
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close rollback snapshot placeholder: %w", err)
	}
	if err := os.Remove(tmpPath); err != nil {
		return fmt.Errorf("prepare rollback snapshot: %w", err)
	}
	defer os.Remove(tmpPath)

	if err := transferSQLite(ctx, s.db, tmpPath, false); err != nil {
		return fmt.Errorf("create pre-restore snapshot: %w", err)
	}
	if err := VerifySQLite(tmpPath); err != nil {
		return fmt.Errorf("pre-restore snapshot failed integrity verification: %w", err)
	}
	if err := os.Rename(tmpPath, rollbackPath); err != nil {
		return fmt.Errorf("retain pre-restore snapshot: %w", err)
	}

	applyErr := transferSQLite(ctx, s.db, sourcePath, true)
	if applyErr == nil {
		applyErr = verifySQLiteConnection(ctx, s.db)
	}
	if applyErr == nil {
		applyErr = s.migrate(ctx)
	}
	if applyErr == nil && validate != nil {
		applyErr = validate(ctx, s.db)
	}
	if applyErr == nil {
		applyErr = verifySQLiteConnection(ctx, s.db)
	}
	if applyErr == nil {
		return nil
	}

	rollbackCtx := context.WithoutCancel(ctx)
	rollbackErr := transferSQLite(rollbackCtx, s.db, rollbackPath, true)
	if rollbackErr == nil {
		rollbackErr = verifySQLiteConnection(rollbackCtx, s.db)
	}
	if rollbackErr == nil {
		rollbackErr = s.migrate(rollbackCtx)
	}
	if rollbackErr == nil && validate != nil {
		rollbackErr = validate(rollbackCtx, s.db)
	}
	if rollbackErr != nil {
		return errors.Join(fmt.Errorf("restore failed: %w", applyErr), fmt.Errorf("rollback failed; pre-restore snapshot retained at %s: %w", rollbackPath, rollbackErr))
	}
	return fmt.Errorf("restore failed; original database was restored and the pre-restore snapshot is retained: %w", applyErr)
}

func validateRestorePaths(databasePath, sourcePath, rollbackPath string) error {
	if sourcePath == "" || rollbackPath == "" {
		return errors.New("source and rollback paths are required")
	}
	sourceInfo, err := os.Stat(sourcePath)
	if err != nil {
		return fmt.Errorf("stat selected SQLite snapshot: %w", err)
	}
	if !sourceInfo.Mode().IsRegular() {
		return errors.New("selected SQLite snapshot must be a regular file")
	}
	databaseInfo, err := os.Stat(databasePath)
	if err != nil {
		return fmt.Errorf("stat current database: %w", err)
	}
	if os.SameFile(sourceInfo, databaseInfo) {
		return errors.New("selected snapshot cannot be the active database")
	}
	rollbackAbs, err := filepath.Abs(rollbackPath)
	if err != nil {
		return fmt.Errorf("resolve rollback path: %w", err)
	}
	databaseAbs, err := filepath.Abs(databasePath)
	if err != nil {
		return fmt.Errorf("resolve database path: %w", err)
	}
	if filepath.Clean(rollbackAbs) == filepath.Clean(databaseAbs) {
		return errors.New("rollback snapshot cannot replace the active database")
	}
	if _, err := os.Lstat(rollbackAbs); err == nil {
		return errors.New("rollback snapshot path already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect rollback snapshot path: %w", err)
	}
	return nil
}

func transferSQLite(ctx context.Context, db *sql.DB, path string, restore bool) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driverConn any) error {
		backupConn, ok := driverConn.(sqliteBackupConn)
		if !ok {
			return fmt.Errorf("SQLite connection does not support online backup/restore: %T", driverConn)
		}
		var backup *sqlite.Backup
		var err error
		if restore {
			backup, err = backupConn.NewRestore(path)
		} else {
			backup, err = backupConn.NewBackup(path)
		}
		if err != nil {
			return err
		}
		finished := false
		defer func() {
			if !finished {
				_ = backup.Finish()
			}
		}()
		for {
			if err := ctx.Err(); err != nil {
				finishErr := backup.Finish()
				finished = true
				return errors.Join(err, finishErr)
			}
			more, stepErr := backup.Step(64)
			if stepErr != nil {
				finishErr := backup.Finish()
				finished = true
				return errors.Join(stepErr, finishErr)
			}
			if !more {
				break
			}
		}
		finished = true
		return backup.Finish()
	})
}

func verifySQLiteConnection(ctx context.Context, db *sql.DB) error {
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return fmt.Errorf("SQLite integrity check: %w", err)
	}
	if integrity != "ok" {
		return fmt.Errorf("SQLite integrity check returned %q", integrity)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("SQLite foreign-key check: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("SQLite foreign-key check found violations")
	}
	return rows.Err()
}
