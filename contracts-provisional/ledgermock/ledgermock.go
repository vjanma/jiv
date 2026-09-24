// Package ledgermock is the mock ledger for T-61 contract and E2E tests. It
// wraps the REAL ledger at ledger.Open(":memory:") — same schema, same hash
// chain, same append-only triggers — and adds assertion helpers over the
// graph: append-ordering, chain validity, and tombstone-free reads. It is a
// mock only in the sense that it is private and in-memory; nothing about the
// ledger's behavior is faked. T-40 extracted the ledger.Store interface; the
// mock keeps wrapping the real ledger.
package ledgermock

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/sign"
)

// Mock is a private, in-memory ledger wired to its graph. Tests append
// signed envelopes through the wrappers and assert on the resulting graph.
type Mock struct {
	Ledger ledger.Store
	Graph  *graph.Graph

	keys    *sign.Keystore
	keysDir string
}

// Open starts a private ledger backed by the real ledger at :memory: with a
// fresh per-test keystore. Named Open to mirror ledger.Open, which it wraps.
func Open() (*Mock, error) {
	st, err := ledger.Open(":memory:")
	if err != nil {
		return nil, fmt.Errorf("ledgermock: open ledger: %w", err)
	}
	keysDir, err := os.MkdirTemp("", "jiv-ledgermock-keys-")
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("ledgermock: keys dir: %w", err)
	}
	ks, err := sign.OpenKeystore(keysDir)
	if err != nil {
		st.Close()
		os.RemoveAll(keysDir)
		return nil, fmt.Errorf("ledgermock: keystore: %w", err)
	}
	g, err := graph.Open(st, graph.Options{Keys: ks})
	if err != nil {
		st.Close()
		os.RemoveAll(keysDir)
		return nil, fmt.Errorf("ledgermock: graph: %w", err)
	}
	return &Mock{Ledger: st, Graph: g, keys: ks, keysDir: keysDir}, nil
}

// Close releases the ledger and removes the keystore directory.
func (m *Mock) Close() error {
	err := m.Ledger.Close()
	os.RemoveAll(m.keysDir)
	return err
}

// SignerFor returns a signer for a local keystore identity — the same
// local-dev Ed25519 path production tests use (D-16).
func (m *Mock) SignerFor(identity string) (sign.Signer, error) {
	return m.keys.SignerFor(identity)
}

// AppendIntent appends an intent node, returning its id.
func (m *Mock) AppendIntent(ctx context.Context, env *sign.Envelope) (string, error) {
	return m.appendEnvelope(ctx, env)
}

// AppendAttempt appends an attempt node, returning its id.
func (m *Mock) AppendAttempt(ctx context.Context, env *sign.Envelope) (string, error) {
	return m.appendEnvelope(ctx, env)
}

// AppendClaim appends a claim node, returning its id.
func (m *Mock) AppendClaim(ctx context.Context, env *sign.Envelope) (string, error) {
	return m.appendEnvelope(ctx, env)
}

// AppendAdmission appends an admission node, returning its id.
func (m *Mock) AppendAdmission(ctx context.Context, env *sign.Envelope) (string, error) {
	return m.appendEnvelope(ctx, env)
}

// AppendRevocation appends a revocation node. In the graph a revocation is a
// new row, never a mutation (Article V); tests use it to check that
// tombstone-free reads hide the target without erasing history.
func (m *Mock) AppendRevocation(ctx context.Context, env *sign.Envelope) (string, error) {
	return m.appendEnvelope(ctx, env)
}

// appendEnvelope serializes the signed envelope and appends it through the
// real graph path (signature verified, schema checked, chain advanced),
// returning the new node's id.
func (m *Mock) appendEnvelope(ctx context.Context, env *sign.Envelope) (string, error) {
	raw, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("ledgermock: marshal envelope: %w", err)
	}
	n, err := m.Graph.Append(ctx, raw)
	if err != nil {
		return "", err
	}
	return n.ID, nil
}

