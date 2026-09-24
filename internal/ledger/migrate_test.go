// WS6.3: versioned ledger migrations for the SQLite store. The ledger
// records its own schema version, readable through the Store interface;
// ledgers created before migrations existed (the pre-WS6.3 Open schema,
// kept verbatim below as legacySchemaSQL) migrate cleanly and without
// data loss; a ledger whose recorded version is not the binary's is
// refused with E_SCHEMA_MISMATCH (fail closed, Article VII); and
// Store.CheckSchemaVersion is the version-mismatch refusal primitive the
// local→shared push (WS6.6) builds on.
package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger/migrations"
)

// legacySchemaSQL is the schema Open applied before migrations existed
// (the WS6.2 state of sqlite.go), kept verbatim so tests build ledgers in
// exactly the shape real users have on disk.
const legacySchemaSQL = `
CREATE TABLE IF NOT EXISTS nodes (
  seq       INTEGER PRIMARY KEY AUTOINCREMENT,
  id        TEXT NOT NULL UNIQUE,
  kind      TEXT NOT NULL,
  prev      TEXT NOT NULL,
  envelope  BLOB NOT NULL,
  statement BLOB NOT NULL,
  created   TEXT NOT NULL,
  chain     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS nodes_kind ON nodes(kind, seq);
CREATE TABLE IF NOT EXISTS head (
  one   INTEGER PRIMARY KEY CHECK (one = 1),
  seq   INTEGER NOT NULL,
  id    TEXT NOT NULL,
  chain TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS nodes_no_update BEFORE UPDATE ON nodes BEGIN
  SELECT RAISE(ABORT, 'E_APPEND_ONLY: ledger rows are never modified (Article V)');
END;
CREATE TRIGGER IF NOT EXISTS nodes_no_delete BEFORE DELETE ON nodes BEGIN
  SELECT RAISE(ABORT, 'E_APPEND_ONLY: ledger rows are never deleted; tombstones are new rows (Article V)');
END;
`

// seedLegacyLedger creates a pre-migration ledger at path and appends n
// chain-valid nodes to it with raw SQL — the state of a user's ledger
// before WS6.3 shipped. Returns the ids in append order.
func seedLegacyLedger(t *testing.T, path string, n int) []string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(legacySchemaSQL); err != nil {
		t.Fatalf("legacy schema: %v", err)
	}
	var ids []string
	prev, prevChain := "", ""
	for i := 0; i < n; i++ {
		id, b := stmt(t, prev, i)
		chain := ChainHash(prevChain, id)
		res, err := db.Exec(`INSERT INTO nodes (id, kind, prev, envelope, statement, created, chain) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, "intent", prev, []byte(`{"e":`+string(b)+`}`), b, "2026-09-03T10:00:00Z", chain)
		if err != nil {
			t.Fatalf("legacy insert %d: %v", i, err)
		}
		seq, _ := res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO head (one, seq, id, chain) VALUES (1, ?, ?, ?) ON CONFLICT(one) DO UPDATE SET seq = excluded.seq, id = excluded.id, chain = excluded.chain`,
			seq, id, chain); err != nil {
			t.Fatalf("legacy head %d: %v", i, err)
		}
		ids = append(ids, id)
		prev, prevChain = id, chain
	}
	return ids
}

