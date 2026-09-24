// The Postgres ledger battery (T-40, WS6.2). Every case mirrors the local
// SQLite ledger's tested behavior — same schema, same chain semantics, same
// corruption refusal (NFR-02) — plus the Postgres-specific guarantees:
// append-only at the database role level, one schema per tenant, and
// chain integrity under concurrent writers.
package pg_test

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"

	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/ledger/pg"
)

// stmt builds one canonical statement and its digest id, mirroring the
// local ledger's test vectors.
func stmt(t *testing.T, prev string, n int) (id string, b []byte) {
	t.Helper()
	var p any = nil
	if prev != "" {
		p = prev
	}
	b, err := canon.Value(map[string]any{"_type": "x", "n": n, "predicate": map[string]any{"prev": p}})
	if err != nil {
		t.Fatal(err)
	}
	return digest.NodeID(b), b
}

func appendN(t *testing.T, s ledger.Store, n int) []string {
	t.Helper()
	var ids []string
	prev := ""
	for i := 0; i < n; i++ {
		id, b := stmt(t, prev, i)
		if _, err := s.Append(context.Background(), ledger.Entry{ID: id, Kind: "intent", Prev: prev, Envelope: []byte(`{"e":` + string(b) + `}`), Statement: b, Created: "2026-09-03T10:00:00Z"}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		ids = append(ids, id)
		prev = id
	}
	return ids
}

func TestAppendReadVerifyReopen(t *testing.T) {
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	ids := appendN(t, s, 5)
	head, err := s.Head(context.Background())
	if err != nil || head.ID != ids[4] || head.Seq != 5 {
		t.Fatalf("head %+v %v", head, err)
	}
	row, err := s.Get(context.Background(), ids[2])
	if err != nil || row.Seq != 3 || row.Prev != ids[1] {
		t.Fatalf("get %+v %v", row, err)
	}
	if err := s.Verify(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Reopen: survives process exit (NFR-02) and verifies on open.
	s2 := openStore(t, schema)
	head2, _ := s2.Head(context.Background())
	if head2.ID != ids[4] {
		t.Fatal("head lost across reopen")
	}
}

func TestChainBroken(t *testing.T) {
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	defer s.Close()
	ids := appendN(t, s, 2)
	id, b := stmt(t, ids[0], 99) // prev points at ids[0], but head is ids[1]
	_, err := s.Append(context.Background(), ledger.Entry{ID: id, Kind: "intent", Prev: ids[0], Envelope: b, Statement: b, Created: "2026-09-03T10:00:00Z"})
	if !errs.Is(err, "E_CHAIN_BROKEN") {
		t.Fatalf("want E_CHAIN_BROKEN, got %v", err)
	}
}

func TestDigestMismatch(t *testing.T) {
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	defer s.Close()
	_, b := stmt(t, "", 1)
	_, err := s.Append(context.Background(), ledger.Entry{ID: "sha256:" + digest.SHA256([]byte("other")).Value, Kind: "intent", Prev: "", Envelope: b, Statement: b, Created: "2026-09-03T10:00:00Z"})
	if !errs.Is(err, "E_DIGEST_MISMATCH") {
		t.Fatalf("want E_DIGEST_MISMATCH, got %v", err)
	}
}

func TestDuplicateID(t *testing.T) {
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	defer s.Close()
	ids := appendN(t, s, 1)
	row, _ := s.Get(context.Background(), ids[0])
	_, err := s.Append(context.Background(), ledger.Entry{ID: ids[0], Kind: "intent", Prev: ids[0], Envelope: row.Envelope, Statement: row.Statement, Created: row.Created})
	if err == nil {
		t.Fatal("duplicate id accepted")
	}
}

func TestScanByKind(t *testing.T) {
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	defer s.Close()
	appendN(t, s, 3)
	n := 0
	if err := s.Scan(context.Background(), "intent", func(r ledger.Row) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatal(n)
	}
	n = 0
	_ = s.Scan(context.Background(), "claim", func(r ledger.Row) error { n++; return nil })
	if n != 0 {
		t.Fatal("scan by kind leaked other kinds")
	}
}

// TestAppendOnlyEnforcedAtRoleLevel: Article V at the database role level
// (spec Storage table, threat model) — the runtime role can insert and
// read but never modify or delete ledger rows, even from raw SQL. The
// table owner is blocked by the append-only triggers instead.
func TestAppendOnlyEnforcedAtRoleLevel(t *testing.T) {
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	defer s.Close()
	appendN(t, s, 2)

	for _, q := range []string{
		`UPDATE nodes SET kind = 'claim' WHERE seq = 1`,
		`DELETE FROM nodes WHERE seq = 2`,
		`TRUNCATE nodes`,
	} {
		if _, err := s.DB().Exec(q); err == nil {
			t.Fatalf("app role allowed: %s", q)
		} else if !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("%s: unexpected error: %v", q, err)
		}
	}
	// Reads and appends still work through the same connection.
	var n int
	if err := s.DB().QueryRow(`SELECT COUNT(1) FROM nodes`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("reads broken for app role: %d %v", n, err)
	}
	// The owner is not exempt: the RAISE triggers still fire.
	admin := adminConn()
	defer admin.Close()
	if _, err := admin.Exec(`UPDATE ` + schema + `.nodes SET kind = 'claim' WHERE seq = 1`); err == nil || !strings.Contains(err.Error(), "E_APPEND_ONLY") {
		t.Fatalf("owner update not blocked by trigger: %v", err)
	}
}

// TestCorruptionDetectedOnOpen: the three SQLite corruption cases must
// refuse identically on Postgres, naming the first bad sequence (NFR-02).
func TestCorruptionDetectedOnOpen(t *testing.T) {
	cases := []struct {
		name       string
		query      string
		wantBadSeq int64 // 0 = do not assert the detail
	}{
		{"statement-tampered", `UPDATE %s.nodes SET statement = decode('7b7d', 'hex') WHERE seq = 3`, 3},
		{"interior-deleted", `DELETE FROM %s.nodes WHERE seq = 2`, 0},
		{"tail-truncated", `DELETE FROM %s.nodes WHERE seq = 4`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			schema := randSchema(t)
			provisionSchema(t, schema)
			s := openStore(t, schema)
			appendN(t, s, 5)
			s.Close()
			tamper(t, schema, strings.Replace(tc.query, "%s", schema, 1))
			_, err := pg.Open(context.Background(), appDSN, schema)
			if !errs.Is(err, "E_CORRUPT") {
				t.Fatalf("want E_CORRUPT, got %v", err)
			}
			if tc.wantBadSeq == 0 {
				return
			}
			var e *errs.Error
			if !errorsAs(err, &e) || e.Details.(map[string]any)["first_bad_seq"] != tc.wantBadSeq {
				t.Fatalf("first bad seq not reported: %+v", e)
			}
		})
	}
}

