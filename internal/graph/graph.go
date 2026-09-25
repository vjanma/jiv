// Package graph is the ledger DAG (T-12): node and edge types, the
// invariants G-1..G-8 checked on every write, and the indexes for path,
// intent, memo key and sibling. It is the only write path into the ledger:
// every node passes signature verification, in-toto and schema validation,
// and the invariant checks before it is appended.
package graph

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/schema"
	"jiv.dev/jiv/internal/sign"
)

// Node is a decoded ledger node.
type Node struct {
	ID        string
	Kind      string
	Seq       int64
	Prev      string
	Created   string
	Signers   []string
	Statement jm
	Predicate jm
	Subject   []jm
	Envelope  *sign.Envelope
	raw       []byte
}

// SubjectDigest returns the first subject's digest as a {kind, value} pair.
func (n *Node) SubjectDigest() (digest.Digest, error) {
	if len(n.Subject) == 0 {
		return digest.Digest{}, fmt.Errorf("no subject")
	}
	set := map[string]string{}
	for k, v := range n.Subject[0].obj("digest") {
		if s, ok := v.(string); ok {
			set[k] = s
		}
	}
	return digest.FromSet(set)
}

// SubjectNodeID returns the first subject's digest as a node id (sha256:...).
func (n *Node) SubjectNodeID() string {
	d, err := n.SubjectDigest()
	if err != nil || d.Kind != digest.KindSHA256 {
		return ""
	}
	return "sha256:" + d.Value
}

// Pred exposes the predicate as a generic map for callers outside the package.
func (n *Node) Pred() map[string]any { return map[string]any(n.Predicate) }

// StatementJSON returns the canonical statement bytes.
func (n *Node) StatementJSON() []byte { return n.raw }

// Options configure a Graph.
type Options struct {
	// Keys resolves signer identities; nil means only local keystore keys.
	Keys sign.KeyResolver
	// Now supplies the clock (fixtures pin it).
	Now func() time.Time
	// DurableTree, when set, is consulted at admission for staleness (FR-504).
	DurableTree func(ctx context.Context) (digest.Digest, bool, error)
	// Authorize, when set, gates every append (WS3.2, contract §6): the
	// identity verifier decides before any semantic check runs. A refusal
	// records nothing.
	Authorize func(*Node) error
}

// Graph is a ledger with graph semantics.
type Graph struct {
	store     ledger.Store
	keys      sign.KeyResolver
	now       func() time.Time
	dur       func(ctx context.Context) (digest.Digest, bool, error)
	authorize func(*Node) error
}

// WithAuthorize returns a Graph view that authorizes appends with fn
// instead of the instance's verifier gate — the HTTP server's per-request
// token check (WS3.2: every write carries its own bearer token). Graph has
// no mutable state beyond authorize, so a shallow copy is the whole story.
func (g *Graph) WithAuthorize(fn func(*Node) error) *Graph {
	c := *g
	c.authorize = fn
	return &c
}

const indexSQL = `
CREATE TABLE IF NOT EXISTS edges (
  src TEXT NOT NULL, rel TEXT NOT NULL, dst TEXT NOT NULL, seq INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS edges_src ON edges(src, rel);
CREATE INDEX IF NOT EXISTS edges_dst ON edges(dst, rel);
CREATE TABLE IF NOT EXISTS node_paths (
  node_id TEXT NOT NULL, kind TEXT NOT NULL, path TEXT NOT NULL, seq INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS node_paths_path ON node_paths(path);
CREATE INDEX IF NOT EXISTS node_paths_node ON node_paths(node_id);
CREATE TABLE IF NOT EXISTS memo (
  memo_key TEXT NOT NULL, receipt_id TEXT NOT NULL, final_state TEXT NOT NULL, claim_id TEXT NOT NULL, seq INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS memo_key ON memo(memo_key);
CREATE TABLE IF NOT EXISTS policies (
  node_id TEXT NOT NULL, name TEXT NOT NULL, version INTEGER NOT NULL, seq INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS policies_nv ON policies(name, version);
CREATE TABLE IF NOT EXISTS identities (
  node_id TEXT NOT NULL, role TEXT NOT NULL, identity TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS identities_node ON identities(node_id);
`

// Open wraps a ledger store with graph indexes (T-40: any ledger.Store
// backend). The index DDL and the append-only guards are backend-neutral
// portable SQL; each Store applies them in its own dialect.
func Open(store ledger.Store, opts Options) (*Graph, error) {
	if err := store.Exec(indexSQL); err != nil {
		return nil, err
	}
	if err := store.GuardAppendOnly("edges", "node_paths", "memo", "policies", "identities"); err != nil {
		return nil, err
	}
	g := &Graph{store: store, keys: opts.Keys, now: opts.Now, dur: opts.DurableTree, authorize: opts.Authorize}
	if g.now == nil {
		g.now = func() time.Time { return time.Now().UTC() }
	}
	if g.keys == nil {
		g.keys = sign.Union()
	}
	return g, nil
}

// Store returns the underlying ledger.
func (g *Graph) Store() ledger.Store { return g.store }

