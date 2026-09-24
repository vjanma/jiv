// Package ledger is the append-only store for jiv nodes (T-11, T-40,
// NFR-02, NFR-03, Article V). It knows nothing about node semantics: it
// stores DSSE envelopes with their canonical statements, keeps the prev
// chain and a running chain hash, refuses updates and deletes at the
// database level, and refuses to open a ledger whose interior is corrupt,
// naming the first bad sequence number.
//
// Store is an interface (T-40): the local implementation is SQLite
// (Open); the shared-ledger implementation is Postgres
// (internal/ledger/pg, spec Storage table). The chain walk and the named
// errors are shared here so every backend refuses corruption identically.
package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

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

// Store is one open ledger: the append-only node store the graph writes
// through (T-40). All implementations carry the same tables (spec Storage
// table: "local and shared ledgers use the same schema"), the same chain
// semantics, and the same corruption refusal (NFR-02, NFR-03), and keep
// Article V append-only at the database level.
type Store interface {
	// Head returns the tip; Seq 0 and empty ID for an empty ledger.
	Head(ctx context.Context) (Head, error)
	// Append records one node in a single fsynced transaction, enforcing
	// that e.ID is the digest of e.Statement (E_DIGEST_MISMATCH) and that
	// e.Prev equals the current head (E_CHAIN_BROKEN). Under concurrent
	// writers exactly one prev wins the head.
	Append(ctx context.Context, e Entry) (Row, error)
	// AppendRaw records one node bypassing Append's guards — no digest
	// check, no prev-head check. It is the admin seed path for
	// constructing invalid stored states (NFR-02 corruption fixtures,
	// QUESTIONS.md Q10); the append-only guards and the chain-hash
	// bookkeeping still hold, so the next open refuses the ledger naming
	// the first bad sequence.
	AppendRaw(ctx context.Context, e Entry) (Row, error)
	// Get returns one node by id (E_NOT_FOUND when absent).
	Get(ctx context.Context, id string) (Row, error)
	// Exists reports whether id is in the ledger.
	Exists(ctx context.Context, id string) (bool, error)
	// Scan visits every node of a kind ("" for all) in sequence order.
	Scan(ctx context.Context, kind string, fn func(Row) error) error
	// Count returns the number of nodes.
	Count(ctx context.Context) (int64, error)
	// Verify walks the whole chain and refuses the first bad sequence
	// with E_CORRUPT (NFR-02).
	Verify(ctx context.Context) error
	// SchemaVersion returns the ledger's applied schema version (WS6.3):
	// the highest recorded migration version, 0 for a ledger created
	// before migrations existed. The version lives in the ledger's own
	// bookkeeping table — the main database for SQLite, the tenant schema
	// for Postgres.
	SchemaVersion(ctx context.Context) (int64, error)
	// CheckSchemaVersion refuses with E_SCHEMA_MISMATCH when the ledger's
	// applied schema version is not want. This is the version-mismatch
	// refusal primitive WS6.6's local→shared push compares with: the
	// pusher checks the receiver's version against its own before
	// appending anything, and neither side touches a ledger laid out
	// differently than the binary expects.
	CheckSchemaVersion(ctx context.Context, want int64) error
	// GuardAppendOnly installs the backend's Article V guard on the named
	// index tables owned by other packages. The ledger's own tables are
	// guarded when the schema is applied.
	GuardAppendOnly(tables ...string) error
	// Exec runs DDL for index tables owned by other packages. Statements
	// are backend-compatible: portable SQL in the '?' placeholder form.
	Exec(sqlText string) error
	// DB exposes the connection for read queries owned by other packages.
	// Queries are portable SQL in the '?' placeholder form.
	DB() *sql.DB
	// Close closes the store.
	Close() error
}

// ChainHash is the running chain hash: sha256(prevChain || id).
func ChainHash(prevChain, id string) string {
	h := sha256.Sum256([]byte(prevChain + id))
	return hex.EncodeToString(h[:])
}

// CheckDigest enforces that an entry's id is the digest of its canonical
// statement (graph model, G-7).
func CheckDigest(e Entry) error {
	if digest.NodeID(e.Statement) != e.ID {
		return ErrDigestMismatch(e.ID, e.Statement)
	}
	return nil
}

// RequireSchemaVersion is the shared refusal behind Store.CheckSchemaVersion:
// a ledger whose applied schema version differs from want is refused with
// E_SCHEMA_MISMATCH (WS6.3). A ledger newer than the binary must not be
// touched — its layout is unknown here; an older one must be migrated
// first (locally by opening it with jiv; on a shared ledger by running
// the container's provisioning step).
func RequireSchemaVersion(have, want int64) error {
	if have == want {
		return nil
	}
	return ErrSchemaVersionMismatch(have, want)
}

