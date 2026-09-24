package verbs

// Tests for the T-50 remainder (FR-701..703): per-node authorization of the
// why walk, redacted stubs for nodes the caller may not see, the audit entry
// appended per query, and the FR-702 / force-push edge cases.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/repo"
)

// buildAdmittedChain runs the quickstart's flow through an admitted claim,
// plus a sibling claim from a second producer. It returns the ids the why
// tests walk.
func buildAdmittedChain(t *testing.T) (h *harness, intentID, claim1, admissionID, receiptID, claim2 string) {
	t.Helper()
	h = newHarness(t)
	wtA := filepath.Join(filepath.Dir(h.dir), "wt-a")
	wtB := filepath.Join(filepath.Dir(h.dir), "wt-b")

	intentID = h.must("intend", IntendIn{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})["intent"].(string)
	a1 := h.must("adopt", AdoptIn{Host: "git-worktree", Locator: wtA, Intent: intentID})["attempt"].(string)
	os.WriteFile(filepath.Join(wtA, "src/parser/reader.py"), []byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644)
	claim1 = h.must("claim", ClaimIn{Attempt: a1, Stamp: true, Fulfills: true, Rationale: "stream lines instead of reading the whole file"})["claim"].(string)

	// The sibling producer works from its own worktree before admission
	// (a fulfilled intent admits no new attempts, FR-105).
	a2 := h.must("adopt", AdoptIn{Host: "git-worktree", Locator: wtB, Intent: intentID})["attempt"].(string)
	os.WriteFile(filepath.Join(wtB, "src/parser/reader.py"), []byte("import csv\n\ndef read(path):\n    return list(csv.reader(open(path)))\n"), 0o644)
	claim2 = h.must("claim", ClaimIn{Attempt: a2})["claim"].(string)

	v := h.must("verify", VerifyIn{Claims: []string{claim1}, Wait: true})
	receiptID = v["per_claim"].([]any)[0].(map[string]any)["receipts"].([]any)[0].(map[string]any)["receipt"].(string)
	admissionID = h.must("admit", AdmitIn{Claim: claim1, Mode: "local"})["admission"].(string)
	return h, intentID, claim1, admissionID, receiptID, claim2
}

// whyAs runs why from a fresh repo handle whose principal is caller.
func whyAs(t *testing.T, h *harness, caller, target string) map[string]any {
	t.Helper()
	t.Setenv("JIV_PRINCIPAL", caller)
	r, err := repo.Open(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, _ := json.Marshal(WhyIn{Target: target})
	out, err := Registry().Invoke(&action.Call{Ctx: context.Background(), Env: &Env{Repo: r}}, "why", b)
	if err != nil {
		t.Fatalf("why as %s: %v", caller, err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("why output is not JSON: %s", out)
	}
	return m
}

// isRedactedStub asserts the FR-703 stub shape: exactly {id, redacted: true}.
func isRedactedStub(t *testing.T, v any, wantID string) {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("position is %T, want a redacted stub object", v)
	}
	if len(m) != 2 || m["id"] != wantID || m["redacted"] != true {
		t.Fatalf("position is %v, want exactly {id: %s, redacted: true}", v, wantID)
	}
}

func isSummary(t *testing.T, v any, idKey, wantID string) {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("position is %T, want a summary object", v)
	}
	if m[idKey] != wantID {
		t.Fatalf("summary %s = %v, want %s", idKey, m[idKey], wantID)
	}
	if _, redacted := m["redacted"]; redacted {
		t.Fatalf("summary for %s is redacted, want full content: %v", wantID, m)
	}
}

// TestWhyVisibleToOwningPrincipal pins the pre-redaction behavior: the
// ledger's principal sees the full chain (FR-701).
func TestWhyVisibleToOwningPrincipal(t *testing.T) {
	h, intentID, claim1, admissionID, receiptID, _ := buildAdmittedChain(t)
	out := whyAs(t, h, h.repo.Principal(), claim1)
	if out["record"] != "chain" {
		t.Fatalf("record %v", out["record"])
	}
	isSummary(t, out["claim"], "claim", claim1)
	isSummary(t, out["intent"], "intent", intentID)
	isSummary(t, out["admission"], "admission", admissionID)
	receipts := out["receipts"].([]any)
	if len(receipts) != 1 {
		t.Fatalf("receipts %v", out["receipts"])
	}
	isSummary(t, receipts[0], "receipt", receiptID)
	if out["audit"] == nil {
		t.Fatal("no audit entry (FR-703)")
	}
}

