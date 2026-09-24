package verbs

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
)

// twoVerifiedSiblings builds the US-4 scenario: one intent, two attempts from
// different producers, both claimed (one with a rationale) and both carried
// through verify so receipts exist to align. It returns the claim ids.
func twoVerifiedSiblings(t *testing.T, h *harness) (string, string) {
	t.Helper()
	I := h.must("intend", IntendIn{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})["intent"].(string)
	wa := filepath.Join(filepath.Dir(h.dir), "wt-cmp-a")
	wb := filepath.Join(filepath.Dir(h.dir), "wt-cmp-b")
	A := h.must("adopt", AdoptIn{Locator: wa, Intent: I, Producer: "agent:claude-code/run-1"})["attempt"].(string)
	B := h.must("adopt", AdoptIn{Locator: wb, Intent: I, Producer: "agent:codex/run-2"})["attempt"].(string)
	os.WriteFile(filepath.Join(wa, "src/parser/reader.py"),
		[]byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644)
	os.WriteFile(filepath.Join(wb, "src/parser/reader.py"),
		[]byte("def read(path):\n    return open(path).readlines()\n"), 0o644)
	CA := h.must("claim", ClaimIn{Attempt: A, Rationale: "stream lines instead of reading the whole file"})["claim"].(string)
	CB := h.must("claim", ClaimIn{Attempt: B})["claim"].(string)
	for _, c := range []string{CA, CB} {
		h.must("verify", VerifyIn{Claims: []string{c}})
	}
	return CA, CB
}

// TestCompareSiblings is the FR-704 core: per-claim changed paths, line-level
// entities, receipt states aligned by check id, cost where reported, and
// rationale labelled assertion (US-4).
func TestCompareSiblings(t *testing.T) {
	h := newHarness(t)
	CA, CB := twoVerifiedSiblings(t, h)

	out := h.must("compare", CompareIn{Claims: []string{CA, CB}})
	per, ok := out["per_claim"].([]any)
	if !ok || len(per) != 2 {
		t.Fatalf("per_claim: %v", out["per_claim"])
	}

	a, ok := per[0].(map[string]any)
	if !ok || a["claim"] != CA {
		t.Fatalf("per_claim[0] must name its claim in input order: %v", per[0])
	}
	b, ok := per[1].(map[string]any)
	if !ok || b["claim"] != CB {
		t.Fatalf("per_claim[1] must name its claim in input order: %v", per[1])
	}

	for i, e := range []map[string]any{a, b} {
		if got := e["paths"].([]any); len(got) != 1 || got[0] != "src/parser/reader.py" {
			t.Fatalf("per_claim[%d].paths = %v, want the changed path from the live tree diff", i, e["paths"])
		}
		ents := e["entities"].([]any)
		if len(ents) == 0 {
			t.Fatalf("per_claim[%d].entities empty: %v", i, e)
		}
		ent := ents[0].(map[string]any)
		if ent["path"] != "src/parser/reader.py" {
			t.Fatalf("per_claim[%d] entity path = %v", i, ent["path"])
		}
		if ent["start"].(float64) < 1 || ent["end"].(float64) < ent["start"].(float64) {
			t.Fatalf("per_claim[%d] entity line range = %v (line-level baseline, FR-704)", i, ent)
		}
		// Line-level is the baseline: no language adapter exists in this build.
		if e["entities_empty_because"] != nil {
			t.Fatalf("per_claim[%d].entities_empty_because set on a non-empty result: %v", i, e)
		}
		// Receipt states aligned by check id, with the FR-408 status overlay.
		byCheck := e["receipts_by_check"].(map[string]any)
		if byCheck["ci"] != "pass" {
			t.Fatalf("per_claim[%d].receipts_by_check = %v, want ci: pass", i, byCheck)
		}
		// Cost where reported: default@0 declares ci at tier_cost 2.
		if e["cost"].(float64) != 2 {
			t.Fatalf("per_claim[%d].cost = %v, want the reported tier cost 2", i, e["cost"])
		}
		if e["state"] != "recorded" {
			t.Fatalf("per_claim[%d].state = %v, want the ledger state", i, e["state"])
		}
	}

	// Rationale is the producer's own, labelled assertion (C-4).
	ra := a["rationale"].([]any)
	if len(ra) != 1 {
		t.Fatalf("claim a rationale: %v", ra)
	}
	r0 := ra[0].(map[string]any)
	if r0["kind"] != "assertion" || r0["source"] != "producer-supplied" {
		t.Fatalf("rationale must carry the assertion label and its source: %v", r0)
	}
	if blob, ok := r0["blob"].(map[string]any); !ok || blob["kind"] == "" || blob["value"] == "" {
		t.Fatalf("rationale blob must be a digest pointer: %v", r0["blob"])
	}
	// No rationale is annotated, never silent (FR-802).
	if rb := b["rationale"].([]any); len(rb) != 0 || b["rationale_empty_because"] == nil {
		t.Fatalf("claim b rationale must be empty and say why: %v / %v", rb, b["rationale_empty_because"])
	}
}

