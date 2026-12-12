package session

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestEveryConnectionKeepsBusyTimeoutAndForeignKeys(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pragma.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	db := st.DB()

	db.SetMaxIdleConns(0)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		var busy, fk int
		if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if busy != 5000 || fk != 1 {
			t.Fatalf("new connection %d: busy_timeout=%d foreign_keys=%d, want 5000 and 1", i, busy, fk)
		}
	}
}

func TestWALStoreBackupVerifiesAndRestores(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	var mode string
	if err := st.DB().QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	id, err := st.CreateSession(ctx, "kept", "", "")
	if err != nil {
		t.Fatal(err)
	}

	backup := filepath.Join(dir, "backup.db")
	if err := st.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := VerifySQLite(backup); err != nil {
		t.Fatalf("verify backup: %v", err)
	}
	data, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if got := ClassifyDatabaseBackupContent(ctx, data); got != DatabaseBackupRecognized {
		t.Fatalf("classify backup = %v, want recognised", got)
	}

	if _, err := st.CreateSession(ctx, "dropped by restore", "", ""); err != nil {
		t.Fatal(err)
	}
	err = st.RestoreSQLiteSnapshot(ctx, backup, filepath.Join(dir, "rollback.db"), func(context.Context, *sql.DB) error { return nil })
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	list, err := st.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("sessions after restore = %+v, want only %s", list, id)
	}

	reopened, err := Open(backup)
	if err != nil {
		t.Fatalf("open backup as a store: %v", err)
	}
	reopened.Close()
}
