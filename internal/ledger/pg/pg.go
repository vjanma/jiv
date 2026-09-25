// Package pg is the Postgres ledger store (T-40): the shared-ledger side
// of the spec's Storage table — "Postgres behind the HTTP API ... one
// ledger per repository, one schema per tenant" — behind the same
// ledger.Store interface as the local SQLite file, with the same tables,
// chain semantics, and corruption refusal (NFR-02, NFR-03).
//
// Append-only is enforced at the database role level (Article V): the
// store connects with an application role granted only INSERT/SELECT on
// the node rows (plus head maintenance), and RAISE triggers bind every
// role against node updates and deletes — the table owner included.
// Provisioning runs as the table owner.
//
// The driver is pgx (pure Go, no cgo) behind database/sql, so the graph's
// Entry.Index hook keeps its *sql.Tx form and all of jiv's SQL stays in
// the dialect-neutral '?' placeholder form: the connector rewrites '?'
// to Postgres '$n' at the driver boundary (D-31) and pins search_path to
// the tenant schema.
package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/ledger/migrations"
)

// Provision creates the tenant schema, applies the versioned migrations
// (the same schema as the local SQLite ledger — spec Storage table), the
// append-only guards, and the grants for the application role (WS6.3). It
// runs over an owner DSN; the store's runtime DSN should be the restricted
// role, which cannot run migrations — Open refuses a schema-version
// mismatch instead.
func Provision(ctx context.Context, ownerDSN, schema, appRole string) error {
	if err := validIdent(schema); err != nil {
		return err
	}
	if err := validIdent(appRole); err != nil {
		return err
	}
	// One connection from the unpinned pool holds the session advisory
	// lock from before CREATE SCHEMA until the pool closes (WS6.3): a
	// concurrent Provision of the same tenant waits instead of racing
	// CREATE SCHEMA's catalog insert (IF NOT EXISTS is not race-safe
	// under concurrency) or the migration bookkeeping. Within one
	// process, migrations.UpPostgres serializes separately.
	// The unpinned pool exists solely for schema creation and the lock:
	// SET search_path only NAMES the schema, and unqualified names resolve
	// at statement time — CREATE SCHEMA and the migrations' unqualified
	// DDL must not run through a pool pinned to a not-yet-existing schema
	// or they fall through to public (WS6.3).
	admin, err := openPool(ownerDSN, "")
	if err != nil {
		return err
	}
	conn, err := admin.Conn(ctx)
	if err != nil {
		admin.Close()
		return errs.Internal(err)
	}
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtext(?), 1)`, schema); err != nil {
		conn.Close()
		admin.Close()
		return errs.Internal(fmt.Errorf("provision %s: %w", schema, err))
	}
	defer conn.Close()
	defer admin.Close()
	if _, err := conn.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS `+schema); err != nil {
		return errs.Internal(fmt.Errorf("provision %s: %w", schema, err))
	}

	db, err := openPool(ownerDSN, schema)
	if err != nil {
		return err
	}
	defer db.Close()

	// The migrations own the ledger tables now (WS6.3): the 001 baseline
	// is the pre-migration DDL verbatim and idempotent, so tenants
	// provisioned before migrations existed take it as a no-op and record
	// their version in place, every row intact.
	if err := migrations.UpPostgres(ctx, db); err != nil {
		return errs.Internal(fmt.Errorf("provision %s: %w", schema, err))
	}
	stmts := []string{
		`CREATE OR REPLACE FUNCTION ` + schema + `.jiv_append_only_guard() RETURNS trigger LANGUAGE plpgsql AS $jivguard$
		BEGIN
			RAISE EXCEPTION 'E_APPEND_ONLY: ledger rows are never modified (Article V)';
		END
		$jivguard$`,
		guard(schema, "nodes", "update"),
		guard(schema, "nodes", "delete"),
		// Role-level append-only: the application role can insert and read
		// node rows and advance the head pointer, and nothing more. CREATE
		// on the schema is what lets the graph open its index tables; the
		// migration bookkeeping table is read-only (SELECT) so the store
		// can report its schema version (WS6.3).
		`GRANT USAGE, CREATE ON SCHEMA ` + schema + ` TO ` + appRole,
		`GRANT SELECT, INSERT ON ` + schema + `.nodes TO ` + appRole,
		`GRANT SELECT, INSERT, UPDATE ON ` + schema + `.head TO ` + appRole,
		`GRANT USAGE, SELECT ON SEQUENCE ` + schema + `.nodes_seq_seq TO ` + appRole,
		`GRANT SELECT ON ` + schema + `.` + migrations.VersionTable + ` TO ` + appRole,
	}
	for _, q := range stmts {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return errs.Internal(fmt.Errorf("provision %s: %w", schema, err))
		}
	}
	return nil
}