// appendFrom appends n chain-valid nodes to an EXISTING head (prev,
// startSeq): the post-migration write path of a legacy ledger continues
// its chain rather than starting a new one.
func appendFrom(t *testing.T, s Store, prev string, startSeq, n int) {
	t.Helper()
	for i := startSeq; i < startSeq+n; i++ {
		id, b := stmt(t, prev, i)
		if _, err := s.Append(context.Background(), Entry{ID: id, Kind: "intent", Prev: prev, Envelope: []byte(`{"e":` + string(b) + `}`), Statement: b, Created: "2026-09-03T10:00:00Z"}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		prev = id
	}
}

// TestOpenRecordsSchemaVersion: a fresh ledger comes out of Open at the
// binary's current schema version, and reopening it applies nothing and
// changes nothing (idempotent, NFR-02's "same schema" for every backend).
func TestOpenRecordsSchemaVersion(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v != migrations.Current {
		t.Fatalf("fresh ledger schema version %d, want %d", v, migrations.Current)
	}
	appendN(t, s, 2)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen migrated ledger: %v", err)
	}
	defer s2.Close()
	v2, err := s2.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v2 != migrations.Current {
		t.Fatalf("reopened ledger schema version %d, want %d (a re-open must not re-apply or advance the version)", v2, migrations.Current)
	}
	if n, _ := s2.Count(ctx); n != 2 {
		t.Fatalf("reopened ledger holds %d nodes, want 2", n)
	}
	if err := s2.Verify(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestLegacyLedgerMigratesWithoutDataLoss: a ledger written by the
// pre-migration binary opens with the new binary, ends at the current
// schema version, and every node survives byte-identical with the chain
// verifying (the "existing SQLite ledgers migrate cleanly" acceptance).
func TestLegacyLedgerMigratesWithoutDataLoss(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ledger.db")
	ids := seedLegacyLedger(t, path, 3)

	s, err := Open(path)
	if err != nil {
		t.Fatalf("open legacy ledger: %v", err)
	}
	defer s.Close()
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v != migrations.Current {
		t.Fatalf("migrated ledger schema version %d, want %d", v, migrations.Current)
	}
	if n, err := s.Count(ctx); err != nil || n != 3 {
		t.Fatalf("migrated ledger holds %d nodes (err %v), want 3 — migration lost data", n, err)
	}
	if err := s.Verify(ctx); err != nil {
		t.Fatalf("migrated chain does not verify: %v", err)
	}
	// The middle node is byte-identical to what the legacy binary wrote.
	row, err := s.Get(ctx, ids[1])
	if err != nil {
		t.Fatal(err)
	}
	_, wantStatement := stmt(t, ids[0], 1)
	if string(row.Statement) != string(wantStatement) {
		t.Fatal("migrated node statement bytes differ from the seeded legacy bytes")
	}
	if string(row.Envelope) != `{"e":`+string(wantStatement)+`}` {
		t.Fatal("migrated node envelope bytes differ from the seeded legacy bytes")
	}
	// The migrated ledger takes appends: the migration did not corrupt
	// the write path. The chain continues from the seeded head (ids[2],
	// seq 3) — appendN would restart the chain and rightly fail.
	appendFrom(t, s, ids[len(ids)-1], 3, 1)
	if err := s.Verify(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestOpenRefusesNewerSchema: a ledger written by a NEWER binary (its
// recorded version is beyond anything this binary knows) is refused with
// E_SCHEMA_MISMATCH — this binary cannot interpret its layout, so it must
// not read or write it (fail closed, Article VII).
func TestOpenRefusesNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	appendN(t, s, 1)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Simulate a ledger that a newer binary migrated to a later version.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// INSERT, not UPDATE: a newer binary ADDs version rows — rewriting
	// the shared bookkeeping would also clobber goose's version-0
	// sentinel row, which its SQLite existence fallback depends on.
	if _, err := db.Exec(`INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, true)`, migrations.Current+999); err != nil {
		t.Fatalf("bump version: %v", err)
	}
	db.Close()

	_, err = Open(path)
	if !errs.Is(err, "E_SCHEMA_MISMATCH") {
		t.Fatalf("open newer-schema ledger: got %v, want E_SCHEMA_MISMATCH", err)
	}
}

// TestOpenRefusesOlderSchemaOnlyWhenNotMigrated: SQLite Open migrates an
// older ledger transparently (TestLegacyLedgerMigratesWithoutDataLoss), so
// an older version is only ever visible through the Store primitive.
// CheckSchemaVersion refuses a mismatched expectation with E_SCHEMA_MISMATCH
// and accepts the current one — the primitive WS6.6's push compares with.
func TestCheckSchemaVersionPrimitive(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CheckSchemaVersion(ctx, migrations.Current); err != nil {
		t.Fatalf("current version refused: %v", err)
	}
	err = s.CheckSchemaVersion(ctx, migrations.Current+1)
	if !errs.Is(err, "E_SCHEMA_MISMATCH") {
		t.Fatalf("mismatched version: got %v, want E_SCHEMA_MISMATCH", err)
	}
	// The refusal names both versions so an operator can act on it.
	var e *errs.Error
	if !errors.As(err, &e) || e.WhatFailed == "" {
		t.Fatalf("refusal error does not name the versions: %v", err)
	}
}

// TestConcurrentOpenMigratesOnce: N concurrent Opens of one fresh ledger
// all succeed and all observe the current version — the migration step is
// serialized rather than racing (run under -race as part of the battery).
func TestConcurrentOpenMigratesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	const opens = 8
	errsList := make([]error, opens)
	var wg sync.WaitGroup
	for i := 0; i < opens; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s, err := Open(path)
			if err != nil {
				errsList[i] = fmt.Errorf("open: %w", err)
				return
			}
			defer s.Close()
			v, err := s.SchemaVersion(context.Background())
			if err != nil {
				errsList[i] = fmt.Errorf("version: %w", err)
				return
			}
			if v != migrations.Current {
				errsList[i] = fmt.Errorf("schema version %d, want %d", v, migrations.Current)
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errsList {
		if err != nil {
			t.Fatalf("concurrent open %d: %v", i, err)
		}
	}
}
