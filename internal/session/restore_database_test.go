package session

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
)

func TestRestoreSQLiteSnapshotReplacesDatabaseAndRetainsRollback(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	currentPath := filepath.Join(dir, "current.db")
	sourcePath := filepath.Join(dir, "selected.db")
	rollbackPath := filepath.Join(dir, "recovery", "before-restore.db")
	current, err := Open(currentPath)
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	source, err := Open(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()

	oldID, err := current.CreateSession(ctx, "before restore", "/synthetic/current", "model")
	if err != nil {
		t.Fatal(err)
	}
	newID, err := source.CreateSession(ctx, "selected backup", "/synthetic/backup", "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := source.AppendMessages(ctx, newID, []provider.Message{{Role: provider.RoleUser, Content: "backup marker"}}); err != nil {
		t.Fatal(err)
	}
	currentRuns, err := run.New(current.DB())
	if err != nil {
		t.Fatal(err)
	}
	sourceRuns, err := run.New(source.DB())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := current.DB().ExecContext(ctx, `INSERT INTO run(id,session_id,status,time_created,time_updated) VALUES(?,?,?,?,?)`, "before-restore-run", oldID, run.StatusCompleted, 1, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := source.DB().ExecContext(ctx, `INSERT INTO run(id,session_id,status,time_created,time_updated) VALUES(?,?,?,?,?)`, "selected-backup-run", newID, run.StatusCompleted, 3, 4); err != nil {
		t.Fatal(err)
	}
	if err := current.RestoreSQLiteSnapshot(ctx, sourcePath, rollbackPath, func(ctx context.Context, db *sql.DB) error {
		_, err := run.New(db)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := current.GetSession(ctx, oldID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("pre-restore session lookup error = %v, want sql.ErrNoRows", err)
	}
	got, err := current.GetSession(ctx, newID)
	if err != nil || got.Title != "selected backup" {
		t.Fatalf("restored session = %#v, error = %v", got, err)
	}
	messages, err := current.Messages(ctx, newID)
	if err != nil || len(messages) != 1 || messages[0].Message.Content != "backup marker" {
		t.Fatalf("restored messages = %#v, error = %v", messages, err)
	}
	if oldRun, err := currentRuns.GetRun(ctx, "before-restore-run"); err != nil || oldRun != nil {
		t.Fatalf("pre-restore run = %#v, error = %v, want missing", oldRun, err)
	}
	if restoredRun, err := sourceRuns.GetRun(ctx, "selected-backup-run"); err != nil || restoredRun.Status != run.StatusCompleted {
		t.Fatalf("restored run = %#v, error = %v", restoredRun, err)
	}
	if err := VerifySQLite(rollbackPath); err != nil {
		t.Fatalf("retained rollback snapshot is invalid: %v", err)
	}
	rollback, err := Open(rollbackPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback.Close()
	if _, err := rollback.GetSession(ctx, oldID); err != nil {
		t.Fatalf("rollback snapshot is missing pre-restore session: %v", err)
	}
}

func TestRestoreSQLiteSnapshotValidationFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	current, err := Open(filepath.Join(dir, "current.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	source, err := Open(filepath.Join(dir, "selected.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	oldID, err := current.CreateSession(ctx, "keep on rollback", "/synthetic/current", "model")
	if err != nil {
		t.Fatal(err)
	}
	newID, err := source.CreateSession(ctx, "reject this restore", "/synthetic/backup", "model")
	if err != nil {
		t.Fatal(err)
	}
	rollbackPath := filepath.Join(dir, "recovery", "before-restore.db")
	validationCalls := 0
	err = current.RestoreSQLiteSnapshot(ctx, source.dbPath, rollbackPath, func(ctx context.Context, db *sql.DB) error {
		validationCalls++
		if validationCalls == 1 {
			return errors.New("injected post-restore validation failure")
		}
		_, err := run.New(db)
		return err
	})
	if err == nil {
		t.Fatal("expected injected validation failure")
	}
	if validationCalls != 2 {
		t.Fatalf("validation callback called %d times, want restore and rollback", validationCalls)
	}
	if _, err := current.GetSession(ctx, newID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rejected restored session lookup error = %v, want sql.ErrNoRows", err)
	}
	if _, err := current.GetSession(ctx, oldID); err != nil {
		t.Fatalf("pre-restore session was not recovered: %v", err)
	}
	if err := VerifySQLite(rollbackPath); err != nil {
		t.Fatalf("retained rollback snapshot is invalid: %v", err)
	}
}

func TestRestoreSQLiteSnapshotRejectsInvalidInputBeforeChangingDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	current, err := Open(filepath.Join(dir, "current.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	oldID, err := current.CreateSession(ctx, "must remain", "/synthetic/current", "model")
	if err != nil {
		t.Fatal(err)
	}
	invalidPath := filepath.Join(dir, "invalid.db")
	if err := os.WriteFile(invalidPath, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	rollbackPath := filepath.Join(dir, "recovery", "before-restore.db")
	if err := current.RestoreSQLiteSnapshot(ctx, invalidPath, rollbackPath, func(context.Context, *sql.DB) error { return nil }); err == nil {
		t.Fatal("expected invalid SQLite snapshot rejection")
	}
	if _, err := current.GetSession(ctx, oldID); err != nil {
		t.Fatalf("pre-restore session changed after invalid input: %v", err)
	}
	if _, err := os.Stat(rollbackPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rollback snapshot should not be created before source validation, stat error = %v", err)
	}
}
