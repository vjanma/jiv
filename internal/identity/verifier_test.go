package identity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/sign"
)

// ---- fixtures ----

func allGrants() []ScopeGrant {
	return []ScopeGrant{{Verb: "intend", Path: "**"}, {Verb: "adopt", Path: "**"}, {Verb: "claim", Path: "**"},
		{Verb: "verify", Path: "**"}, {Verb: "compare", Path: "**"}, {Verb: "admit", Path: "**"},
		{Verb: "revoke", Path: "**"}, {Verb: "why", Path: "**"}}
}

const testPrincipal = "user:vj@example.com"

// writeRegistries writes the two registry files and loads them.
func writeRegistries(t *testing.T, principals, agents string) (*PrincipalRegistry, *AgentRegistry) {
	t.Helper()
	dir := t.TempDir()
	pp := filepath.Join(dir, "principals.json")
	ap := filepath.Join(dir, "agents.json")
	if principals != "" {
		if err := os.WriteFile(pp, []byte(principals), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if agents != "" {
		if err := os.WriteFile(ap, []byte(agents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pr, err := LoadPrincipals(pp)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := LoadAgents(ap)
	if err != nil {
		t.Fatal(err)
	}
	return pr, ag
}

func grantsJSON(gs []ScopeGrant) string {
	b, err := json.Marshal(gs)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func openPrincipalsAll(t *testing.T) (*PrincipalRegistry, *AgentRegistry) {
	return writeRegistries(t,
		`{"version":1,"principals":{"`+testPrincipal+`":{"delegable":`+grantsJSON(allGrants())+`}}}`,
		`{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":`+grantsJSON(allGrants())+`},{"pattern":"agent:verifier/*","ceiling":`+grantsJSON(allGrants())+`}]}`)
}

// verifierFor mints a token at t0 with the given scope and builds a
// Verifier over a mutable clock.
func verifierFor(t *testing.T, ks *sign.Keystore, scope []ScopeGrant, pr *PrincipalRegistry, ag *AgentRegistry, now func() time.Time, revs RevocationLookup) *Verifier {
	t.Helper()
	m := mintFor(t, ks, testPrincipal, MintInput{Principal: testPrincipal, Scope: scope, SessionExpiry: t0.Add(time.Hour)})
	v, err := NewVerifier(m.Envelope, ks, true, pr, ag, now, revs)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func nodeOf(kind string, pred map[string]any) *graph.Node {
	n := &graph.Node{Kind: kind}
	n.Predicate = pred
	return n
}

func intentNode() *graph.Node {
	return nodeOf("intent", map[string]any{"goal": "g", "footprint": []any{"src/x.go"}, "external": []any{}, "principal": testPrincipal})
}

// ---- the intersection rule ----

// AC: effective permission is principal rights ∩ agent ceiling ∩ task
// scope — a write whose driving verb is granted by all three factors
// passes (contract §3).
func TestAuthorizeNodeIntersectionHappyPath(t *testing.T) {
	ks := testKeystore(t)
	pr, ag := openPrincipalsAll(t)
	v := verifierFor(t, ks, fullScope(), pr, ag, func() time.Time { return t0.Add(time.Minute) }, nil)
	if err := v.AuthorizeNode(intentNode()); err != nil {
		t.Fatalf("granted write refused: %v", err)
	}
}

// Each factor of the intersection can deny on its own, and the denial is
// E_SCOPE_EXCEEDED with the failing factor named (contract §3, Article VII).
func TestAuthorizeNodeDenials(t *testing.T) {
	ks := testKeystore(t)
	clock := func() time.Time { return t0 }
	allPr, allAg := openPrincipalsAll(t)
	cases := []struct {
		name  string
		scope []ScopeGrant
		pr    string // principals.json ("" = all-access fixture)
		ag    string // agents.json
		node  *graph.Node
	}{
		{"verb not in task scope", []ScopeGrant{{Verb: "verify", Path: "**"}}, "", "", intentNode()},
		{"grant not within agent ceiling", []ScopeGrant{{Verb: "claim", Path: "**"}}, "",
			`{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":[{"verb":"verify","path":"**"}]}]}`,
			nodeOf("claim", map[string]any{"producer": map[string]any{"agent_id": "agent:x/1"}})},
		{"grant not within principal rights", []ScopeGrant{{Verb: "admit", Path: "**"}},
			`{"version":1,"principals":{"` + testPrincipal + `":{"delegable":[{"verb":"claim","path":"**"}]}}}`, "",
			nodeOf("admission", map[string]any{"policy": map[string]any{"name": "p", "version": 0}})},
		{"unregistered agent", []ScopeGrant{{Verb: "claim", Path: "**"}}, "",
			`{"version":1,"agents":[]}`,
			nodeOf("claim", map[string]any{"producer": map[string]any{"agent_id": "agent:x/1"}})},
		{"principal absent from registry", []ScopeGrant{{Verb: "claim", Path: "**"}},
			`{"version":1,"principals":{"user:other@example.com":{"delegable":[{"verb":"claim","path":"**"}]}}}`, "",
			nodeOf("claim", map[string]any{"producer": map[string]any{"agent_id": "agent:x/1"}})},
		{"scope never touches the node's paths", []ScopeGrant{{Verb: "intend", Path: "docs/**"}}, "", "", intentNode()},
		{"unknown node kind", allGrants(), "", "", nodeOf("gizmo", map[string]any{})},
	}
	for _, c := range cases {
		pr, ag := allPr, allAg
		if c.pr != "" || c.ag != "" {
			pr, ag = writeRegistries(t, c.pr, c.ag)
		}
		v := verifierFor(t, ks, c.scope, pr, ag, clock, nil)
		if e := v.AuthorizeNode(c.node); !errs.Is(e, "E_SCOPE_EXCEEDED") {
			t.Fatalf("%s: want E_SCOPE_EXCEEDED, got %v", c.name, e)
		}
	}
}

// A grant narrower than `**` sits inside a ceiling that covers it — the
// glob-containment rule (grant glob matched as a path by the ceiling glob).
func TestAuthorizeNodeGlobNesting(t *testing.T) {
	ks := testKeystore(t)
	pr, ag := writeRegistries(t,
		`{"version":1,"principals":{"`+testPrincipal+`":{"delegable":[{"verb":"claim","path":"**"}]}}}`,
		`{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":[{"verb":"claim","path":"**"}]}]}`)
	v := verifierFor(t, ks, []ScopeGrant{{Verb: "claim", Path: "src/**"}}, pr, ag, func() time.Time { return t0 }, nil)
	if err := v.AuthorizeNode(nodeOf("claim", map[string]any{"producer": map[string]any{"agent_id": "agent:x/1"},
		"authorship": []any{map[string]any{"path": "src/a.go"}}})); err != nil {
		t.Fatalf("grant inside ** ceiling refused: %v", err)
	}
}

// The task scope's paths bind the writes: a claim whose authorship leaves
// the granted globs is refused even though the verb is granted.
func TestAuthorizeNodePathScope(t *testing.T) {
	ks := testKeystore(t)
	pr, ag := openPrincipalsAll(t)
	v := verifierFor(t, ks, []ScopeGrant{{Verb: "claim", Path: "src/**"}}, pr, ag, func() time.Time { return t0 }, nil)
	in := nodeOf("claim", map[string]any{"producer": map[string]any{"agent_id": "agent:x/1"},
		"authorship": []any{map[string]any{"path": "src/a.go"}}})
	if err := v.AuthorizeNode(in); err != nil {
		t.Fatalf("in-scope authorship refused: %v", err)
	}
	out := nodeOf("claim", map[string]any{"producer": map[string]any{"agent_id": "agent:x/1"},
		"authorship": []any{map[string]any{"path": "cmd/b.go"}}})
	if err := v.AuthorizeNode(out); !errs.Is(err, "E_SCOPE_EXCEEDED") {
		t.Fatalf("out-of-scope authorship: want E_SCOPE_EXCEEDED, got %v", err)
	}
}

// policy-node is a supporting write: a token granting admit OR verify may
// produce it; a token granting only intend may not.
func TestAuthorizeNodeSupportingWrites(t *testing.T) {
	ks := testKeystore(t)
	pr, ag := openPrincipalsAll(t)
	pn := nodeOf("policy-node", map[string]any{"policy": map[string]any{"name": "p", "version": 0, "signed_by": testPrincipal}})
	for verb, want := range map[string]bool{"admit": true, "verify": true, "intend": false} {
		v := verifierFor(t, ks, []ScopeGrant{{Verb: verb, Path: "**"}}, pr, ag, func() time.Time { return t0 }, nil)
		err := v.AuthorizeNode(pn)
		if want && err != nil {
			t.Fatalf("policy-node under %s refused: %v", verb, err)
		}
		if !want && !errs.Is(err, "E_SCOPE_EXCEEDED") {
			t.Fatalf("policy-node under %s: want E_SCOPE_EXCEEDED, got %v", verb, err)
		}
	}
}

// ---- expiry and revocation are the verifier's clock checks ----

func TestAuthorizeNodeExpiredToken(t *testing.T) {
	ks := testKeystore(t)
	pr, ag := openPrincipalsAll(t)
	clock := t0.Add(time.Minute)
	v := verifierFor(t, ks, fullScope(), pr, ag, func() time.Time { return clock }, nil)
	if err := v.AuthorizeNode(intentNode()); err != nil {
		t.Fatal(err)
	}
	clock = t0.Add(2 * time.Hour) // past the one-hour expiry
	if err := v.AuthorizeNode(intentNode()); !errs.Is(err, "E_TOKEN_EXPIRED") {
		t.Fatalf("want E_TOKEN_EXPIRED, got %v", err)
	}
}

// AC (contract §5): writes attempted with a revoked token after the
// revocation time are refused; before it, the token still writes. The
// lookup is WS3.3's ledger-backed list; v0 supplies none.
func TestAuthorizeNodeRevocation(t *testing.T) {
	ks := testKeystore(t)
	pr, ag := openPrincipalsAll(t)
	rec := &RevocationRecord{Principal: testPrincipal, AgentID: "*", RevokedAt: t0.Add(30 * time.Minute), Reason: "session ended"}
	revs := func(principal, agentID string) (*RevocationRecord, bool) { return rec, true }
	clock := t0.Add(time.Minute)
	v := verifierFor(t, ks, fullScope(), pr, ag, func() time.Time { return clock }, revs)
	if err := v.AuthorizeNode(intentNode()); err != nil {
		t.Fatalf("write before revocation time refused: %v", err)
	}
	clock = t0.Add(40 * time.Minute) // past revocation, still inside expiry
	if err := v.AuthorizeNode(intentNode()); !errs.Is(err, "E_TOKEN_REVOKED") {
		t.Fatalf("want E_TOKEN_REVOKED, got %v", err)
	}
}

// ---- the ledger enforces the token on every write ----

// AC: token verified by the ledger on every write; expiry enforced with
// nothing recorded (contract §4, Article VII). This drives the real
// graph.Append with the verifier wired as the write gate.
func TestLedgerRefusesExpiredTokenOnEveryWrite(t *testing.T) {
	ks := testKeystore(t)
	pr, ag := openPrincipalsAll(t)
	clock := t0.Add(time.Minute)
	v := verifierFor(t, ks, fullScope(), pr, ag, func() time.Time { return clock }, nil)

	store, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	g, err := graph.Open(store, graph.Options{Keys: ks, Now: func() time.Time { return clock }, Authorize: v.AuthorizeNode})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ks.SignerFor(testPrincipal)
	if err != nil {
		t.Fatal(err)
	}
	write := func() (*graph.Node, error) {
		return g.Write(context.Background(), signer, "intent",
			[]map[string]any{graph.SubjectOf("goal", digest.SHA256([]byte("g")))},
			map[string]any{"goal": "g", "footprint": []any{"src/**"}, "external": []any{},
				"principal": testPrincipal, "created": clock.UTC().Format(time.RFC3339)})
	}
	first, err := write()
	if err != nil {
		t.Fatalf("write under a live token refused: %v", err)
	}
	clock = t0.Add(2 * time.Hour)
	if _, err := write(); !errs.Is(err, "E_TOKEN_EXPIRED") {
		t.Fatalf("want E_TOKEN_EXPIRED, got %v", err)
	}
	n := 0
	if err := g.Scan(context.Background(), "", func(*graph.Node) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("refused writes must record nothing; ledger holds %d nodes", n)
	}
	if head, _ := g.Head(context.Background()); head != first.ID {
		t.Fatalf("head moved on a refused write: %s", head)
	}
}

// Missing or malformed registry files fail closed, differently: a missing
// file means no delegation is configured (empty), a malformed file is a
// hard error at load.
func TestRegistryLoading(t *testing.T) {
	dir := t.TempDir()
	pr, err := LoadPrincipals(filepath.Join(dir, "absent.json"))
	if err != nil {
		t.Fatalf("missing principals file: %v", err)
	}
	if len(pr.Principals) != 0 {
		t.Fatal("missing file must load as empty")
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"principals":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPrincipals(bad); err == nil {
		t.Fatal("malformed principals file accepted")
	}
	if err := os.WriteFile(bad, []byte(`{"version":1,"principals":{},"extra":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPrincipals(bad); err == nil {
		t.Fatal("unknown registry field accepted (fail closed on closed sets)")
	}
}