// TestWhyRedactsNodesOutsideTheCaller: a caller outside the ledger's trust
// sees the chain's shape only — every position renders as {id, redacted:
// true} (FR-703).
func TestWhyRedactsNodesOutsideTheCaller(t *testing.T) {
	h, intentID, claim1, admissionID, receiptID, claim2 := buildAdmittedChain(t)
	out := whyAs(t, h, "user:outsider@example.com", claim1)
	if out["record"] != "chain" {
		t.Fatalf("a fully redacted walk still shows the record kind: %v", out)
	}
	isRedactedStub(t, out["claim"], claim1)
	isRedactedStub(t, out["intent"], intentID)
	isRedactedStub(t, out["admission"], admissionID)
	receipts := out["receipts"].([]any)
	if len(receipts) != 1 {
		t.Fatalf("receipts %v", out["receipts"])
	}
	isRedactedStub(t, receipts[0], receiptID)
	siblings := out["siblings"].([]any)
	if len(siblings) != 1 {
		t.Fatalf("siblings %v", out["siblings"])
	}
	isRedactedStub(t, siblings[0], claim2)
	// The chain's shape is preserved: every visited node appears by id.
	chain := strings.Join(toStrings(t, out["chain"]), " ")
	for _, want := range []string{claim1, intentID, admissionID, claim2} {
		if !strings.Contains(chain, want) {
			t.Fatalf("chain lost %s: %v", want, out["chain"])
		}
	}
	if out["audit"] == nil {
		t.Fatal("no audit entry for the redacted query (FR-703)")
	}
}

// TestWhyPerNodeVisibility: an agent caller sees the node it produced (its
// own sibling claim, with its outcome) while the rest of the walk stays
// redacted — redaction is per node, not a blanket denial (FR-703, C-3).
func TestWhyPerNodeVisibility(t *testing.T) {
	h, intentID, claim1, _, _, claim2 := buildAdmittedChain(t)
	out := whyAs(t, h, "agent:git-worktree/wt-b", claim1)
	isRedactedStub(t, out["claim"], claim1)
	isRedactedStub(t, out["intent"], intentID)
	siblings := out["siblings"].([]any)
	if len(siblings) != 1 {
		t.Fatalf("siblings %v", out["siblings"])
	}
	// The caller's own claim is visible with its state (lost: the sibling
	// was admitted, FR-507).
	isSummary(t, siblings[0], "claim", claim2)
	if siblings[0].(map[string]any)["state"] != "lost" {
		t.Fatalf("sibling state %v", siblings[0])
	}
}

// TestWhyNoTrailerRecordNone covers FR-702 for a commit target (a plain
// commit carries no Jiv-Claim trailer).
func TestWhyNoTrailerRecordNone(t *testing.T) {
	h, _, _, _, _, _ := buildAdmittedChain(t)
	plain := git(t, h.dir, "rev-parse", "main~1")
	out := whyAs(t, h, h.repo.Principal(), plain)
	if out["record"] != "none" || !strings.Contains(out["why"].(string), "no Jiv-Claim trailer") {
		t.Fatalf("%v", out)
	}
	if out["claim"] != nil || out["admission"] != nil {
		t.Fatalf("no provenance may be inferred from commit metadata: %v", out)
	}
	if out["audit"] == nil {
		t.Fatal("no audit entry (FR-703)")
	}
}

// TestWhyForcePushedAdmissionNotReachable: after the durable line is
// rewritten past an admission's produced commit, why reports the admission
// node with commit_reachable_from_durable_line false and a warning; the
// ledger record stands.
func TestWhyForcePushedAdmissionNotReachable(t *testing.T) {
	h, _, claim1, _, _, _ := buildAdmittedChain(t)
	// Force-push: move main back to its parent so the admitted commit is
	// no longer on the durable line.
	head := git(t, h.dir, "rev-parse", "main")
	git(t, h.dir, "update-ref", "refs/heads/main", head+"^")
	out := whyAs(t, h, h.repo.Principal(), claim1)
	adm, ok := out["admission"].(map[string]any)
	if !ok {
		t.Fatalf("admission %v", out["admission"])
	}
	if reach, present := adm["commit_reachable_from_durable_line"]; !present || reach != false {
		t.Fatalf("commit_reachable_from_durable_line = %v, want false", reach)
	}
	sawWarning := false
	for _, w := range toStrings(t, out["warnings"]) {
		if strings.Contains(w, "not reachable from the durable line") {
			sawWarning = true
		}
	}
	if !sawWarning {
		t.Fatalf("warnings %v", out["warnings"])
	}
}

func toStrings(t *testing.T, v any) []string {
	t.Helper()
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := []string{}
	for _, x := range raw {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}
