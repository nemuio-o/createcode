package migrate

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestApplyRunsOnceAndIsIdempotent(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	ran := 0
	steps := []Step{{Version: 1, Name: "one", Run: func(ctx context.Context, r Runner) error {
		ran++
		return CreateTable(ctx, r, `CREATE TABLE IF NOT EXISTS t1 (id INTEGER PRIMARY KEY)`)
	}}}
	if err := Apply(ctx, db, steps, false); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db, steps, false); err != nil {
		t.Fatal(err)
	}
	if ran != 1 {
		t.Fatalf("step ran %d times, want 1", ran)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=1`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("migration row = %d, err = %v", n, err)
	}
}

func TestManualStepRequiresAllow(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	ran := false
	steps := []Step{{Version: 7, Name: "drop", Manual: true, Run: func(ctx context.Context, r Runner) error {
		ran = true
		return nil
	}}}
	if err := Apply(ctx, db, steps, false); err != nil {
		t.Fatal(err)
	}
	if ran {
		t.Fatal("manual step ran without allowManual")
	}
	if err := Apply(ctx, db, steps, true); err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Fatal("manual step did not run with allowManual")
	}
}

func TestBaselineSeedForLegacyDB(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`CREATE TABLE sessions (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db, nil, false); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=?`, seedVersion).Scan(&n); err != nil || n != 1 {
		t.Fatalf("baseline rows = %d, err = %v", n, err)
	}
}

func TestAddColumn(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := AddColumn(ctx, db, "t", "name", "name TEXT NOT NULL DEFAULT ''"); err != nil {
		t.Fatal(err)
	}
	if err := AddColumn(ctx, db, "t", "name", "name TEXT NOT NULL DEFAULT ''"); err != nil {
		t.Fatal(err)
	}
	ok, err := ColumnExists(ctx, db, "t", "name")
	if err != nil || !ok {
		t.Fatalf("ColumnExists = %v, %v", ok, err)
	}
}

// racingRunner adds the column on another connection between the check and the
// ALTER TABLE, as a second run starting at the same moment does.
type racingRunner struct {
	Runner
	before func()
}

func (r racingRunner) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.HasPrefix(query, "ALTER TABLE") {
		r.before()
	}
	return r.Runner.ExecContext(ctx, query, args...)
}

func TestAddColumnAcceptsAColumnSomeoneElseJustAdded(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	racing := racingRunner{db, func() {
		if _, err := db.Exec(`ALTER TABLE items ADD COLUMN note TEXT`); err != nil {
			t.Fatal(err)
		}
	}}
	if err := AddColumn(ctx, racing, "items", "note", "note TEXT"); err != nil {
		t.Fatalf("the column is there, so this is not a failure: %v", err)
	}
	if ok, err := ColumnExists(ctx, db, "items", "note"); err != nil || !ok {
		t.Fatalf("column = %v, err = %v", ok, err)
	}
}

func TestAddColumnStillReportsARealFailure(t *testing.T) {
	db := openDB(t)
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := AddColumn(context.Background(), db, "items", "note", "note TEXT PRIMARY KEY"); err == nil {
		t.Fatal("SQLite cannot add a primary key, and that must be reported")
	}
}
