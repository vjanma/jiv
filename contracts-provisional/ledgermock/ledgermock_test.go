// Contract tests for the ledgermock double (T-61, PR 1 of 3). Written before
// the implementation, they pin what the double must be: a thin, honest wrap of
// the REAL ledger at :memory: — same schema, same append-only triggers, same
// hash chain — plus graph assertion helpers (append-ordering, chain validity,
// tombstone-free reads) for the adapter's end-to-end tests. No interface is
// extracted over ledger.Store (T-40's call, not ours).
package ledgermock_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"jiv.dev/jiv/contracts-provisional/ledgermock"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/sign"
)

const (
	principal = "user:vj@example.com"
	agentID   = "agent:codex-cloud/test-runner"
	locator   = "codex://sdk/acme/widget-repo/run_9dK3"
	goal      = "make the widget flange streaming"
	createdAt = "2026-09-24T10:00:00Z"
)

// Opaque tree digests: the graph layer sees {kind, value} pairs only, so the
// ledgermock contract needs no git at all.
var (
	baseTree   = digest.Digest{Kind: "git-tree-sha1", Value: strings.Repeat("1", 40)}
	candTree   = digest.Digest{Kind: "git-tree-sha1", Value: strings.Repeat("2", 40)}
	revertTree = digest.Digest{Kind: "git-tree-sha1", Value: strings.Repeat("3", 40)}
)

type seeded struct {
	policyID  string
	intentID  string
	attemptID string
	claimID   string
}

func openMock(t *testing.T) *ledgermock.Mock {
	t.Helper()
	m, err := ledgermock.Open()
	if err != nil {
		t.Fatalf("ledgermock.Open: %v", err)
	}
	t.Cleanup(func() { m.Close() })
	return m
}

func signer(t *testing.T, m *ledgermock.Mock, identity string) sign.Signer {
	t.Helper()
	s, err := m.SignerFor(identity)
	if err != nil {
		t.Fatalf("signer for %s: %v", identity, err)
	}
	return s
}

func write(t *testing.T, m *ledgermock.Mock, identity, kind string, subject []map[string]any, pred map[string]any) *graph.Node {
	t.Helper()
	n, err := m.Graph.Write(context.Background(), signer(t, m, identity), kind, subject, pred)
	if err != nil {
		t.Fatalf("write %s: %v", kind, err)
	}
	return n
}

func seedCore(t *testing.T, m *ledgermock.Mock) seeded {
	t.Helper()

	// policy-node first: admission's PolicyNode lookup needs it recorded.
	// Mirrors ensurePolicyNode (internal/verbs/common.go): one subject named
	// "policy" carrying the doc digest; the predicate carries the doc itself.
	policyDoc := map[string]any{
		"name":      "default",
		"version":   0,
		"signed_by": principal,
		"tiers":     []any{map[string]any{"name": "standard"}},
	}
	polBytes, err := json.Marshal(policyDoc)
	if err != nil {
		t.Fatal(err)
	}
	pol := write(t, m, principal, "policy-node", []map[string]any{
		graph.SubjectOf("policy", digest.SHA256(polBytes)),
	}, map[string]any{
		"policy":  policyDoc,
		"created": createdAt,
	})

	in := write(t, m, principal, "intent", []map[string]any{
		graph.SubjectOf("goal", digest.SHA256([]byte(goal))),
	}, map[string]any{
		"goal":      goal,
		"footprint": []any{"src/**"},
		"external":  []any{},
		"principal": principal,
		"created":   createdAt,
	})

	producer := producerBlock()
	at := write(t, m, agentID, "attempt", []map[string]any{
		graph.SubjectOf("base", baseTree),
	}, map[string]any{
		"intent":   in.ID,
		"producer": producer,
		"base":     map[string]any{"tree": map[string]any{"kind": baseTree.Kind, "value": baseTree.Value}},
		"created":  createdAt,
	})

	cl := write(t, m, agentID, "claim", []map[string]any{
		graph.SubjectOf("candidate", candTree),
	}, claimPredicate(in.ID, at.ID))

	return seeded{policyID: pol.ID, intentID: in.ID, attemptID: at.ID, claimID: cl.ID}
}

