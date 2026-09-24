// Package migrations carries the ledger's versioned schema migrations
// (WS6.3): one SQL file per version per dialect, embedded at build time
// and applied idempotently through goose. The ledger records its own
// schema version in goose's bookkeeping table (goose_db_version) — the
// main database for SQLite, the tenant schema for Postgres — so any
// writer can refuse a ledger laid out differently than the binary expects
// (Store.SchemaVersion and Store.CheckSchemaVersion; the refusal
// primitive WS6.6's local→shared push compares with).
//
// The 001 baseline is the pre-migration schema verbatim, every statement
// IF NOT EXISTS, so ledgers created before migrations existed take the
// baseline as a no-op and record their version with every row intact.
// Version 002 and later then carry real changes. Both dialect directories
// carry the same version numbers (migrations_test.go keeps them in
// lockstep).
//
// Why goose (pressly/goose/v3) over golang-migrate (D-32): goose runs over
// the caller's *sql.DB — jiv's Postgres connector pins the tenant schema's
// search_path at the driver boundary (D-31), which a tool that owns its
// connections cannot see — and applies each migration transactionally
// with no dirty flag needing a manual force; the ledger fails closed
// instead (Article VII).
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sync"

	"github.com/pressly/goose/v3"
)

//go:embed sqlite postgres
var embedded embed.FS

// VersionTable is the migration bookkeeping table both backends read the
// schema version from. Goose owns its shape; backends that must tolerate
// its absence check dialect-specific introspection first.
const VersionTable = goose.DefaultTablename

// Current is the newest schema version this binary knows: the maximum
// version in the embedded migration set. A ledger recorded beyond it was
// written by a newer binary and must be refused (E_SCHEMA_MISMATCH).
var Current = mustCurrent()

// UpSQLite applies pending SQLite migrations over db. Applies within one
// process are serialized; cross-process contention on a local file is
// SQLite's busy_timeout plus the baseline's idempotent DDL.
func UpSQLite(ctx context.Context, db *sql.DB) error {
	return up(ctx, goose.DialectSQLite3, "sqlite", db)
}

// UpPostgres applies pending Postgres migrations over db. The caller pins
// the tenant schema's search_path on db's connections (the pg connector
// does) and holds a session advisory lock across the call (pg.Provision
// does) so concurrent provisioning serializes.
func UpPostgres(ctx context.Context, db *sql.DB) error {
	return up(ctx, goose.DialectPostgres, "postgres", db)
}

// AppliedVersion returns the highest recorded migration version, 0 for an
// empty bookkeeping table. The table must exist — "is the table there" is
// dialect-specific introspection the backends check first.
func AppliedVersion(ctx context.Context, db *sql.DB) (int64, error) {
	var v sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT MAX(version_id) FROM `+VersionTable).Scan(&v); err != nil {
		return 0, err
	}
	if !v.Valid {
		return 0, nil
	}
	return v.Int64, nil
}

// applyMu serializes migration applies within one process: two Opens of
// the same ledger must not race the version bookkeeping.
var applyMu sync.Mutex

func up(ctx context.Context, dialect goose.Dialect, dir string, db *sql.DB) error {
	applyMu.Lock()
	defer applyMu.Unlock()
	sub, err := fs.Sub(embedded, dir)
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	p, err := goose.NewProvider(dialect, db, sub)
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	return nil
}

// mustCurrent derives Current from the embedded sqlite directory at init.
// A malformed embedded set is a build-time programming error; there is no
// honest runtime behavior to fall back to.
func mustCurrent() int64 {
	entries, err := fs.ReadDir(embedded, "sqlite")
	if err != nil {
		panic("migrations: embedded sqlite directory missing: " + err.Error())
	}
	var max int64
	for _, e := range entries {
		v, err := goose.NumericComponent(e.Name())
		if err != nil {
			panic("migrations: " + e.Name() + ": " + err.Error())
		}
		if v > max {
			max = v
		}
	}
	return max
}