// TestCompareEntityFlagFallsBackToLines: entity: true requests entity-level
// diffs where a language adapter exists; none exists in this build, so the
// output says so and serves the line-level baseline instead of pretending.
func TestCompareEntityFlagFallsBackToLines(t *testing.T) {
	h := newHarness(t)
	CA, CB := twoVerifiedSiblings(t, h)
	out := h.must("compare", CompareIn{Claims: []string{CA, CB}, Entity: true})
	per := out["per_claim"].([]any)
	for i, e := range per {
		ent := e.(map[string]any)
		if len(ent["entities"].([]any)) == 0 {
			t.Fatalf("per_claim[%d].entities empty under --entity", i)
		}
		if ent["entities_note"] == nil || !strings.Contains(ent["entities_note"].(string), "language adapter") {
			t.Fatalf("per_claim[%d] must state the fallback when --entity is requested and no adapter exists: %v", i, ent["entities_note"])
		}
	}
}

// TestCompareWithoutReceipts: compare is read-only over the ledger; a claim
// no one verified aligns to no checks and must say why (FR-802), and its
// cost is omitted because nothing reported one.
func TestCompareWithoutReceipts(t *testing.T) {
	h := newHarness(t)
	I := h.must("intend", IntendIn{Goal: "no receipts yet", Footprint: []string{"src/**"}})["intent"].(string)
	wa := filepath.Join(filepath.Dir(h.dir), "wt-nr")
	wb := filepath.Join(filepath.Dir(h.dir), "wt-nr2")
	A := h.must("adopt", AdoptIn{Locator: wa, Intent: I})["attempt"].(string)
	B := h.must("adopt", AdoptIn{Locator: wb, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wa, "src/parser/reader.py"), []byte("def read(path):\n    return 'a'\n"), 0o644)
	os.WriteFile(filepath.Join(wb, "src/parser/reader.py"), []byte("def read(path):\n    return 'b'\n"), 0o644)
	CA := h.must("claim", ClaimIn{Attempt: A})["claim"].(string)
	CB := h.must("claim", ClaimIn{Attempt: B})["claim"].(string)

	out := h.must("compare", CompareIn{Claims: []string{CA, CB}})
	per := out["per_claim"].([]any)
	for i, e := range per {
		ent := e.(map[string]any)
		if rc := ent["receipts_by_check"].(map[string]any); len(rc) != 0 {
			t.Fatalf("per_claim[%d].receipts_by_check = %v, want empty", i, rc)
		}
		if ent["receipts_by_check_empty_because"] == nil {
			t.Fatalf("per_claim[%d] must state why no receipts align (FR-802)", i)
		}
		if _, reported := ent["cost"]; reported {
			t.Fatalf("per_claim[%d].cost must be omitted when no receipt reports one", i)
		}
	}
}