func guard(schema, table, action string) string {
	return fmt.Sprintf(`CREATE OR REPLACE TRIGGER %[1]s_no_%[2]s BEFORE %[3]s ON %[4]s.%[1]s FOR EACH ROW EXECUTE FUNCTION %[4]s.jiv_append_only_guard()`,
		table, action, strings.ToUpper(action), schema)
}

// store is one open tenant ledger.
type store struct {
	db     *sql.DB
	schema string
}

// Open opens the ledger in the tenant schema over the application-role
// DSN, verifies the whole chain, and refuses an unprovisioned, corrupt,
// or schema-version-mismatched ledger with E_NOT_PROVISIONED /
// E_SCHEMA_MISMATCH / E_CORRUPT (NFR-02, WS6.3).
func Open(ctx context.Context, dsn, schema string) (ledger.Store, error) {
	if err := validIdent(schema); err != nil {
		return nil, err
	}
	db, err := openPool(dsn, schema)
	if err != nil {
		return nil, err
	}
	s := &store{db: db, schema: schema}
	for _, table := range []string{"nodes", "head"} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM information_schema.tables WHERE table_schema = ? AND table_name = ?`,
			schema, table).Scan(&n); err != nil {
			db.Close()
			return nil, errs.Internal(err)
		}
		if n == 0 {
			db.Close()
			return nil, errs.New("E_NOT_PROVISIONED", "ledger schema is missing its tables",
				fmt.Sprintf("schema %q has no %q table", schema, table),
				"the shared ledger must be provisioned before the store opens (spec Storage table)",
				"run pg.Provision as the table owner, or the container's provisioning step")
		}
	}
	// Refuse a schema-version mismatch before reading anything (WS6.3):
	// the application role cannot run migrations, so an older or newer
	// layout is Provision's problem, not this store's.
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := ledger.RequireSchemaVersion(v, migrations.Current); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.Verify(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// DB exposes the connection for index tables and read queries owned by
// other packages.
func (s *store) DB() *sql.DB { return s.db }

// Close closes the store.
func (s *store) Close() error { return s.db.Close() }

// Exec runs schema statements for index tables owned by other packages.
func (s *store) Exec(sqlText string) error {
	_, err := s.db.Exec(sqlText)
	if err != nil {
		return errs.Internal(err)
	}
	return nil
}

// GuardAppendOnly installs the RAISE triggers for the named tables (the
// graph's index tables; Article V). These bind every role, the table
// owner included; role-level enforcement for the ledger tables is granted
// at Provision.
func (s *store) GuardAppendOnly(tables ...string) error {
	for _, table := range tables {
		if err := validIdent(table); err != nil {
			return err
		}
		for _, action := range []string{"update", "delete"} {
			q := fmt.Sprintf(`CREATE OR REPLACE TRIGGER %[1]s_no_%[2]s BEFORE %[3]s ON %[1]s FOR EACH ROW EXECUTE FUNCTION jiv_append_only_guard()`,
				table, action, strings.ToUpper(action))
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
		return errs.New("E_SCHEMA", "invalid Postgres identifier", name,
			"schema, table, and role names in generated DDL are plain lower-case identifiers",
			"use a lower-case identifier")
	}
	return nil
}

var identRE = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

const selectCols = `SELECT seq, id, kind, prev, envelope, statement, created, chain FROM nodes`

// SchemaVersion returns the applied migration version (WS6.3): 0 for a
// tenant whose migrations have never run, the recorded version otherwise.
// The bookkeeping table lives in the tenant schema (the SQLite main
// database carries its own).
func (s *store) SchemaVersion(ctx context.Context) (int64, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM information_schema.tables WHERE table_schema = ? AND table_name = ?`,
		s.schema, migrations.VersionTable).Scan(&n); err != nil {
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
func (s *store) CheckSchemaVersion(ctx context.Context, want int64) error {
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	return ledger.RequireSchemaVersion(v, want)
}

// Head returns the tip; Seq 0 and empty ID for an empty ledger.
func (s *store) Head(ctx context.Context) (ledger.Head, error) {
	var h ledger.Head
	err := s.db.QueryRowContext(ctx, `SELECT seq, id, chain FROM head WHERE one = 1`).Scan(&h.Seq, &h.ID, &h.Chain)
	if errors.Is(err, sql.ErrNoRows) {
		return ledger.Head{}, nil
	}
	if err != nil {
		return ledger.Head{}, errs.Internal(err)
	}
	return h, nil
}

// Append records one node in a single fsynced transaction. It enforces
// that e.Prev equals the current head (E_CHAIN_BROKEN) and that e.ID is
// the digest of e.Statement (E_DIGEST_MISMATCH).
//
// D-19 (settled in contracts/wire/ledger.md as serialize-writers — that
// section is the resolution of record this note deferred to): the append
// is serialized per ledger by the transaction advisory lock taken below —
// SQLite gets the same effect from its database write lock — so the
// in-transaction prev==head recheck is exact under concurrent appends,
// and a writer that loses arbitration is rejected with E_CHAIN_BROKEN.
// Graph-level invariant checks stay outside the transaction
// (evaluation-point); TestConcurrentWritersChainIntegrity is the -race
// proof.
func (s *store) Append(ctx context.Context, e ledger.Entry) (ledger.Row, error) {
	if err := ledger.CheckDigest(e); err != nil {
		return ledger.Row{}, err
	}
	return s.appendRow(ctx, e, false)
}

// AppendRaw records one node bypassing Append's guards — the admin seed
// path for NFR-02 corruption fixtures (QUESTIONS.md Q10).
func (s *store) AppendRaw(ctx context.Context, e ledger.Entry) (ledger.Row, error) {
	return s.appendRow(ctx, e, true)
}

func (s *store) appendRow(ctx context.Context, e ledger.Entry, raw bool) (ledger.Row, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ledger.Row{}, errs.Internal(err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext(?))`, s.schema); err != nil {
		return ledger.Row{}, errs.Internal(err)
	}
	var head ledger.Head
	err = tx.QueryRowContext(ctx, `SELECT seq, id, chain FROM head WHERE one = 1`).Scan(&head.Seq, &head.ID, &head.Chain)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ledger.Row{}, errs.Internal(err)
	}
	if !raw && e.Prev != head.ID {
		return ledger.Row{}, ledger.ErrPrevNotHead(e.Prev, head.ID)
	}
	chain := ledger.ChainHash(head.Chain, e.ID)
	var seq int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO nodes (id, kind, prev, envelope, statement, created, chain) VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING seq`,
		e.ID, e.Kind, e.Prev, e.Envelope, e.Statement, e.Created, chain).Scan(&seq); err != nil {
		if isUniqueViolation(err) {
			return ledger.Row{}, ledger.ErrDuplicateNode(e.ID)
		}
		return ledger.Row{}, errs.Internal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO head (one, seq, id, chain) VALUES (1, ?, ?, ?) ON CONFLICT(one) DO UPDATE SET seq = excluded.seq, id = excluded.id, chain = excluded.chain`,
		seq, e.ID, chain); err != nil {
		return ledger.Row{}, errs.Internal(err)
	}
	if e.Index != nil {
		if err := e.Index(tx); err != nil {
			return ledger.Row{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ledger.Row{}, errs.Internal(err)
	}
	return ledger.Row{Seq: seq, ID: e.ID, Kind: e.Kind, Prev: e.Prev, Envelope: e.Envelope, Statement: e.Statement, Created: e.Created, Chain: chain}, nil
}

// Get returns one node by id.
func (s *store) Get(ctx context.Context, id string) (ledger.Row, error) {
	r, err := ledger.ScanRow(s.db.QueryRowContext(ctx, selectCols+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ledger.Row{}, ledger.ErrNodeNotFound(id)
	}
	if err != nil {
		return ledger.Row{}, errs.Internal(err)
	}
	return r, nil
}

// Exists reports whether id is in the ledger.
func (s *store) Exists(ctx context.Context, id string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE id = ?`, id).Scan(&n); err != nil {
		return false, errs.Internal(err)
	}
	return n > 0, nil
}

// Scan visits every node of a kind ("" for all) in sequence order.
func (s *store) Scan(ctx context.Context, kind string, fn func(ledger.Row) error) error {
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
		r, err := ledger.ScanRow(rows)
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
func (s *store) Count(ctx context.Context) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes`).Scan(&n); err != nil {
		return 0, errs.Internal(err)
	}
	return n, nil
}

// Verify walks the whole chain and refuses the first bad sequence with
// E_CORRUPT (NFR-02); the walk is the shared ledger.ChainCheck.
func (s *store) Verify(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, selectCols+` ORDER BY seq`)
	if err != nil {
		return errs.Internal(err)
	}
	defer rows.Close()
	cc := ledger.NewChainCheck()
	for rows.Next() {
		r, err := ledger.ScanRow(rows)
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

// isUniqueViolation reports whether err is Postgres's unique-constraint
// error (the nodes.id UNIQUE constraint).
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

// openPool opens a database/sql pool over the pure-Go pgx driver with the
// store's placeholder rewriting and, when a schema is set, search_path.
func openPool(dsn, schema string) (*sql.DB, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return sql.OpenDB(rewriteConnector{inner: stdlib.GetConnector(*cfg.ConnConfig), schema: schema}), nil
}