// ErrSchemaVersionMismatch refuses to read or write a ledger whose
// recorded schema version does not match this binary's.
func ErrSchemaVersionMismatch(have, want int64) error {
	return errs.New("E_SCHEMA_MISMATCH",
		"ledger schema version does not match this binary",
		fmt.Sprintf("ledger schema v%d, this binary knows v%d", have, want),
		"the ledger records its own schema version (WS6.3); reading or writing across schema versions would misinterpret rows",
		"open the local ledger once with jiv to migrate it, or run the shared ledger's provisioning step (pg.Provision)").
		With(map[string]any{"have": have, "want": want})
}

// ErrDigestMismatch rejects a node whose id does not equal the digest of
// its canonical bytes.
func ErrDigestMismatch(id string, statement []byte) error {
	return errs.New("E_DIGEST_MISMATCH",
		"node id does not equal the digest of its canonical bytes",
		fmt.Sprintf("id %s, computed %s", id, digest.NodeID(statement)),
		"every node is content-addressed (graph model, G-7); a mismatch means the bytes or the id were altered",
		"recompute the id from the canonical statement before appending")
}

// ErrPrevNotHead rejects a node whose prev does not name the ledger head.
func ErrPrevNotHead(prev, head string) error {
	return errs.New("E_CHAIN_BROKEN",
		"node's prev does not name the ledger head",
		fmt.Sprintf("prev %q, head %q", prev, head),
		"each node chains to the previous node in its ledger (G-7, NFR-03); another writer may have appended first",
		"re-read the head with jiv why --head and rebuild the node with prev set to it").
		With(map[string]any{"prev": prev, "head": head})
}

// ErrDuplicateNode rejects an append of an id already recorded.
func ErrDuplicateNode(id string) error {
	return errs.New("E_DUPLICATE_NODE", "node already recorded", id,
		"ids are content digests, so identical content is the same node", "read the existing node instead of appending it again")
}

// ErrNodeNotFound reports an id absent from this ledger.
func ErrNodeNotFound(id string) error {
	return errs.New("E_NOT_FOUND", "no such node in this ledger", id,
		"the id was never appended here, or belongs to a different ledger", "jiv why <id> lists what the ledger knows")
}

// ScanRow decodes one stored node from a database/sql row or result.
func ScanRow(sc interface{ Scan(...any) error }) (Row, error) {
	var r Row
	err := sc.Scan(&r.Seq, &r.ID, &r.Kind, &r.Prev, &r.Envelope, &r.Statement, &r.Created, &r.Chain)
	return r, err
}

// ChainCheck is the shared chain walk behind every Store.Verify, so all
// backends refuse corruption identically (NFR-02): sequence numbers
// contiguous, each id the digest of its statement, each prev the previous
// id, each chain hash correct. The first bad sequence is named in the
// error details.
type ChainCheck struct {
	prevID, prevChain string
	expectSeq         int64
	last              Row
}

// NewChainCheck starts a walk over an empty ledger.
func NewChainCheck() *ChainCheck { return &ChainCheck{expectSeq: 1} }

// Step consumes the next row in sequence order.
func (c *ChainCheck) Step(r Row) error {
	if r.Seq != c.expectSeq {
		return errCorrupt(c.expectSeq, fmt.Sprintf("expected seq %d, found %d (row removed)", c.expectSeq, r.Seq))
	}
	if digest.NodeID(r.Statement) != r.ID {
		return errCorrupt(r.Seq, "statement bytes do not hash to the stored id")
	}
	if r.Prev != c.prevID {
		return errCorrupt(r.Seq, "prev does not name the previous node")
	}
	if r.Chain != ChainHash(c.prevChain, r.ID) {
		return errCorrupt(r.Seq, "chain hash mismatch")
	}
	c.prevID, c.prevChain, c.last = r.ID, r.Chain, r
	c.expectSeq++
	return nil
}

// Finish checks the head row against the last walked node.
func (c *ChainCheck) Finish(head Head) error {
	if head.Seq != c.last.Seq || head.ID != c.last.ID || head.Chain != c.last.Chain {
		return errCorrupt(c.last.Seq+1, fmt.Sprintf("head names seq %d but the last node is seq %d (tail truncated)", head.Seq, c.last.Seq))
	}
	return nil
}

func errCorrupt(seq int64, why string) error {
	return errs.New("E_CORRUPT", "ledger interior is corrupt; refusing to open",
		fmt.Sprintf("first bad sequence %d: %s", seq, why),
		"the hash chain no longer verifies (NFR-02, NFR-03); the ledger was altered outside jiv or truncated",
		"restore the ledger from backup; jiv never presents a damaged prefix as complete history").
		With(map[string]any{"first_bad_seq": seq, "why": why})
}