// TestCompareRequiresTwoClaims: FR-704 gates compare on two or more claims.
func TestCompareRequiresTwoClaims(t *testing.T) {
	h := newHarness(t)
	I := h.must("intend", IntendIn{Goal: "one claim only", Footprint: []string{"src/**"}})["intent"].(string)
	wa := filepath.Join(filepath.Dir(h.dir), "wt-one")
	A := h.must("adopt", AdoptIn{Locator: wa, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wa, "src/parser/reader.py"), []byte("def read(path):\n    return 1\n"), 0o644)
	C := h.must("claim", ClaimIn{Attempt: A})["claim"].(string)

	if _, err := h.run("compare", CompareIn{Claims: []string{C}}); !errs.Is(err, "E_SCHEMA") {
		t.Fatalf("one claim: want E_SCHEMA, got %v", err)
	}
	if _, err := h.run("compare", CompareIn{}); !errs.Is(err, "E_SCHEMA") {
		t.Fatalf("no claims: want E_SCHEMA, got %v", err)
	}
	if _, err := h.run("compare", CompareIn{Claims: []string{C, "sha256:" + strings.Repeat("ab", 32)}}); !errs.Is(err, "E_NOT_FOUND") {
		t.Fatalf("unknown claim: want E_NOT_FOUND, got %v", err)
	}
}

// TestCompareBudgetSteers: FR-803 — compare output fits the caller's budget,
// truncating with a steering message that names what was omitted.
func TestCompareBudgetSteers(t *testing.T) {
	h := newHarness(t)
	CA, CB := twoVerifiedSiblings(t, h)
	b, _ := json.Marshal(CompareIn{Claims: []string{CA, CB}})
	out, err := Registry().Invoke(&action.Call{Ctx: context.Background(), Env: &Env{Repo: h.repo}, Budget: 100}, "compare", b)
	if err != nil {
		t.Fatal(err)
	}
	if got := action.EstimateTokens(out); got > 100 {
		t.Fatalf("output is %d tokens, budget 100", got)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m["_steering"] == nil {
		t.Fatalf("truncated output carries no _steering: %s", out)
	}
}

// TestCompareTreeExpired: the spec's edge case — a claim whose tree the
// content store no longer has makes compare fail with E_TREE_EXPIRED; it
// never degrades to a partial comparison (fail closed, Article VII).
func TestCompareTreeExpired(t *testing.T) {
	h := newHarness(t)
	I := h.must("intend", IntendIn{Goal: "swept tree", Footprint: []string{"src/**"}})["intent"].(string)
	wa := filepath.Join(filepath.Dir(h.dir), "wt-exp-a")
	wb := filepath.Join(filepath.Dir(h.dir), "wt-exp-b")
	A := h.must("adopt", AdoptIn{Locator: wa, Intent: I})["attempt"].(string)
	B := h.must("adopt", AdoptIn{Locator: wb, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wa, "src/parser/reader.py"), []byte("def read(path):\n    return 'a'\n"), 0o644)
	os.WriteFile(filepath.Join(wb, "src/parser/reader.py"), []byte("def read(path):\n    return 'b'\n"), 0o644)
	CA := h.must("claim", ClaimIn{Attempt: A})["claim"].(string)
	CB := h.must("claim", ClaimIn{Attempt: B})["claim"].(string)

	// Control: the tree is in the store before the sweep.
	if out := h.must("compare", CompareIn{Claims: []string{CA, CB}}); len(out["per_claim"].([]any)) != 2 {
		t.Fatalf("pre-sweep compare: %v", out)
	}

	// Sweep claim A's ref and prune the now-unreachable tree object. No
	// new claim may reference the tree again, or gc would keep it alive.
	if err := h.repo.Git.DeleteClaimRef(CA); err != nil {
		t.Fatal(err)
	}
	git(t, wa, "reflog", "expire", "--expire=now", "--all")
	cmd := exec.Command("git", "-c", "gc.reflogExpire=now", "-c", "gc.rerereResolved=now", "gc", "--prune=now", "--quiet")
	cmd.Dir = wa
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gc: %v\n%s", err, out)
	}
	if _, ok, _ := h.repo.Git.ClaimRef(CA); ok {
		t.Fatal("claim ref survived deletion")
	}

	_, err := h.run("compare", CompareIn{Claims: []string{CA, CB}})
	if !errs.Is(err, "E_TREE_EXPIRED") {
		t.Fatalf("want E_TREE_EXPIRED, got %v", err)
	}
	// why still answers from the record (spec edge case pairing).
	if w := h.must("why", WhyIn{Target: CA}); w["record"] != "chain" {
		t.Fatalf("why after expiry: %v", w)
	}
}