// Now returns the graph clock.
func (g *Graph) Now() time.Time { return g.now() }

// NowString renders the clock as RFC 3339 UTC.
func (g *Graph) NowString() string { return g.now().UTC().Format(time.RFC3339) }

// Head returns the current ledger head id ("" when empty).
func (g *Graph) Head(ctx context.Context) (string, error) {
	h, err := g.store.Head(ctx)
	return h.ID, err
}

// Statement builds an in-toto v1 statement for a jiv node kind.
func Statement(kind string, subject []map[string]any, predicate map[string]any) map[string]any {
	return map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"subject":       subject,
		"predicateType": schema.PredicateTypes[kind],
		"predicate":     predicate,
	}
}

// SubjectOf builds a subject entry from a name and a digest.
func SubjectOf(name string, d digest.Digest) map[string]any {
	return map[string]any{"name": name, "digest": map[string]any{d.Kind: d.Value}}
}

// SubjectOfNode builds a subject entry pointing at a node id.
func SubjectOfNode(name, id string) map[string]any {
	d, _ := digest.FromNodeID(id)
	return SubjectOf(name, d)
}

// Write sets prev to the head, canonicalizes, signs and appends a node.
func (g *Graph) Write(ctx context.Context, signer sign.Signer, kind string, subject []map[string]any, predicate map[string]any) (*Node, error) {
	head, err := g.Head(ctx)
	if err != nil {
		return nil, err
	}
	if head == "" {
		predicate["prev"] = nil
	} else {
		predicate["prev"] = head
	}
	stmt := Statement(kind, subject, predicate)
	raw, err := canon.Value(stmt)
	if err != nil {
		return nil, errs.Wrap(err, "E_SCHEMA", "statement cannot be canonicalized", "")
	}
	env, err := signer.Sign(raw)
	if err != nil {
		return nil, errs.Wrap(err, "E_SIGN_FAILED", "signing failed", "")
	}
	return g.Append(ctx, env.Bytes())
}

// Append is the single write path. envelopeJSON is a DSSE envelope; the
// node is verified, validated, checked against the invariants, indexed and
// appended in that order. Any failure leaves the ledger untouched.
func (g *Graph) Append(ctx context.Context, envelopeJSON []byte) (*Node, error) {
	env, err := sign.ParseEnvelope(envelopeJSON)
	if err != nil {
		return nil, err
	}
	payload, signers, err := sign.Verify(env, g.keys)
	if err != nil {
		return nil, err
	}
	// Canonical form: the id is over the canonical bytes, and a payload that
	// is not already canonical is rejected so that ids are unambiguous.
	raw, err := canon.Bytes(payload)
	if err != nil {
		return nil, errs.New("E_SCHEMA", "payload is not valid JSON", err.Error(), "statements are JSON canonicalized with JCS (RFC 8785)", "")
	}
	if string(raw) != string(payload) {
		return nil, errs.New("E_SCHEMA", "payload is not in canonical form", "JCS re-encoding differs from the signed bytes",
			"the signed bytes must be the JCS canonical encoding so every implementation computes the same id (NFR-03, NFR-04)",
			"canonicalize the statement with RFC 8785 before signing")
	}
	if err := sign.ValidateStatement(raw); err != nil {
		return nil, err
	}
	var stmt jm
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if err := dec.Decode(&stmt); err != nil {
		return nil, errs.Internal(err)
	}
	kind, ok := schema.KindForPredicateType(stmt.str("predicateType"))
	if !ok {
		return nil, errs.New("E_SCHEMA", "unknown predicateType", stmt.str("predicateType"),
			"jiv accepts only its own node kinds (Article X)", "https://jiv.dev/claim/v0")
	}
	if err := schema.Validate(kind, map[string]any(stmt)); err != nil {
		return nil, errs.New("E_SCHEMA", "node does not match its schema", err.Error(),
			"fields are closed sets; unknown or malformed fields are rejected, not preserved (G-8, Article XII)",
			"see schemas/"+kind+"-v0.json")
	}
	n := &Node{
		ID:        digest.NodeID(raw),
		Kind:      kind,
		Signers:   signers,
		Statement: stmt,
		Predicate: stmt.obj("predicate"),
		Subject:   stmt.objs("subject"),
		Envelope:  env,
		raw:       raw,
	}
	n.Prev = n.Predicate.str("prev")
	n.Created = createdOf(n)
	if n.Created == "" {
		n.Created = g.NowString()
	}
	// Token verification precedes the invariants on every write (contract
	// §6): an unauthorized or expired token never reaches semantic checks.
	if g.authorize != nil {
		if err := g.authorize(n); err != nil {
			return nil, err
		}
	}
	// Chain check happens in the ledger too, but a clear early error helps.
	head, err := g.Head(ctx)
	if err != nil {
		return nil, err
	}
	if n.Prev != head {
		return nil, errs.New("E_CHAIN_BROKEN", "node's prev does not name the ledger head",
			fmt.Sprintf("prev %q, head %q", n.Prev, head),
			"each node chains to the previous node in its ledger (G-7); the ledger moved since this node was built",
			"rebuild the node with prev set to the current head").With(map[string]any{"prev": n.Prev, "head": head})
	}
	if err := g.checkSize(n); err != nil {
		return nil, err
	}
	edges, paths, extra, err := g.checkInvariants(ctx, n)
	if err != nil {
		return nil, err
	}
	row, err := g.store.Append(ctx, ledger.Entry{
		ID: n.ID, Kind: kind, Prev: n.Prev, Envelope: envelopeJSON, Statement: raw, Created: n.Created,
		Index: func(tx *sql.Tx) error {
			seq := int64(0)
			if err := tx.QueryRowContext(ctx, `SELECT seq FROM nodes WHERE id = ?`, n.ID).Scan(&seq); err != nil {
				return errs.Internal(err)
			}
			for _, e := range edges {
				if _, err := tx.ExecContext(ctx, `INSERT INTO edges (src, rel, dst, seq) VALUES (?, ?, ?, ?)`, e.src, e.rel, e.dst, seq); err != nil {
					return errs.Internal(err)
				}
			}
			for _, p := range paths {
				if _, err := tx.ExecContext(ctx, `INSERT INTO node_paths (node_id, kind, path, seq) VALUES (?, ?, ?, ?)`, n.ID, kind, p, seq); err != nil {
					return errs.Internal(err)
				}
			}
			return extra(tx, seq)
		},
	})
	if err != nil {
		return nil, err
	}
	n.Seq = row.Seq
	return n, nil
}