// producerBlock is the full producer shape claim-v0 requires on attempts
// and claims alike.
func producerBlock() map[string]any {
	return map[string]any{
		"agent_id":   agentID,
		"principal":  principal,
		"delegation": []any{},
		"host":       map[string]any{"kind": "codex-cloud", "locator": locator},
		"model_asserted": map[string]any{
			"family": "codex", "id": "gpt-5.1-codex", "version": "1",
		},
	}
}

func claimPredicate(intentID, attemptID string) map[string]any {
	return map[string]any{
		"intent": map[string]any{
			"id":          intentID,
			"goal_digest": map[string]any{"kind": "sha256", "value": digest.SHA256([]byte(goal)).Value},
			"footprint":   []any{"src/**"},
			"external":    []any{},
		},
		"base":     map[string]any{"tree": map[string]any{"kind": baseTree.Kind, "value": baseTree.Value}},
		"producer": producerBlock(),
		"attempt":  map[string]any{"id": attemptID, "coverage": "events"},
		"authorship": []any{map[string]any{
			"path":  "src/handler.py",
			"hunks": []any{map[string]any{"range": []any{1, 3}, "class": "agent"}},
		}},
		"rationale": []any{map[string]any{
			"kind":   "assertion",
			"source": "producer-supplied",
			"blob":   map[string]any{"kind": "sha256", "value": digest.SHA256([]byte(goal)).Value},
		}},
		"siblings": []any{},
		"fulfills": false,
		"created":  createdAt,
	}
}

// seedRevoke admits the core claim, then revokes the admission through a
// second claim from the same producer (the reverts edge). Returns the
// admission id and the revocation row id.
func seedRevoke(t *testing.T, m *ledgermock.Mock, s seeded) (string, string) {
	t.Helper()
	ad := write(t, m, principal, "admission", []map[string]any{
		graph.SubjectOfNode("claim", s.claimID),
	}, map[string]any{
		"policy":       map[string]any{"name": "default", "version": 0, "tier": "standard"},
		"satisfied_by": []any{},
		"decision":     "admit",
		"mode":         "local",
		"created":      createdAt,
	})

	rv := write(t, m, agentID, "claim", []map[string]any{
		graph.SubjectOf("candidate", revertTree),
	}, func() map[string]any {
		p := claimPredicate(s.intentID, s.attemptID)
		p["reverts"] = s.claimID
		return p
	}())

	rev := write(t, m, principal, "revocation", []map[string]any{
		graph.SubjectOfNode("admission", ad.ID),
	}, map[string]any{
		"via":    rv.ID,
		"reason": "downstream failure reproduced",
		"scope": map[string]any{
			"covered":                  []any{"src/handler.py"},
			"excluded":                 []any{},
			"unknown_external_effects": false,
		},
		"created": createdAt,
	})
	return ad.ID, rev.ID
}

func TestOpen_IsRealLedger(t *testing.T) {
	m := openMock(t)
	if m.Ledger == nil || m.Graph == nil {
		t.Fatal("mock must expose the real ledger store and graph")
	}

	// The mock is honest because the ledger is real: append-only triggers
	// refuse row surgery. SQLite triggers fire per row, so the table must
	// hold rows first — against an empty table UPDATE/DELETE are no-ops.
	seedCore(t, m)
	if _, err := m.Ledger.DB().Exec(`UPDATE nodes SET created = '2000-01-01T00:00:00Z'`); err == nil {
		t.Fatal("UPDATE on raw ledger rows succeeded: append-only triggers are part of the contract")
	}
	if _, err := m.Ledger.DB().Exec(`DELETE FROM nodes`); err == nil {
		t.Fatal("DELETE on raw ledger rows succeeded: append-only triggers are part of the contract")
	}

	// And the graph refuses anything that does not verify: a doctored
	// envelope — signature over different bytes — must not append.
	m2 := openMock(t)
	core := seedCore(t, m2)
	n, err := m2.Graph.Get(context.Background(), core.claimID)
	if err != nil {
		t.Fatalf("get claim: %v", err)
	}
	doctored := bytes.Replace(n.Envelope.Bytes(), []byte(`"payload":"`), []byte(`"payload":"AAAA`), 1)
	if _, err := m2.Graph.Append(context.Background(), doctored); err == nil {
		t.Fatal("append accepted an envelope whose signature no longer verifies")
	}
}

