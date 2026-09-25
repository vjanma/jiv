// The local SQLite implementation of ledger.Store (spec Storage table:
// "SQLite file at .jiv/ledger.db, WAL mode, fsync on commit"). The chain
// walk and named errors are shared with the Postgres backend in ledger.go
// so both backends behave identically (NFR-02, T-40).
package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "modernc.org/sqlite"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger/migrations"
)

// sqliteStore is one open local ledger.
type sqliteStore struct {
	db *sql.DB
}

// Open opens or creates the ledger at path, applies pending migrations,
// and verifies the whole chain. A corrupt ledger is refused with
// E_CORRUPT; a ledger whose recorded schema version is not this binary's
// is refused with E_SCHEMA_MISMATCH (WS6.3).
func Open(path string) (Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, errs.Internal(err)
		}
	}
	dsn := path
	if path != ":memory:" {
		// _txlock=immediate (D-19 mechanism-sqlite, contracts/wire/ledger.md):
		// every transaction takes the database-level write lock at BEGIN —
		// before the append's head read — so the in-transaction prev==head
		// chain check is exact and a writer that loses the race with a
		// concurrent append is rejected with E_CHAIN_BROKEN after the winner
		// commits, instead of surfacing an unnamed SQLITE_BUSY at the wire
		// boundary.
		dsn = "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_txlock=immediate"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errs.Internal(err)
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1)
	}
	// Apply pending migrations (WS6.3). The 001 baseline is the
	// pre-migration schema verbatim and idempotent, so ledgers created
	// before migrations existed take it as a no-op and record their
	// version in place, every row intact.
	if err := migrations.UpSQLite(context.Background(), db); err != nil {
		db.Close()
		return nil, errs.Internal(fmt.Errorf("ledger schema: %w", err))
	}
	v, err := migrations.AppliedVersion(context.Background(), db)
	if err != nil {
		db.Close()
		return nil, errs.Internal(err)
	}
	if err := RequireSchemaVersion(v, migrations.Current); err != nil {
		db.Close()
		return nil, err
	}
	s := &sqliteStore{db: db}
	if err := s.Verify(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// DB exposes the connection for index tables and read queries owned by
// other packages.
func (s *sqliteStore) DB() *sql.DB { return s.db }

// Close closes the store.
func (s *sqliteStore) Close() error { return s.db.Close() }

// Exec runs schema statements for index tables owned by other packages.
func (s *sqliteStore) Exec(sqlText string) error {
	_, err := s.db.Exec(sqlText)
	if err != nil {
		return errs.Internal(err)
	}
	return nil
}

// GuardAppendOnly installs the SQLite no-update/no-delete triggers for
// index tables owned by other packages (the graph's index tables; Article
// V). The ledger's own tables are guarded by the 001 baseline migration.
func (s *sqliteStore) GuardAppendOnly(tables ...string) error {
	for _, table := range tables {
		if err := validIdent(table); err != nil {
			return err
		}
		for _, q := range []string{
			fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %[1]s_no_delete BEFORE DELETE ON %[1]s BEGIN SELECT RAISE(ABORT, 'E_APPEND_ONLY'); END;`, table),
			fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %[1]s_no_update BEFORE UPDATE ON %[1]s BEGIN SELECT RAISE(ABORT, 'E_APPEND_ONLY'); END;`, table),
		} {
			if _, err := s.db.Exec(q); err != nil {
				return errs.Internal(err)
			}
		}
	}
	return nil
}

// validIdent guards DDL string interpolation: every name reaching a
// formatted statement is a plain lower-case identifier.
func validIdent(name string) error {
	if !identRE.MatchString(name) {
		return errs.New("E_SCHEMA", "invalid SQL identifier in DDL", name,
			"table and schema names in generated DDL are plain lower-case identifiers",
			"use a lower-case identifier")
	}
	return nil
}

var identRE = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

const selectCols = `SELECT seq, id, kind, prev, envelope, statement, created, chain FROM nodes`

