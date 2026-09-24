// WS6.3: schema migrations for the Postgres ledger. Provision applies the
// versioned migrations owner-side (the restricted app role cannot run DDL),
// the ledger records its schema version in the tenant schema, and Open
// refuses a version mismatch with E_SCHEMA_MISMATCH instead of touching a
// ledger laid out differently than this binary expects (Article VII).
// A tenant provisioned before migrations existed migrates cleanly with
// every row intact.
package pg_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/ledger/migrations"
	"jiv.dev/jiv/internal/ledger/pg"
)

// seedLegacyTenant creates the table DDL Provision ran before migrations
// existed (the pre-WS6.3 shape), schema-qualified, over the owner
// connection — the state of an existing tenant's schema before WS6.3
// shipped — and appends one chain-valid node to it with raw SQL. Returns
// the node id and its envelope bytes.
func seedLegacyTenant(t *testing.T, schema string) (string, []byte) {
	t.Helper()
	db := adminConn()
	defer db.Close()
	for _, q := range []string{
		// The schema itself: randSchema only names a tenant — the legacy
		// provisioner (pre-WS6.3 Provision) is what created it, and the
		// legacy tables below are schema-qualified (WS6.3).
		`CREATE SCHEMA IF NOT EXISTS ` + schema,
		`CREATE TABLE IF NOT EXISTS ` + schema + `.nodes (
			seq       BIGSERIAL PRIMARY KEY,
			id        TEXT NOT NULL UNIQUE,
			kind      TEXT NOT NULL,
			prev      TEXT NOT NULL,
			envelope  BYTEA NOT NULL,
			statement BYTEA NOT NULL,
			created   TEXT NOT NULL,
			chain     TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS nodes_kind ON ` + schema + `.nodes(kind, seq)`,
		`CREATE TABLE IF NOT EXISTS ` + schema + `.head (
			one   INTEGER PRIMARY KEY CHECK (one = 1),
			seq   BIGINT NOT NULL,
			id    TEXT NOT NULL,
			chain TEXT NOT NULL
		)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("legacy tenant DDL: %v", err)
		}
	}
	ctx := context.Background()
	id, b := stmt(t, "", 0)
	chain := ledger.ChainHash("", id)
	var seq int64
	if err := db.QueryRowContext(ctx, `INSERT INTO `+schema+`.nodes (id, kind, prev, envelope, statement, created, chain) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING seq`,
		id, "intent", "", []byte(`{"e":`+string(b)+`}`), b, "2026-09-03T10:00:00Z", chain).Scan(&seq); err != nil {
		t.Fatalf("legacy tenant insert: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO `+schema+`.head (one, seq, id, chain) VALUES (1, $1, $2, $3)`, seq, id, chain); err != nil {
		t.Fatalf("legacy tenant head: %v", err)
	}
	// The pre-WS6.3 Provision granted the app role its access at creation
	// time (WS6.2 behavior) — a real legacy tenant is readable by Open.
	for _, q := range []string{
		`GRANT USAGE, CREATE ON SCHEMA ` + schema + ` TO ` + appRole,
		`GRANT SELECT, INSERT ON ` + schema + `.nodes TO ` + appRole,
		`GRANT SELECT, INSERT, UPDATE ON ` + schema + `.head TO ` + appRole,
		`GRANT USAGE, SELECT ON SEQUENCE ` + schema + `.nodes_seq_seq TO ` + appRole,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("legacy tenant grants: %v", err)
		}
	}
	return id, []byte(`{"e":` + string(b) + `}`)
}

// TestProvisionRecordsSchemaVersion: a freshly provisioned tenant opens at
// the binary's current schema version, and the version is readable through
// the Store interface. CheckSchemaVersion accepts it and refuses anything
// else — the primitive WS6.6's local→shared push compares with.
func TestProvisionRecordsSchemaVersion(t *testing.T) {
	ctx := context.Background()
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v != migrations.Current {
		t.Fatalf("fresh tenant schema version %d, want %d", v, migrations.Current)
	}
	if err := s.CheckSchemaVersion(ctx, migrations.Current); err != nil {
		t.Fatalf("current version refused: %v", err)
	}
	err = s.CheckSchemaVersion(ctx, migrations.Current+1)
	if !errs.Is(err, "E_SCHEMA_MISMATCH") {
		t.Fatalf("mismatched version: got %v, want E_SCHEMA_MISMATCH", err)
	}
}