func TestAppendOrderAndChainValid(t *testing.T) {
	m := openMock(t)
	ctx := context.Background()
	s := seedCore(t, m)

	m.AssertChainValid(t)
	m.AssertAppendOrder(t, "policy-node", "intent", "attempt", "claim")

	nodes, err := m.AppendOrder(ctx)
	if err != nil {
		t.Fatalf("append order: %v", err)
	}
	for i := 1; i < len(nodes); i++ {
		if nodes[i].Prev != nodes[i-1].ID {
			t.Errorf("node %d (%s) prev = %s, want %s", i, nodes[i].Kind, nodes[i].Prev, nodes[i-1].ID)
		}
	}

	// Raw reads resolve ids the seed returned.
	for _, id := range []string{s.policyID, s.intentID, s.attemptID, s.claimID} {
		if _, err := m.RawNode(ctx, id); err != nil {
			t.Errorf("raw read %s: %v", id, err)
		}
	}
	if _, ok, err := m.Node(ctx, s.claimID); err != nil || !ok {
		t.Errorf("tombstone-free read of live claim: ok=%v err=%v", ok, err)
	}
	if tomb, err := m.IsTombstoned(ctx, s.claimID); err != nil || tomb {
		t.Errorf("live chain must report nothing tombstoned, got tomb=%v err=%v", tomb, err)
	}
	m.AssertReadsTombstoneFree(t)
}

func TestTombstoneFreeReads(t *testing.T) {
	m := openMock(t)
	ctx := context.Background()
	s := seedCore(t, m)
	admissionID, revocationID := seedRevoke(t, m, s)

	// The revocation is a new row; the raw ledger keeps every row (Article V).
	if _, err := m.RawNode(ctx, admissionID); err != nil {
		t.Fatalf("raw read must keep the revoked admission: %v", err)
	}
	if _, err := m.RawNode(ctx, revocationID); err != nil {
		t.Fatalf("raw read of the revocation row: %v", err)
	}
	if tomb, err := m.IsTombstoned(ctx, admissionID); err != nil || !tomb {
		t.Fatalf("admission with a revocation row must be tombstoned, got tomb=%v err=%v", tomb, err)
	}

	// Tombstone-free reads surface live records only.
	if _, ok, err := m.Node(ctx, admissionID); err != nil || ok {
		t.Errorf("tombstoned admission leaked into tombstone-free read (ok=%v err=%v)", ok, err)
	}
	live, err := m.NodesOfKind(ctx, "admission")
	if err != nil {
		t.Fatalf("live admissions: %v", err)
	}
	if len(live) != 0 {
		t.Errorf("want 0 live admissions after revocation, got %d", len(live))
	}

	// The claims themselves stay live history — including the reverted one.
	claims, err := m.NodesOfKind(ctx, "claim")
	if err != nil {
		t.Fatalf("live claims: %v", err)
	}
	if len(claims) != 2 {
		t.Errorf("want both claims visible (original + revert), got %d", len(claims))
	}

	// A revocation is an append, not a mutation: chain still valid, order intact.
	m.AssertChainValid(t)
	m.AssertAppendOrder(t, "policy-node", "intent", "attempt", "claim", "admission", "claim", "revocation")
	m.AssertReadsTombstoneFree(t)
}