func TestCrashMidAppendRollsBack(t *testing.T) {
	// Fault injection: the index callback fails after the row insert; the
	// whole append must roll back and the head must not move.
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	defer s.Close()
	ids := appendN(t, s, 1)
	id, b := stmt(t, ids[0], 7)
	_, err := s.Append(context.Background(), ledger.Entry{ID: id, Kind: "intent", Prev: ids[0], Envelope: b, Statement: b, Created: "2026-09-03T10:00:00Z",
		Index: func(tx *sql.Tx) error { return errs.New("E_TEST_FAULT", "injected", "", "", "") }})
	if !errs.Is(err, "E_TEST_FAULT") {
		t.Fatalf("got %v", err)
	}
	head, _ := s.Head(context.Background())
	if head.ID != ids[0] || head.Seq != 1 {
		t.Fatalf("head moved after failed append: %+v", head)
	}
	if _, err := s.Get(context.Background(), id); !errs.Is(err, "E_NOT_FOUND") {
		t.Fatalf("partial row visible: %v", err)
	}
	if err := s.Verify(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// TestSchemaPerTenantIsolation: one schema per tenant (spec Storage table)
// — two schemas over one server are fully independent ledgers.
func TestSchemaPerTenantIsolation(t *testing.T) {
	schemaA, schemaB := randSchema(t), randSchema(t)
	provisionSchema(t, schemaA)
	provisionSchema(t, schemaB)
	a, b := openStore(t, schemaA), openStore(t, schemaB)
	idsA := appendN(t, a, 2)
	idsB := appendN(t, b, 2)
	// Content addressing is global (G-7): identical statements carry the
	// same node id in every tenant's ledger — including the whole seeded
	// chain, which is byte-identical here.
	for i := range idsA {
		if idsA[i] != idsB[i] {
			t.Fatalf("identical statements must carry identical ids across tenants (G-7): node %d", i)
		}
	}
	// B-only content: a node B stores that A never did; A must not see it.
	idOnly, bOnly := stmt(t, idsB[1], 42)
	if _, err := b.Append(context.Background(), ledger.Entry{ID: idOnly, Kind: "intent", Prev: idsB[1], Envelope: bOnly, Statement: bOnly, Created: "2026-09-03T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Get(context.Background(), idOnly); !errs.Is(err, "E_NOT_FOUND") {
		t.Fatalf("tenant A sees tenant B's node: %v", err)
	}
	headA, _ := a.Head(context.Background())
	headB, _ := b.Head(context.Background())
	if headA.ID != idsA[1] || headB.ID != idOnly {
		t.Fatalf("tenant heads crossed: %v vs %v", headA, headB)
	}
}

// TestConcurrentWritersChainIntegrity: under parallel appends the chain
// check inside the append transaction must serialize writers so exactly
// one prev wins the head. D-19 note (flagged, not decided): this pins the
// append-time serialization the shared ledger needs for chain integrity;
// whether the graph-level invariant checks move inside the transaction is
// settled separately by WS1.4 in the wire contract.
func TestConcurrentWritersChainIntegrity(t *testing.T) {
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	defer s.Close()
	genesis := appendN(t, s, 1)
	const writers = 8
	results := make([]error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, b := stmt(t, genesis[0], 100+i)
			_, err := s.Append(context.Background(), ledger.Entry{ID: id, Kind: "intent", Prev: genesis[0], Envelope: b, Statement: b, Created: "2026-09-03T10:00:00Z"})
			results[i] = err
		}()
	}
	wg.Wait()
	won := 0
	for i, err := range results {
		if err == nil {
			won++
			continue
		}
		if !errs.Is(err, "E_CHAIN_BROKEN") {
			t.Fatalf("writer %d: want E_CHAIN_BROKEN, got %v", i, err)
		}
	}
	if won != 1 {
		t.Fatalf("exactly one writer must win the head, got %d", won)
	}
	head, _ := s.Head(context.Background())
	if head.Seq != 2 {
		t.Fatalf("head at %+v, want seq 2", head)
	}
	if err := s.Verify(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// TestGraphIndexOverPostgres: the graph's index tables are created over
// the Postgres store and their append-only guards fire (Article V).
func TestGraphIndexOverPostgres(t *testing.T) {
	schema := randSchema(t)
	provisionSchema(t, schema)
	s := openStore(t, schema)
	defer s.Close()
	if _, err := graph.Open(s, graph.Options{}); err != nil {
		t.Fatalf("graph open over postgres: %v", err)
	}
	// A BEFORE-delete row trigger needs a row to fire; seed one edge (the
	// app role owns the index tables it created) before attempting the
	// delete the guard must refuse.
	if _, err := s.DB().Exec(`INSERT INTO edges (src, rel, dst, seq) VALUES ('a', 'intent-child', 'b', 1)`); err != nil {
		t.Fatalf("seed edge: %v", err)
	}
	if _, err := s.DB().Exec(`DELETE FROM edges`); err == nil || !strings.Contains(err.Error(), "E_APPEND_ONLY") {
		t.Fatalf("edges delete not blocked: %v", err)
	}
}

func TestNotProvisioned(t *testing.T) {
	_, err := pg.Open(context.Background(), appDSN, randSchema(t))
	if !errs.Is(err, "E_NOT_PROVISIONED") {
		t.Fatalf("want E_NOT_PROVISIONED, got %v", err)
	}
}

func errorsAs(err error, target **errs.Error) bool {
	e, ok := err.(*errs.Error)
	if ok {
		*target = e
	}
	return ok
}
