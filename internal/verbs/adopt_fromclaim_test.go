package verbs

// WS4.5 — adopt --from-claim (T-53, FR-205, FR-303; edge case EC-9).
//
// FR-205: when adopt --from-claim is invoked with a claim id whose tree ref
// has not expired, the system materializes that claim's candidate tree into a
// new host workspace and creates an attempt whose base is the claim's
// candidate tree. EC-9: when the tree ref is gone (TTL-swept), adopt
// --from-claim fails with E_TREE_EXPIRED and why still answers from the
// record — provenance outlives evidence.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/errs"
)

// resumeSetup runs the journey up to one unadmitted claim: intent, an
// adopted worktree attempt, an edit, a plain claim (no stamp — the durable
// line stays put; the claim ref and candidate tree live in the content
// store). Returns the harness, the intent id, the claim id and the claim's
// candidate tree value.
func resumeSetup(t *testing.T) (h *harness, intentID, claimID, candTree string) {
	t.Helper()
	h = newHarness(t)
	intent := h.must("intend", IntendIn{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})
	intentID = intent["intent"].(string)
	wtA := filepath.Join(filepath.Dir(h.dir), "wt-a")
	attempt := h.must("adopt", AdoptIn{Host: "git-worktree", Locator: wtA, Intent: intentID})
	A := attempt["attempt"].(string)
	os.WriteFile(filepath.Join(wtA, "src/parser/reader.py"), []byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644)
	claim := h.must("claim", ClaimIn{Attempt: A, Fulfills: true})
	claimID = claim["claim"].(string)
	candTree = claim["candidate"].(map[string]any)["tree"].(map[string]any)["value"].(string)
	return h, intentID, claimID, candTree
}

