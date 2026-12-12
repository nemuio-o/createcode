package session

import (
	"context"
	"path/filepath"
	"testing"
)

// database/sql replaces connections the driver reports as bad (an interrupted
// statement, for example). Every replacement must still wait on a locked
// database and enforce foreign keys, not only the first connection migrate ran
// on.
func TestEveryConnectionKeepsBusyTimeoutAndForeignKeys(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pragma.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	db := st.DB()
	// No idle connections: each query below runs on a brand-new connection.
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
