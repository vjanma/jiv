package ledger

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
)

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

func appendN(t *testing.T, s *Store, n int) []string {
	t.Helper()
	var ids []string
	prev := ""
	for i := 0; i < n; i++ {
		id, b := stmt(t, prev, i)
		if _, err := s.Append(context.Background(), Entry{ID: id, Kind: "intent", Prev: prev, Envelope: []byte(`{"e":` + string(b) + `}`), Statement: b, Created: "2026-09-03T10:00:00Z"}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		ids = append(ids, id)
		prev = id
	}
	return ids
}

func TestAppendReadVerify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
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
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	head2, _ := s2.Head(context.Background())
	if head2.ID != ids[4] {
		t.Fatal("head lost across reopen")
	}
}

func TestChainBroken(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "l.db"))
	defer s.Close()
	ids := appendN(t, s, 2)
	id, b := stmt(t, ids[0], 99) // prev points at ids[0], but head is ids[1]
	_, err := s.Append(context.Background(), Entry{ID: id, Kind: "intent", Prev: ids[0], Envelope: b, Statement: b, Created: "2026-09-03T10:00:00Z"})
	if !errs.Is(err, "E_CHAIN_BROKEN") {
		t.Fatalf("want E_CHAIN_BROKEN, got %v", err)
	}
}

func TestDigestMismatch(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "l.db"))
	defer s.Close()
	_, b := stmt(t, "", 1)
	_, err := s.Append(context.Background(), Entry{ID: "sha256:" + digest.SHA256([]byte("other")).Value, Kind: "intent", Prev: "", Envelope: b, Statement: b, Created: "2026-09-03T10:00:00Z"})
	if !errs.Is(err, "E_DIGEST_MISMATCH") {
		t.Fatalf("want E_DIGEST_MISMATCH, got %v", err)
	}
}

func TestDuplicateID(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "l.db"))
	defer s.Close()
	ids := appendN(t, s, 1)
	row, _ := s.Get(context.Background(), ids[0])
	_, err := s.Append(context.Background(), Entry{ID: ids[0], Kind: "intent", Prev: ids[0], Envelope: row.Envelope, Statement: row.Statement, Created: row.Created})
	if err == nil {
		t.Fatal("duplicate id accepted")
	}
}

func TestAppendOnlyEnforcedInDatabase(t *testing.T) {
	// Article V: no update or delete on ledger rows, even from raw SQL.
	path := filepath.Join(t.TempDir(), "l.db")
	s, _ := Open(path)
	appendN(t, s, 2)
	s.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE nodes SET kind='claim' WHERE seq=1`); err == nil {
		t.Fatal("update allowed")
	}
	if _, err := db.Exec(`DELETE FROM nodes WHERE seq=2`); err == nil {
		t.Fatal("delete allowed")
	}
}

func corrupt(t *testing.T, path, sqlText string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`DROP TRIGGER nodes_no_update`, `DROP TRIGGER nodes_no_delete`, sqlText} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func TestCorruptionInteriorDetectedOnOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.db")
	s, _ := Open(path)
	appendN(t, s, 5)
	s.Close()
	corrupt(t, path, `UPDATE nodes SET statement = X'7B7D' WHERE seq = 3`)
	_, err := Open(path)
	if !errs.Is(err, "E_CORRUPT") {
		t.Fatalf("want E_CORRUPT, got %v", err)
	}
	var e *errs.Error
	if !asErr(err, &e) || e.Details.(map[string]any)["first_bad_seq"] != int64(3) {
		t.Fatalf("first bad seq not reported: %+v", e)
	}
}

func TestTruncatedTailDetectedOnOpen(t *testing.T) {
	// A ledger whose last rows were removed must not present the prefix as complete (NFR-02).
	path := filepath.Join(t.TempDir(), "l.db")
	s, _ := Open(path)
	appendN(t, s, 4)
	s.Close()
	corrupt(t, path, `DELETE FROM nodes WHERE seq = 4`)
	_, err := Open(path)
	if !errs.Is(err, "E_CORRUPT") {
		t.Fatalf("want E_CORRUPT, got %v", err)
	}
}

func TestInteriorDeletionDetected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.db")
	s, _ := Open(path)
	appendN(t, s, 4)
	s.Close()
	corrupt(t, path, `DELETE FROM nodes WHERE seq = 2`)
	_, err := Open(path)
	if !errs.Is(err, "E_CORRUPT") {
		t.Fatalf("want E_CORRUPT, got %v", err)
	}
}

func TestCrashMidAppendLeavesNoPartialRow(t *testing.T) {
	// Fault injection: the index callback fails after the row insert; the
	// whole append must roll back and the head must not move.
	s, _ := Open(filepath.Join(t.TempDir(), "l.db"))
	defer s.Close()
	ids := appendN(t, s, 1)
	id, b := stmt(t, ids[0], 7)
	_, err := s.Append(context.Background(), Entry{ID: id, Kind: "intent", Prev: ids[0], Envelope: b, Statement: b, Created: "2026-09-03T10:00:00Z",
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

func TestScanByKind(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "l.db"))
	defer s.Close()
	appendN(t, s, 3)
	n := 0
	if err := s.Scan(context.Background(), "intent", func(r Row) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatal(n)
	}
	n = 0
	_ = s.Scan(context.Background(), "claim", func(r Row) error { n++; return nil })
	if n != 0 {
		t.Fatal("scan by kind leaked other kinds")
	}
}

// TestAppendRawBypassesChecks: the raw admin seed path records rows the
// checked Append refuses — an id that is not the digest of the statement, a
// prev that is not the head — and the head still advances; the next open
// refuses the ledger naming the first bad sequence (NFR-02's
// corruption-injection convention, QUESTIONS.md Q10).
func TestAppendRawBypassesChecks(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, b := stmt(t, "", 0)
	if _, err := s.Append(ctx, Entry{ID: id, Kind: "intent", Prev: "", Envelope: []byte(`{}`), Statement: b, Created: "2026-09-03T10:00:00Z"}); err != nil {
		t.Fatalf("checked append: %v", err)
	}
	badID := "sha256:" + strings.Repeat("dead", 16)
	_, b2 := stmt(t, "sha256:"+strings.Repeat("beef", 16), 1)
	row, err := s.AppendRaw(ctx, Entry{ID: badID, Kind: "intent", Prev: "sha256:" + strings.Repeat("beef", 16), Envelope: []byte(`{}`), Statement: b2, Created: "2026-09-03T10:05:00Z"})
	if err != nil {
		t.Fatalf("raw append refused: %v", err)
	}
	if row.Seq != 2 {
		t.Fatalf("raw row seq = %d, want 2", row.Seq)
	}
	head, err := s.Head(ctx)
	if err != nil || head.ID != badID || head.Seq != 2 {
		t.Fatalf("head after raw append: %+v %v", head, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = Open(path)
	if !errs.Is(err, "E_CORRUPT") {
		t.Fatalf("want E_CORRUPT on reopen, got %v", err)
	}
}

func asErr(err error, target **errs.Error) bool {
	e, ok := err.(*errs.Error)
	if ok {
		*target = e
	}
	return ok
}