type edge struct{ src, rel, dst string }

func createdOf(n *Node) string {
	for _, k := range []string{"created", "issued", "granted", "at"} {
		if s := n.Predicate.str(k); s != "" {
			return s
		}
	}
	return ""
}

// NFR-06 size bounds.
func (g *Graph) checkSize(n *Node) error {
	limits := map[string]int{"receipt": 4 * 1024, "claim": 64 * 1024, "event": 512}
	if lim, ok := limits[n.Kind]; ok && len(n.raw) > lim {
		return errs.New("E_SIZE", fmt.Sprintf("%s exceeds its size bound", n.Kind),
			fmt.Sprintf("%d bytes, limit %d", len(n.raw), lim),
			"ledger growth is bounded by claims, not by activity (NFR-06); large content belongs in blobs referenced by digest",
			"move bulk content to an evidence or rationale blob and reference its digest")
	}
	return nil
}

// Get loads and decodes a node.
func (g *Graph) Get(ctx context.Context, id string) (*Node, error) {
	row, err := g.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return g.decode(row)
}

func (g *Graph) decode(row ledger.Row) (*Node, error) {
	var stmt jm
	if err := json.Unmarshal(row.Statement, &stmt); err != nil {
		return nil, errs.Internal(err)
	}
	env, err := sign.ParseEnvelope(row.Envelope)
	if err != nil {
		return nil, err
	}
	var signers []string
	for _, s := range env.Signatures {
		signers = append(signers, s.KeyID)
	}
	n := &Node{ID: row.ID, Kind: row.Kind, Seq: row.Seq, Prev: row.Prev, Created: row.Created, Signers: signers,
		Statement: stmt, Predicate: stmt.obj("predicate"), Subject: stmt.objs("subject"), Envelope: env, raw: row.Statement}
	return n, nil
}

// getKind loads a node and checks its kind, mapping absence to E_MISSING_EDGE.
func (g *Graph) getKind(ctx context.Context, id, kind, rel, from string) (*Node, error) {
	n, err := g.Get(ctx, id)
	if err != nil {
		if errs.Is(err, "E_NOT_FOUND") {
			return nil, errs.New("E_MISSING_EDGE", fmt.Sprintf("%s edge targets a node not in the ledger", rel),
				fmt.Sprintf("%s -> %s (%s)", from, id, rel),
				"every edge must point at an existing node; edges to the future are impossible in a content-addressed DAG (G-1, G-6)",
				"record the target first, then the node that references it")
		}
		return nil, err
	}
	if kind != "" && n.Kind != kind {
		return nil, errs.New("E_MISSING_EDGE", fmt.Sprintf("%s edge targets a %s, expected a %s", rel, n.Kind, kind),
			fmt.Sprintf("%s -> %s", from, id), "edge targets are a closed set per node type (graph model)", "")
	}
	return n, nil
}

// Scan visits every node of a kind ("" for all) in sequence order.
func (g *Graph) Scan(ctx context.Context, kind string, fn func(*Node) error) error {
	return g.store.Scan(ctx, kind, func(r ledger.Row) error {
		n, err := g.decode(r)
		if err != nil {
			return err
		}
		return fn(n)
	})
}

func badSigner(n *Node, expected string) error {
	return errs.New("E_BAD_SIGNATURE", fmt.Sprintf("%s is not signed by its expected signer", n.Kind),
		fmt.Sprintf("signed by %v, expected %s", n.Signers, expected),
		"a node's writer signs it (graph model; D-10): a claim by its producer, a receipt by its verifier, an intent by its principal",
		"sign as "+expected)
}

func signedBy(n *Node, id string) bool {
	for _, s := range n.Signers {
		if s == id {
			return true
		}
	}
	return false
}