// AppendOrder returns every node in ledger order (seq 1..n), unfiltered —
// the raw view tombstone-free reads are checked against.
func (m *Mock) AppendOrder(ctx context.Context) ([]*graph.Node, error) {
	var out []*graph.Node
	err := m.Graph.Scan(ctx, "", func(n *graph.Node) error {
		out = append(out, n)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ChainValid verifies the ledger's hash chain end to end.
func (m *Mock) ChainValid(ctx context.Context) error {
	return m.Ledger.Verify(ctx)
}

// RawNode reads the unfiltered ledger: every row, tombstoned or not.
func (m *Mock) RawNode(ctx context.Context, id string) (*graph.Node, error) {
	return m.Graph.Get(ctx, id)
}

// IsTombstoned reports whether a revocation row targets the node. A
// tombstone is a revocation (Article V: tombstones are new rows, never
// mutations); T-35's evidence tombstones would extend exactly here.
func (m *Mock) IsTombstoned(ctx context.Context, id string) (bool, error) {
	n, err := m.Graph.Get(ctx, id)
	if err != nil {
		return false, err
	}
	if n.Kind != "admission" {
		return false, nil
	}
	rev, err := m.Graph.RevocationFor(ctx, id)
	if err != nil {
		return false, err
	}
	return rev != nil, nil
}

// Node is the tombstone-free read: ok is false for records a revocation has
// withdrawn, true for live ones.
func (m *Mock) Node(ctx context.Context, id string) (*graph.Node, bool, error) {
	tomb, err := m.IsTombstoned(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if tomb {
		return nil, false, nil
	}
	n, err := m.Graph.Get(ctx, id)
	if err != nil {
		return nil, false, err
	}
	return n, true, nil
}

// NodesOfKind lists live records of a kind, tombstoned ones filtered out.
// The :memory: ledger pins a single SQL connection (ledger.Open sets
// SetMaxOpenConns(1)), so this materializes the scan before checking
// tombstones — no query may run while a scan cursor is open, or the pool
// deadlocks.
func (m *Mock) NodesOfKind(ctx context.Context, kind string) ([]*graph.Node, error) {
	var all []*graph.Node
	err := m.Graph.Scan(ctx, kind, func(n *graph.Node) error {
		all = append(all, n)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]*graph.Node, 0, len(all))
	for _, n := range all {
		tomb, err := m.IsTombstoned(ctx, n.ID)
		if err != nil {
			return nil, err
		}
		if !tomb {
			out = append(out, n)
		}
	}
	return out, nil
}

// NodeIDsOfKind lists live ids of a kind.
func (m *Mock) NodeIDsOfKind(ctx context.Context, kind string) ([]string, error) {
	nodes, err := m.NodesOfKind(ctx, kind)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.ID)
	}
	return out, nil
}

// AssertChainValid fails the test if the hash chain does not verify.
func (m *Mock) AssertChainValid(t *testing.T) {
	t.Helper()
	if err := m.ChainValid(context.Background()); err != nil {
		t.Fatalf("ledger chain invalid: %v", err)
	}
}

// AssertAppendOrder fails the test unless the ledger holds exactly the given
// kinds in exactly the given order, with seq 1..n dense.
func (m *Mock) AssertAppendOrder(t *testing.T, kinds ...string) {
	t.Helper()
	nodes, err := m.AppendOrder(context.Background())
	if err != nil {
		t.Fatalf("append order: %v", err)
	}
	if len(nodes) != len(kinds) {
		got := make([]string, 0, len(nodes))
		for _, n := range nodes {
			got = append(got, n.Kind)
		}
		t.Fatalf("ledger holds %d nodes, want %d: %v", len(nodes), len(kinds), got)
	}
	for i, n := range nodes {
		if n.Seq != int64(i+1) {
			t.Errorf("node %d (%s) has seq %d, want %d", i, n.Kind, n.Seq, i+1)
		}
		if n.Kind != kinds[i] {
			t.Errorf("node %d has kind %s, want %s", i, n.Kind, kinds[i])
		}
	}
}

// AssertReadsTombstoneFree checks the global invariant: no tombstoned record
// leaks into a tombstone-free read, no live record is hidden, and the raw
// view still keeps everything.
func (m *Mock) AssertReadsTombstoneFree(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	m.AssertChainValid(t)

	// Materialize the scan first — see NodesOfKind on the single-connection
	// pool: assertions that query must run after the cursor closes.
	var admissions []*graph.Node
	if err := m.Graph.Scan(ctx, "admission", func(n *graph.Node) error {
		admissions = append(admissions, n)
		return nil
	}); err != nil {
		t.Fatalf("scan admissions: %v", err)
	}

	live, err := m.NodesOfKind(ctx, "admission")
	if err != nil {
		t.Fatalf("live admissions: %v", err)
	}
	liveIDs := map[string]bool{}
	for _, n := range live {
		liveIDs[n.ID] = true
	}

	for _, n := range admissions {
		tomb, err := m.IsTombstoned(ctx, n.ID)
		if err != nil {
			t.Fatalf("tombstone check %s: %v", n.ID, err)
		}
		if tomb && liveIDs[n.ID] {
			t.Errorf("tombstoned admission %s leaked into tombstone-free read", n.ID)
		}
		if !tomb && !liveIDs[n.ID] {
			t.Errorf("live admission %s hidden from tombstone-free read", n.ID)
		}
		if tomb {
			if _, ok, err := m.Node(ctx, n.ID); err != nil || ok {
				t.Errorf("Node() must hide tombstoned admission %s (ok=%v err=%v)", n.ID, ok, err)
			}
			if _, err := m.RawNode(ctx, n.ID); err != nil {
				t.Errorf("RawNode() must keep tombstoned admission %s: %v", n.ID, err)
			}
		}
	}
}
