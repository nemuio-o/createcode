// Package migrate is the central SQLite migration manager: it records applied
// versions in schema_migrations, seeds a baseline for pre-migration databases,
// and distinguishes auto steps from manual ones (destructive steps run only when
// explicitly allowed, e.g. `migrate --apply`).
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"
)

// Runner is satisfied by *sql.DB and *sql.Tx.
type Runner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Step is one versioned migration. A step with Manual=true is skipped unless
// allowManual is set (destructive or opt-in steps).
type Step struct {
	Version int
	Name    string
	Manual  bool
	Run     func(ctx context.Context, r Runner) error
}

// seedVersion is recorded as a baseline for a database that predates the
// migration manager.
const seedVersion = 0

// Apply runs every not-yet-applied step in version order, each in its own
// transaction, recording it in schema_migrations. Errors are returned, never
// swallowed. Manual steps run only when allowManual is true.
func Apply(ctx context.Context, db *sql.DB, steps []Step, allowManual bool) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		legacy, err := hasLegacySchema(ctx, db)
		if err != nil {
			return err
		}
		if legacy {
			if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO schema_migrations(version,name,applied_at) VALUES(?,?,?)`,
				seedVersion, "baseline", time.Now().UnixMilli()); err != nil {
				return err
			}
			applied[seedVersion] = true
		}
	}

	sort.Slice(steps, func(i, j int) bool { return steps[i].Version < steps[j].Version })
	for _, st := range steps {
		if applied[st.Version] {
			continue
		}
		if st.Manual && !allowManual {
			continue
		}
		if err := applyStep(ctx, db, st); err != nil {
			return fmt.Errorf("migration %d (%s): %w", st.Version, st.Name, err)
		}
		applied[st.Version] = true
	}
	return nil
}

func applyStep(ctx context.Context, db *sql.DB, st Step) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if st.Run != nil {
		if err := st.Run(ctx, tx); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version,name,applied_at) VALUES(?,?,?)`,
		st.Version, st.Name, time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func appliedVersions(ctx context.Context, db *sql.DB) (map[int]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out[v] = true
	}
	return out, rows.Err()
}

func hasLegacySchema(ctx context.Context, db *sql.DB) (bool, error) {
	for _, t := range []string{"sessions", "messages", "run"} {
		ok, err := TableExists(ctx, db, t)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// TableExists reports whether a table exists.
func TableExists(ctx context.Context, r Runner, table string) (bool, error) {
	rows, err := r.QueryContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var n int
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return false, err
		}
	}
	return n > 0, rows.Err()
}

// ColumnExists reports whether a table has a column.
func ColumnExists(ctx context.Context, r Runner, table, column string) (bool, error) {
	rows, err := r.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid, notnull, pk int
			name, ctype      string
			dflt             sql.NullString
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// AddColumn adds a column to a table when it is missing. column is the column
// name; ddl is the full "name TYPE ..." fragment. Table/column names are
// code-controlled literals, never user input.
func AddColumn(ctx context.Context, r Runner, table, column, ddl string) error {
	hasTable, err := TableExists(ctx, r, table)
	if err != nil {
		return err
	}
	if !hasTable {
		return nil // table absent (e.g. dropped): nothing to add
	}
	exists, err := ColumnExists(ctx, r, table, column)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = r.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN "+ddl)
	return err
}

// CreateTable runs a CREATE TABLE IF NOT EXISTS statement.
func CreateTable(ctx context.Context, r Runner, ddl string) error {
	_, err := r.ExecContext(ctx, ddl)
	return err
}
