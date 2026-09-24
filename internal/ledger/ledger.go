// Package ledger is the append-only SQLite store for jiv nodes (T-11,
// NFR-02, NFR-03, Article V). It knows nothing about node semantics: it
// stores DSSE envelopes with their canonical statements, keeps the prev
// chain and a running chain hash, refuses updates and deletes at the
// database level, and refuses to open a ledger whose interior is corrupt,
// naming the first bad sequence number.
package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
)

// Row is a stored node.
type Row struct {
	Seq       int64
	ID        string
	Kind      string
	Prev      string // "" for the genesis node
	Envelope  []byte // DSSE envelope JSON as received
	Statement []byte // canonical statement bytes (the decoded payload)
	Created   string // RFC 3339 UTC as carried by the node
	Chain     string // hex sha256(prevChain || id)
}

// Entry is what Append takes. Index, when set, runs inside the same
// transaction after the row insert so graph indexes stay consistent with
// the chain; an error rolls the whole append back.
type Entry struct {
	ID        string
	Kind      string
	Prev      string
	Envelope  []byte
	Statement []byte
	Created   string
	Index     func(tx *sql.Tx) error
}

// Head is the ledger's current tip.
type Head struct {
	Seq   int64
	ID    string
	Chain string
}

// Store is one open ledger.
type Store struct {
	db   *sql.DB
	path string
}

const schemaSQL = `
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

// Open opens or creates the ledger at path, applies the schema, and
// verifies the whole chain. A corrupt ledger is refused with E_CORRUPT.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, errs.Internal(err)
		}
	}
	dsn := path
	if path != ":memory:" {
		dsn = "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errs.Internal(err)
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1)
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, errs.Internal(fmt.Errorf("ledger schema: %w", err))
	}
	s := &Store{db: db, path: path}
	if err := s.Verify(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// DB exposes the connection for index tables owned by other packages.
func (s *Store) DB() *sql.DB { return s.db }

// Path returns the ledger file path.
func (s *Store) Path() string { return s.path }

// Close closes the store.
func (s *Store) Close() error { return s.db.Close() }

// Exec runs schema statements for index tables owned by other packages.
func (s *Store) Exec(sqlText string) error {
	_, err := s.db.Exec(sqlText)
	if err != nil {
		return errs.Internal(err)
	}
	return nil
}

func chainHash(prevChain, id string) string {
	h := sha256.Sum256([]byte(prevChain + id))
	return hex.EncodeToString(h[:])
}

// Head returns the tip; Seq 0 and empty ID for an empty ledger.
func (s *Store) Head(ctx context.Context) (Head, error) {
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
// the digest of e.Statement (E_DIGEST_MISMATCH).
func (s *Store) Append(ctx context.Context, e Entry) (Row, error) {
	if digest.NodeID(e.Statement) != e.ID {
		return Row{}, errs.New("E_DIGEST_MISMATCH",
			"node id does not equal the digest of its canonical bytes",
			fmt.Sprintf("id %s, computed %s", e.ID, digest.NodeID(e.Statement)),
			"every node is content-addressed (graph model, G-7); a mismatch means the bytes or the id were altered",
			"recompute the id from the canonical statement before appending")
	}
	return s.appendRow(ctx, e, false)
}

// AppendRaw records one node bypassing the checked Append's guards — no
// digest check, no prev-head check. It is the admin seed path for
// constructing invalid stored states (NFR-02 corruption fixtures,
// QUESTIONS.md Q10); the append-only triggers and the chain-hash
// bookkeeping still hold, so the next open refuses the ledger naming the
// first bad sequence.
func (s *Store) AppendRaw(ctx context.Context, e Entry) (Row, error) {
	return s.appendRow(ctx, e, true)
}

func (s *Store) appendRow(ctx context.Context, e Entry, raw bool) (Row, error) {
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
		return Row{}, errs.New("E_CHAIN_BROKEN",
			"node's prev does not name the ledger head",
			fmt.Sprintf("prev %q, head %q", e.Prev, head.ID),
			"each node chains to the previous node in its ledger (G-7, NFR-03); another writer may have appended first",
			"re-read the head with jiv why --head and rebuild the node with prev set to it").
			With(map[string]any{"prev": e.Prev, "head": head.ID})
	}
	chain := chainHash(head.Chain, e.ID)
	res, err := tx.ExecContext(ctx, `INSERT INTO nodes (id, kind, prev, envelope, statement, created, chain) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Kind, e.Prev, e.Envelope, e.Statement, e.Created, chain)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Row{}, errs.New("E_DUPLICATE_NODE", "node already recorded", e.ID,
				"ids are content digests, so identical content is the same node", "read the existing node instead of appending it again")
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

