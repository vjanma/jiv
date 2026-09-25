package identity

// WS3.3 (T-52, contract §5): the revocation list is ledger state. Audit
// nodes with action "token-revoke" name the revoked principal+agent pair;
// the record's `at` is the revocation time and `detail` the reason. These
// tests read that list back through the RevocationLookup the WS3.2
// verifier already consults on every write, and through the verifier
// itself (the seam WS3.2 left wired to nil).

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/sign"
)

const revAgent = "agent:claude-code/run-42"

// writeTokenRevocation appends one token-revoke audit node — the record
// shape `jiv auth revoke` writes — and returns its id.
func writeTokenRevocation(t *testing.T, g *graph.Graph, s sign.Signer, principal, agentID, at, reason string) string {
	t.Helper()
	n, err := g.Write(context.Background(), s, "audit",
		[]map[string]any{graph.SubjectOf("token", digest.SHA256([]byte("token:" + agentID)))},
		map[string]any{
			"caller":   principal,
			"target":   "token:" + agentID,
			"nodes":    []any{},
			"at":       at,
			"result":   digest.SHA256([]byte("token-revocation " + principal + " " + agentID)),
			"action":   "token-revoke",
			"identity": map[string]any{"principal": principal, "agent": agentID},
			"detail":   reason,
		})
	if err != nil {
		t.Fatalf("token-revoke audit node refused: %v", err)
	}
	return n.ID
}

// revocationGraph opens a graph over a temp ledger with the test
// keystore's keys trusted, and returns the store, graph and a signer for
// the test principal.
func revocationGraph(t *testing.T) (ledger.Store, *graph.Graph, sign.Signer) {
	t.Helper()
	ks := testKeystore(t)
	s, err := ks.SignerFor(testPrincipal)
	if err != nil {
		t.Fatal(err)
	}
	store, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	g, err := graph.Open(store, graph.Options{Keys: ks, Now: func() time.Time { return t0.Add(time.Hour) }})
	if err != nil {
		t.Fatal(err)
	}
	return store, g, s
}

// AC (contract §5): the revocation list is read back from the ledger —
// audit nodes with action token-revoke, in sequence order, carrying the
// pair, the revocation time and the reason; plain why audits do not
// pollute it.
func TestTokenRevocationsFromLedger(t *testing.T) {
	store, g, s := revocationGraph(t)
	other := "agent:claude-code/run-7"
	idA1 := writeTokenRevocation(t, g, s, testPrincipal, revAgent, t0.Add(time.Minute).Format(time.RFC3339), "session ended")
	idA2 := writeTokenRevocation(t, g, s, testPrincipal, revAgent, t0.Add(2*time.Minute).Format(time.RFC3339), "re-issued in error")
	idB := writeTokenRevocation(t, g, s, testPrincipal, other, t0.Add(3*time.Minute).Format(time.RFC3339), "offboarded")
	// A plain why audit (no action, no identity) is not a revocation.
	if _, err := g.Write(context.Background(), s, "audit",
		[]map[string]any{graph.SubjectOf("target", digest.SHA256([]byte("t")))},
		map[string]any{"caller": testPrincipal, "target": "t", "nodes": []any{},
			"at": t0.Format(time.RFC3339), "result": digest.SHA256([]byte("r"))}); err != nil {
		t.Fatal(err)
	}

	recs, err := TokenRevocations(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 {
		t.Fatalf("got %d revocation records, want 3: %+v", len(recs), recs)
	}
	want := []struct{ agent, reason string; at time.Time; node string }{
		{revAgent, "session ended", t0.Add(time.Minute), idA1},
		{revAgent, "re-issued in error", t0.Add(2 * time.Minute), idA2},
		{other, "offboarded", t0.Add(3 * time.Minute), idB},
	}
	for i, w := range want {
		r := recs[i]
		if r.Principal != testPrincipal || r.AgentID != w.agent || r.Reason != w.reason || r.Node != w.node {
			t.Fatalf("record %d = %+v, want pair (%s, %s) reason %q node %s", i, r, testPrincipal, w.agent, w.reason, w.node)
		}
		if !r.RevokedAt.Equal(w.at) {
			t.Fatalf("record %d revoked_at = %v, want %v", i, r.RevokedAt, w.at)
		}
	}

	// The lookup the verifier consumes: the earliest revocation governs —
	// once revoked, the token is revoked from that instant on.
	lookup, err := LedgerRevocations(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := lookup(testPrincipal, revAgent)
	if !ok {
		t.Fatal("the revoked pair is not reported revoked")
	}
	if !rec.RevokedAt.Equal(t0.Add(time.Minute)) || rec.Reason != "session ended" || rec.Node != idA1 {
		t.Fatalf("the earliest record must govern, got %+v", rec)
	}
	recB, ok := lookup(testPrincipal, other)
	if !ok || recB.Reason != "offboarded" {
		t.Fatalf("the second pair's record: %+v ok=%v", recB, ok)
	}
	if _, ok := lookup(testPrincipal, "agent:x/none"); ok {
		t.Fatal("an unrevoked agent is reported revoked")
	}
	if _, ok := lookup("user:other@example.com", revAgent); ok {
		t.Fatal("a different principal's revocation leaked across pairs")
	}
}

// An empty ledger yields a lookup that revokes nothing.
func TestLedgerRevocationsEmptyLedger(t *testing.T) {
	store, _, _ := revocationGraph(t)
	recs, err := TokenRevocations(context.Background(), store)
	if err != nil || len(recs) != 0 {
		t.Fatalf("empty ledger: %d records, err %v", len(recs), err)
	}
	lookup, err := LedgerRevocations(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lookup(testPrincipal, revAgent); ok {
		t.Fatal("an empty ledger revoked a token")
	}
}

// The WS3.2 seam takes the WS3.3 list: a verifier constructed with the
// ledger-backed lookup refuses the revoked pair's writes after the
// recorded time and admits them before it (contract §5) — the same
// E_TOKEN_REVOKED behavior the stubbed seam test pins.
func TestVerifierRefusesWithLedgerRevocations(t *testing.T) {
	ks := testKeystore(t)
	pr, ag := openPrincipalsAll(t)
	store, g, s := revocationGraph(t)
	writeTokenRevocation(t, g, s, testPrincipal, revAgent, t0.Add(30*time.Minute).Format(time.RFC3339), "session ended")
	lookup, err := LedgerRevocations(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	clock := t0.Add(time.Minute)
	v := verifierFor(t, ks, fullScope(), pr, ag, func() time.Time { return clock }, lookup)
	if err := v.AuthorizeNode(intentNode()); err != nil {
		t.Fatalf("write before the revocation time refused: %v", err)
	}
	clock = t0.Add(40 * time.Minute) // past the revocation, inside expiry
	if err := v.AuthorizeNode(intentNode()); !errs.Is(err, "E_TOKEN_REVOKED") {
		t.Fatalf("want E_TOKEN_REVOKED, got %v", err)
	}
}