// TestAdoptFromClaimMaterializesCandidateTree: FR-205's happy path — the
// claim's candidate tree is materialized into a new workspace and the new
// attempt's base is that candidate tree (AC 1, 2).
func TestAdoptFromClaimMaterializesCandidateTree(t *testing.T) {
	h, _, C, cand := resumeSetup(t)
	wtB := filepath.Join(filepath.Dir(h.dir), "wt-b")

	res := h.must("adopt", AdoptIn{FromClaim: C, Locator: wtB})

	if res["state"] != "adopted" {
		t.Fatalf("state %v", res["state"])
	}
	if res["coverage"] != "tree-only" {
		t.Fatalf("coverage %v, want tree-only: a resumed attempt has no event stream yet (FR-204)", res["coverage"])
	}
	base := res["base"].(map[string]any)["tree"].(map[string]any)["value"].(string)
	if base != cand {
		t.Fatalf("attempt base %s, want the claim's candidate tree %s (FR-205)", base, cand)
	}
	// The workspace carries the lost path's content — the resume is real.
	b, err := os.ReadFile(filepath.Join(wtB, "src/parser/reader.py"))
	if err != nil || !strings.Contains(string(b), "yield") {
		t.Fatalf("materialized workspace does not carry the candidate content: %v", err)
	}
	// Provenance in the ledger: the attempt resumes the claim (G-6) and its
	// base records the tree only — the materialize commit is scaffolding, not
	// provenance, and is never written as base.commit.
	n, err := h.repo.Graph.Get(context.Background(), res["attempt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if got := n.Pred()["resumes"]; got != C {
		t.Fatalf("attempt resumes %v, want %s", got, C)
	}
	if _, hasCommit := n.Pred()["base"].(map[string]any)["commit"]; hasCommit {
		t.Fatal("a from-claim attempt's base records a commit; it bases on a tree, not a commit")
	}
}

// TestAdoptFromClaimEnablesFreshClaim: the resumed attempt is productive — a
// claim from it bases on the resumed candidate tree (US-4's resuming a lost
// path).
func TestAdoptFromClaimEnablesFreshClaim(t *testing.T) {
	h, _, C, cand := resumeSetup(t)
	wtB := filepath.Join(filepath.Dir(h.dir), "wt-b")
	res := h.must("adopt", AdoptIn{FromClaim: C, Locator: wtB})
	A2 := res["attempt"].(string)

	os.WriteFile(filepath.Join(wtB, "src/parser/reader.py"), []byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n\ndef read_all(paths):\n    for p in paths:\n        yield from read(p)\n"), 0o644)
	claim2 := h.must("claim", ClaimIn{Attempt: A2, Fulfills: true})
	base2 := claim2["base"].(map[string]any)["tree"].(map[string]any)["value"].(string)
	if base2 != cand {
		t.Fatalf("fresh claim's base %s, want the resumed candidate tree %s", base2, cand)
	}
}

// TestAdoptFromClaimExpiredRefFailsClosed: with the claim's tree ref
// TTL-swept, adopt --from-claim fails with E_TREE_EXPIRED and a teaching
// error (AC 3; EC-9).
func TestAdoptFromClaimExpiredRefFailsClosed(t *testing.T) {
	h, _, C, _ := resumeSetup(t)
	if err := h.repo.Git.DeleteClaimRef(C); err != nil {
		t.Fatal(err)
	}
	_, err := h.run("adopt", AdoptIn{FromClaim: C, Locator: filepath.Join(filepath.Dir(h.dir), "wt-b")})
	if !errs.Is(err, "E_TREE_EXPIRED") {
		t.Fatalf("want E_TREE_EXPIRED, got %v", err)
	}
	te, ok := err.(*errs.Error)
	if !ok || te.Why == "" {
		t.Fatalf("want a teaching error with a why field (FR-802), got %v", err)
	}
}

// TestWhyAnswersAfterTreeRefExpiry: the claim record survives the sweep and
// why answers from it — provenance outlives evidence (AC 4; EC-9).
func TestWhyAnswersAfterTreeRefExpiry(t *testing.T) {
	h, _, C, _ := resumeSetup(t)
	if err := h.repo.Git.DeleteClaimRef(C); err != nil {
		t.Fatal(err)
	}
	w := h.must("why", WhyIn{Target: C})
	if w["record"] != "chain" {
		t.Fatalf("why record %v, want chain: the ledger is the graph, git is a projection", w["record"])
	}
	if w["claim"].(map[string]any)["claim"] != C {
		t.Fatalf("why claim %v, want %s", w["claim"], C)
	}
}

// TestAdoptFromClaimIntentGuards: a resume serves the claim's own intent —
// an explicit mismatched intent is a schema error, and a closed intent
// accepts no new attempts (FR-105).
func TestAdoptFromClaimIntentGuards(t *testing.T) {
	h, I, C, _ := resumeSetup(t)
	other := h.must("intend", IntendIn{Goal: "an unrelated goal", Footprint: []string{"docs/**"}})
	if _, err := h.run("adopt", AdoptIn{FromClaim: C, Intent: other["intent"].(string), Locator: filepath.Join(filepath.Dir(h.dir), "wt-b")}); !errs.Is(err, "E_SCHEMA") {
		t.Fatalf("mismatched intent: want E_SCHEMA, got %v", err)
	}
	// Fulfill the claim's intent through the normal admission path, then the
	// resume is refused.
	wtB := filepath.Join(filepath.Dir(h.dir), "wt-b")
	h.must("adopt", AdoptIn{FromClaim: C, Locator: wtB})
	h.must("verify", VerifyIn{Claims: []string{C}, Wait: true})
	h.must("admit", AdmitIn{Claim: C, Mode: "local"})
	if _, err := h.run("adopt", AdoptIn{FromClaim: C, Intent: I, Locator: filepath.Join(filepath.Dir(h.dir), "wt-c")}); !errs.Is(err, "E_INTENT_CLOSED") {
		t.Fatalf("closed intent: want E_INTENT_CLOSED, got %v", err)
	}
}

// TestAdoptFromClaimHostWithoutMaterialization: a host that cannot provision
// a workspace from a tree fails closed with a named error (fail closed,
// Article VII).
func TestAdoptFromClaimHostWithoutMaterialization(t *testing.T) {
	h, _, C, _ := resumeSetup(t)
	if _, err := h.run("adopt", AdoptIn{FromClaim: C, Host: "codex-cloud", Locator: "wt-c"}); !errs.Is(err, "E_NOT_IMPLEMENTED") {
		t.Fatalf("want E_NOT_IMPLEMENTED for a host without materialization, got %v", err)
	}
}