func scanRow(sc interface{ Scan(...any) error }) (Row, error) {
	var r Row
	err := sc.Scan(&r.Seq, &r.ID, &r.Kind, &r.Prev, &r.Envelope, &r.Statement, &r.Created, &r.Chain)
	return r, err
}

const selectCols = `SELECT seq, id, kind, prev, envelope, statement, created, chain FROM nodes`

// Get returns one node by id.
func (s *Store) Get(ctx context.Context, id string) (Row, error) {
	r, err := scanRow(s.db.QueryRowContext(ctx, selectCols+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Row{}, errs.New("E_NOT_FOUND", "no such node in this ledger", id,
			"the id was never appended here, or belongs to a different ledger", "jiv why <id> lists what the ledger knows")
	}
	if err != nil {
		return Row{}, errs.Internal(err)
	}
	return r, nil
}

// Exists reports whether id is in the ledger.
func (s *Store) Exists(ctx context.Context, id string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE id = ?`, id).Scan(&n); err != nil {
		return false, errs.Internal(err)
	}
	return n > 0, nil
}

// Scan visits every node of a kind ("" for all) in sequence order.
func (s *Store) Scan(ctx context.Context, kind string, fn func(Row) error) error {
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
		r, err := scanRow(rows)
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
func (s *Store) Count(ctx context.Context) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes`).Scan(&n); err != nil {
		return 0, errs.Internal(err)
	}
	return n, nil
}

// Verify walks the whole chain: sequence numbers contiguous, each id the
// digest of its statement, each prev the previous id, each chain hash
// correct, and the head row naming the last node. The first bad sequence
// is reported in the error details (NFR-02).
func (s *Store) Verify(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, selectCols+` ORDER BY seq`)
	if err != nil {
		return errs.Internal(err)
	}
	defer rows.Close()
	var prevID, prevChain string
	var expectSeq int64 = 1
	var last Row
	corrupt := func(seq int64, why string) error {
		return errs.New("E_CORRUPT", "ledger interior is corrupt; refusing to open",
			fmt.Sprintf("first bad sequence %d: %s", seq, why),
			"the hash chain no longer verifies (NFR-02, NFR-03); the file was altered outside jiv or truncated",
			"restore the ledger from backup; jiv never presents a damaged prefix as complete history").
			With(map[string]any{"first_bad_seq": seq, "why": why})
	}
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return errs.Internal(err)
		}
		if r.Seq != expectSeq {
			return corrupt(expectSeq, fmt.Sprintf("expected seq %d, found %d (row removed)", expectSeq, r.Seq))
		}
		if digest.NodeID(r.Statement) != r.ID {
			return corrupt(r.Seq, "statement bytes do not hash to the stored id")
		}
		if r.Prev != prevID {
			return corrupt(r.Seq, "prev does not name the previous node")
		}
		if r.Chain != chainHash(prevChain, r.ID) {
			return corrupt(r.Seq, "chain hash mismatch")
		}
		prevID, prevChain, last = r.ID, r.Chain, r
		expectSeq++
	}
	if err := rows.Err(); err != nil {
		return errs.Internal(err)
	}
	head, err := s.Head(ctx)
	if err != nil {
		return err
	}
	if head.Seq != last.Seq || head.ID != last.ID || head.Chain != last.Chain {
		return corrupt(last.Seq+1, fmt.Sprintf("head names seq %d but the last node is seq %d (tail truncated)", head.Seq, last.Seq))
	}
	return nil
}