// SchemaVersion returns the applied migration version (WS6.3): 0 for a
// ledger whose migrations have never run, the recorded version otherwise.
// The bookkeeping table lives in the SQLite main database (the pg tenant
// schema carries its own).
func (s *sqliteStore) SchemaVersion(ctx context.Context) (int64, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM sqlite_master WHERE type = 'table' AND name = ?`, migrations.VersionTable).Scan(&n); err != nil {
		return 0, errs.Internal(err)
	}
	if n == 0 {
		return 0, nil
	}
	v, err := migrations.AppliedVersion(ctx, s.db)
	if err != nil {
		return 0, errs.Internal(err)
	}
	return v, nil
}

// CheckSchemaVersion refuses a mismatched schema version with
// E_SCHEMA_MISMATCH — the refusal primitive WS6.6's local→shared push
// compares with.
func (s *sqliteStore) CheckSchemaVersion(ctx context.Context, want int64) error {
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	return RequireSchemaVersion(v, want)
}

// Head returns the tip; Seq 0 and empty ID for an empty ledger.
func (s *sqliteStore) Head(ctx context.Context) (Head, error) {
	var h Head
	err := s.db.QueryRowContext(ctx, `SELECT seq, id, chain FROM head WHERE one = 1`).Scan(&h.Seq, &h.ID, &h.Chain)
	if errors.Is(err, sql.ErrNoRows) {
		return Head{}, nil
	}
	if err != nil {
		return Head{}, errs.Internal(err)
	}
	return h, nil
}

// Append records one node in a single fsynced transaction. It enforces
// that e.Prev equals the current head (E_CHAIN_BROKEN) and that e.ID is
// the digest of e.Statement (E_DIGEST_MISMATCH). SQLite's database-level
// write lock serializes concurrent appends — every transaction opens
// BEGIN IMMEDIATE (_txlock=immediate, D-19 mechanism-sqlite in
// contracts/wire/ledger.md), so the write lock is held from before the
// in-transaction head read and the chain check is exact; a writer that
// loses the race is rejected with E_CHAIN_BROKEN once the winner commits,
// never an unnamed SQLITE_BUSY.
func (s *sqliteStore) Append(ctx context.Context, e Entry) (Row, error) {
	if err := CheckDigest(e); err != nil {
		return Row{}, err
	}
	return s.appendRow(ctx, e, false)
}

// AppendRaw records one node bypassing Append's guards — the admin seed
// path for NFR-02 corruption fixtures (QUESTIONS.md Q10).
func (s *sqliteStore) AppendRaw(ctx context.Context, e Entry) (Row, error) {
	return s.appendRow(ctx, e, true)
}

func (s *sqliteStore) appendRow(ctx context.Context, e Entry, raw bool) (Row, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Row{}, errs.Internal(err)
	}
	defer tx.Rollback()

	var head Head
	err = tx.QueryRowContext(ctx, `SELECT seq, id, chain FROM head WHERE one = 1`).Scan(&head.Seq, &head.ID, &head.Chain)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Row{}, errs.Internal(err)
	}
	if !raw && e.Prev != head.ID {
		return Row{}, ErrPrevNotHead(e.Prev, head.ID)
	}
	chain := ChainHash(head.Chain, e.ID)
	res, err := tx.ExecContext(ctx, `INSERT INTO nodes (id, kind, prev, envelope, statement, created, chain) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Kind, e.Prev, e.Envelope, e.Statement, e.Created, chain)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Row{}, ErrDuplicateNode(e.ID)
		}
		return Row{}, errs.Internal(err)
	}
	seq, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO head (one, seq, id, chain) VALUES (1, ?, ?, ?) ON CONFLICT(one) DO UPDATE SET seq = excluded.seq, id = excluded.id, chain = excluded.chain`,
		seq, e.ID, chain); err != nil {
		return Row{}, errs.Internal(err)
	}
	if e.Index != nil {
		if err := e.Index(tx); err != nil {
			return Row{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Row{}, errs.Internal(err)
	}
	return Row{Seq: seq, ID: e.ID, Kind: e.Kind, Prev: e.Prev, Envelope: e.Envelope, Statement: e.Statement, Created: e.Created, Chain: chain}, nil
}

// Get returns one node by id.
func (s *sqliteStore) Get(ctx context.Context, id string) (Row, error) {
	r, err := ScanRow(s.db.QueryRowContext(ctx, selectCols+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Row{}, ErrNodeNotFound(id)
	}
	if err != nil {
		return Row{}, errs.Internal(err)
	}
	return r, nil
}

// Exists reports whether id is in the ledger.
func (s *sqliteStore) Exists(ctx context.Context, id string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE id = ?`, id).Scan(&n); err != nil {
		return false, errs.Internal(err)
	}
	return n > 0, nil
}

// Scan visits every node of a kind ("" for all) in sequence order.
func (s *sqliteStore) Scan(ctx context.Context, kind string, fn func(Row) error) error {
	q, args := selectCols+` ORDER BY seq`, []any{}
	if kind != "" {
		q, args = selectCols+` WHERE kind = ? ORDER BY seq`, []any{kind}
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return errs.Internal(err)
	}
	defer rows.Close()
	for rows.Next() {
		r, err := ScanRow(rows)
		if err != nil {
			return errs.Internal(err)
		}
		if err := fn(r); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return errs.Internal(err)
	}
	return nil
}

// Count returns the number of nodes.
func (s *sqliteStore) Count(ctx context.Context) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes`).Scan(&n); err != nil {
		return 0, errs.Internal(err)
	}
	return n, nil
}

// Verify walks the whole chain and refuses the first bad sequence with
// E_CORRUPT (NFR-02); the walk is the shared ChainCheck.
func (s *sqliteStore) Verify(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, selectCols+` ORDER BY seq`)
	if err != nil {
		return errs.Internal(err)
	}
	defer rows.Close()
	cc := NewChainCheck()
	for rows.Next() {
		r, err := ScanRow(rows)
		if err != nil {
			return errs.Internal(err)
		}
		if err := cc.Step(r); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return errs.Internal(err)
	}
	head, err := s.Head(ctx)
	if err != nil {
		return err
	}
	return cc.Finish(head)
}
