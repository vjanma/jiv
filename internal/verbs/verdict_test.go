package verbs

// WS2.3: verdict recording (FR-506) and sibling loss (FR-507).
//
// The verdict record is the admission node itself — the frozen verdict
// contract names the admission id as the verdict's record. The
// re-verification memo (which checks re-ran vs reused, memo_hits) and the
// recorded sibling losses (FR-507's reason, superseded-by-admission) live
// on the admission node's predicate; why explains stale and lost siblings
// from that record, with FR-703 redaction unchanged.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/repo"
)

// warningsContain reports whether any why warning carries the substring.
func warningsContain(out map[string]any, sub string) bool {
	ws, ok := out["warnings"].([]any)
	if !ok {
		return false
	}
	for _, w := range ws {
		if s, ok := w.(string); ok && strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// strList reads a JSON array of strings from a decoded predicate.
func strList(m map[string]any, key string) []string {
	arr, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := []string{}
	for _, x := range arr {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// memoWorld builds the TestRebasedAdmissionMemoDiffDeclaredInputs world: a
// custom policy whose ci check declares its path inputs and whose lint
// check is whole-candidate, with execution counters for both.
func memoWorld(t *testing.T) (*harness, string, string) {
	t.Helper()
	h := newHarness(t)
	os.WriteFile(filepath.Join(h.dir, ".jiv/policy.yaml"), []byte(`name: team
version: 1
signed_by: role:security-owner
tiers:
  - name: standard
    require_check: [{ check: ci, inputs: ["src/parser/**"] }, { check: lint }]
retry: { max_inconclusive: 2 }
`), 0o644)
	if _, _, err := repo.Init(h.dir, repo.InitOptions{SignPolicy: true}); err != nil {
		t.Fatal(err)
	}
	// The durable line carries the custom policy; the attempt's base is
	// this commit, so the landing commit cannot collide with it.
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "policy v1")
	lintCounter := filepath.Join(t.TempDir(), "lint-count")
	lint := "#!/bin/sh\necho x >> " + lintCounter + "\necho lint ok\n"
	if err := os.WriteFile(filepath.Join(h.dir, ".jiv/checks/lint.sh"), []byte(lint), 0o755); err != nil {
		t.Fatal(err)
	}
	ciCounter := ciDouble(t, h.dir,
		`{"status": "completed", "conclusion": "success", "url": "https://ci.example.com/runs/1"}`,
		`{"status": "completed", "conclusion": "success", "url": "https://ci.example.com/runs/2"}`)
	return h, ciCounter, lintCounter
}

// TestVerdictRecordsReverificationMemo (FR-506): the verdict records the
// admission's re-verification memo — which checks re-ran and which reused
// memoized executions (D-22) — on the admission node, so the recorded
// verdict accounts for its evidence without re-deriving it from receipts.
func TestVerdictRecordsReverificationMemo(t *testing.T) {
	h, ciCounter, lintCounter := memoWorld(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-vm")
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return list(open(path))\n"), 0o644)
	C1 := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	h.must("verify", VerifyIn{Claims: []string{C1}})
	// The durable line moves, outside the declared input paths.
	os.WriteFile(filepath.Join(h.dir, "README.md"), []byte("moved\n"), 0o644)
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "someone else landed")
	out := h.must("admit", AdmitIn{Claim: C1})
	C2 := out["claim"].(string)

	adm, err := h.repo.Graph.AdmissionFor(context.Background(), C2)
	if err != nil || adm == nil {
		t.Fatalf("no admission for the superseding claim: %v", err)
	}
	memo, ok := adm.Pred()["memo"].(map[string]any)
	if !ok {
		t.Fatalf("rebased admission records no re-verification memo: %v", adm.Pred())
	}
	reused := strList(memo, "reused")
	reverified := strList(memo, "reverified")
	if len(reused) != 1 || reused[0] != "ci" {
		t.Fatalf("memo reused %v, want [ci] — its declared inputs did not change", reused)
	}
	if len(reverified) != 1 || reverified[0] != "lint" {
		t.Fatalf("memo reverified %v, want [lint] — the candidate tree changed", reverified)
	}
	if hits, ok := memo["memo_hits"].(float64); !ok || hits < 1 {
		t.Fatalf("memo_hits %v, want at least 1", memo["memo_hits"])
	}
	// The recorded memo agrees with what actually executed: the reused
	// check never re-ran; the re-verified one did.
	if n := ciRuns(t, ciCounter); n != 1 {
		t.Fatalf("ci ran %d times, want 1 (the memo says it was reused)", n)
	}
	if n := lintRuns(lintCounter); n != 2 {
		t.Fatalf("lint ran %d times, want 2 (the memo says it re-ran)", n)
	}
}

// TestVerdictMemoAbsentWithoutRebase (FR-506): a straight admission runs
// no re-verification, so the verdict records no memo.
func TestVerdictMemoAbsentWithoutRebase(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-vm2")
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return list(open(path))\n"), 0o644)
	C1 := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	h.must("verify", VerifyIn{Claims: []string{C1}})
	h.must("admit", AdmitIn{Claim: C1})
	adm, err := h.repo.Graph.AdmissionFor(context.Background(), C1)
	if err != nil || adm == nil {
		t.Fatalf("no admission node: %v", err)
	}
	if _, ok := adm.Pred()["memo"]; ok {
		t.Fatalf("straight admission recorded a re-verification memo though no re-verification ran: %v", adm.Pred())
	}
}

// siblingWorld admits CA between two sibling attempts and returns the
// admission node and both claim ids.
func siblingWorld(t *testing.T) (*harness, string, string) {
	t.Helper()
	h := newHarness(t)
	I := h.must("intend", IntendIn{Goal: "two agents", Footprint: []string{"src/parser/**"}})["intent"].(string)
	wa := filepath.Join(filepath.Dir(h.dir), "wt-sl-a")
	wb := filepath.Join(filepath.Dir(h.dir), "wt-sl-b")
	A := h.must("adopt", AdoptIn{Locator: wa, Intent: I, Producer: "agent:claude-code/run-1"})["attempt"].(string)
	B := h.must("adopt", AdoptIn{Locator: wb, Intent: I, Producer: "agent:codex/run-2"})["attempt"].(string)
	os.WriteFile(filepath.Join(wa, "src/parser/reader.py"), []byte("def read(path):\n    return [l for l in open(path)]\n"), 0o644)
	os.WriteFile(filepath.Join(wb, "src/parser/reader.py"), []byte("def read(path):\n    return open(path).readlines()\n"), 0o644)
	CA := h.must("claim", ClaimIn{Attempt: A, Stamp: true, Fulfills: true})["claim"].(string)
	CB := h.must("claim", ClaimIn{Attempt: B, Stamp: true})["claim"].(string)
	h.must("verify", VerifyIn{Claims: []string{CA}})
	if adm := h.must("admit", AdmitIn{Claim: CA}); adm["decision"] != "admit" {
		t.Fatalf("admit: %v", adm)
	}
	return h, CA, CB
}

// TestSiblingLossRecordedWithReason (FR-507): the admission records every
// sibling claim it displaces, with the reason, so the loss is a record —
// not only a derived state. The lost sibling's tree ref keeps its TTL (D-24).
func TestSiblingLossRecordedWithReason(t *testing.T) {
	h, CA, CB := siblingWorld(t)
	adm, err := h.repo.Graph.AdmissionFor(context.Background(), CA)
	if err != nil || adm == nil {
		t.Fatalf("no admission node: %v", err)
	}
	lost, ok := adm.Pred()["lost"].([]any)
	if !ok || len(lost) != 1 {
		t.Fatalf("admission records no sibling loss: %v", adm.Pred())
	}
	entry, ok := lost[0].(map[string]any)
	if !ok {
		t.Fatalf("loss record is not an object: %v", lost[0])
	}
	if entry["claim"] != CB || entry["reason"] != "superseded-by-admission" {
		t.Fatalf("loss record %v, want claim %s lost: superseded-by-admission", entry, CB)
	}
	if _, ok, _ := h.repo.Git.ClaimRef(CB); !ok {
		t.Fatalf("lost sibling's claim ref %s was swept at admission (D-24)", short(CB))
	}
}

// TestWhyExplainsLostSiblingFromRecord (FR-507, FR-701): why explains a
// lost sibling from the recorded loss — as the target and inside the
// admitted claim's answer.
func TestWhyExplainsLostSiblingFromRecord(t *testing.T) {
	h, CA, CB := siblingWorld(t)
	w := h.must("why", WhyIn{Target: CB})
	if cm := w["claim"].(map[string]any); cm["state"] != "lost" {
		t.Fatalf("lost sibling's own why says %v, want lost", cm["state"])
	}
	if !warningsContain(w, "superseded-by-admission") {
		t.Fatalf("why does not explain the loss from the record: %v", w["warnings"])
	}
	w2 := h.must("why", WhyIn{Target: CA})
	sib := w2["siblings"].([]any)[0].(map[string]any)
	if sib["claim"] != CB || sib["state"] != "lost" {
		t.Fatalf("sibling %v, want claim %s lost", sib, CB)
	}
	if !warningsContain(w2, "superseded-by-admission") {
		t.Fatalf("why does not explain the sibling's loss from the record: %v", w2["warnings"])
	}
}

// TestWhyExplainsStaleSibling (FR-504): a visible sibling on a moved base
// is reported stale in the answer, with the explanation.
func TestWhyExplainsStaleSibling(t *testing.T) {
	h := newHarness(t)
	I := h.must("intend", IntendIn{Goal: "two agents", Footprint: []string{"src/parser/**"}})["intent"].(string)
	wa := filepath.Join(filepath.Dir(h.dir), "wt-ss-a")
	wb := filepath.Join(filepath.Dir(h.dir), "wt-ss-b")
	A := h.must("adopt", AdoptIn{Locator: wa, Intent: I, Producer: "agent:claude-code/run-1"})["attempt"].(string)
	B := h.must("adopt", AdoptIn{Locator: wb, Intent: I, Producer: "agent:codex/run-2"})["attempt"].(string)
	os.WriteFile(filepath.Join(wa, "src/parser/reader.py"), []byte("def read(path):\n    return [l for l in open(path)]\n"), 0o644)
	os.WriteFile(filepath.Join(wb, "src/parser/reader.py"), []byte("def read(path):\n    return open(path).readlines()\n"), 0o644)
	CA := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	CB := h.must("claim", ClaimIn{Attempt: B, Stamp: true})["claim"].(string)
	// The durable line moves; no admission yet — both claims are stale.
	os.WriteFile(filepath.Join(h.dir, "README.md"), []byte("moved\n"), 0o644)
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "someone else landed")
	w := h.must("why", WhyIn{Target: CA})
	if cm := w["claim"].(map[string]any); cm["state"] != "stale" {
		t.Fatalf("main claim says %v, want stale (FR-504)", cm["state"])
	}
	sib := w["siblings"].([]any)[0].(map[string]any)
	if sib["claim"] != CB || sib["state"] != "stale" {
		t.Fatalf("sibling %v, want claim %s stale", sib, CB)
	}
	if !warningsContain(w, "stale") {
		t.Fatalf("why does not explain the sibling's staleness: %v", w["warnings"])
	}
}