// TestProvisionMigratesLegacyTenantWithoutDataLoss: a tenant provisioned
// before migrations existed ends at the current schema version with its
// nodes intact, the chain verifying, and the tables in the tenant schema —
// not fallen through to public (the search_path hazard of running
// unqualified migration DDL).
func TestProvisionMigratesLegacyTenantWithoutDataLoss(t *testing.T) {
	ctx := context.Background()
	schema := randSchema(t)
	t.Cleanup(func() { dropSchema(schema) })
	id, wantEnvelope := seedLegacyTenant(t, schema)

	if err := pg.Provision(ctx, adminDSN, schema, appRole); err != nil {
		t.Fatalf("provision legacy tenant: %v", err)
	}
	s, err := pg.Open(ctx, appDSN, schema)
	if err != nil {
		t.Fatalf("open migrated tenant: %v", err)
	}
	defer s.Close()

	v, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v != migrations.Current {
		t.Fatalf("migrated tenant schema version %d, want %d", v, migrations.Current)
	}
	if n, err := s.Count(ctx); err != nil || n != 1 {
		t.Fatalf("migrated tenant holds %d nodes (err %v), want 1 — migration lost data", n, err)
	}
	if err := s.Verify(ctx); err != nil {
		t.Fatalf("migrated chain does not verify: %v", err)
	}
	row, err := s.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if string(row.Envelope) != string(wantEnvelope) {
		t.Fatal("migrated node envelope bytes differ from the seeded legacy bytes")
	}
	// The migration's unqualified DDL landed in the tenant schema, never
	// in public (search_path pinning holds).
	pub := adminConn()
	defer pub.Close()
	var n int
	if err := pub.QueryRowContext(ctx, `SELECT COUNT(1) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'nodes'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("migration created tables in the public schema — unqualified DDL fell through the tenant search_path")
	}
}

// TestOpenRefusesVersionMismatch: a tenant whose recorded version differs
// from this binary's is refused at Open with E_SCHEMA_MISMATCH — the app
// role cannot migrate, so refusing is the only honest behavior.
func TestOpenRefusesVersionMismatch(t *testing.T) {
	ctx := context.Background()
	schema := randSchema(t)
	provisionSchema(t, schema)

	// Simulate a tenant a newer binary provisioned at a later version.
	tamper(t, schema, `UPDATE `+schema+`.goose_db_version SET version_id = 999`)
	if _, err := pg.Open(ctx, appDSN, schema); !errs.Is(err, "E_SCHEMA_MISMATCH") {
		t.Fatalf("open newer-schema tenant: got %v, want E_SCHEMA_MISMATCH", err)
	}
	// A pre-migration tenant (no version table) is refused the same way,
	// naming Provision as the remedy.
	schema2 := randSchema(t)
	t.Cleanup(func() { dropSchema(schema2) })
	seedLegacyTenant(t, schema2)
	_, err := pg.Open(ctx, appDSN, schema2)
	if !errs.Is(err, "E_SCHEMA_MISMATCH") {
		t.Fatalf("open pre-migration tenant: got %v, want E_SCHEMA_MISMATCH", err)
	}
}

// TestConcurrentProvision: N concurrent Provisions of one tenant schema
// all succeed — the migration step is serialized (session advisory lock),
// the guards and grants re-apply idempotently (run under -race as part of
// the battery).
func TestConcurrentProvision(t *testing.T) {
	ctx := context.Background()
	schema := randSchema(t)
	t.Cleanup(func() { dropSchema(schema) })
	const provisions = 6
	errsList := make([]error, provisions)
	var wg sync.WaitGroup
	for i := 0; i < provisions; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := pg.Provision(ctx, adminDSN, schema, appRole); err != nil {
				errsList[i] = fmt.Errorf("provision: %w", err)
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errsList {
		if err != nil {
			t.Fatalf("concurrent provision %d: %v", i, err)
		}
	}
	s := openStore(t, schema)
	if v, err := s.SchemaVersion(ctx); err != nil || v != migrations.Current {
		t.Fatalf("schema version %d (err %v), want %d", v, err, migrations.Current)
	}
}
