package verbs

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/repo"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// sampleRepo builds the quickstart's partner repository: a python-ish
// parser, a ci check script, one commit on main.
func sampleRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(filepath.Join(dir, "src/parser"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/parser/reader.py"), []byte("def read(path):\n    return open(path).read().splitlines()\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "src/parser/test_reader.py"), []byte("from reader import read\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"), []byte("#!/bin/sh\nset -e\ngrep -q 'def read' src/parser/reader.py\nif grep -q 'TODO' src/parser/reader.py; then echo 'TODO left in reader'; exit 1; fi\necho ci ok\n"), 0o755)
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

type harness struct {
	t    *testing.T
	dir  string
	repo *repo.Repo
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := sampleRepo(t)
	t.Setenv("JIV_PRINCIPAL", "user:vj@example.com")
	r, _, err := repo.Init(dir, repo.InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return &harness{t: t, dir: dir, repo: r}
}

func (h *harness) run(verb string, input any) (map[string]any, error) {
	h.t.Helper()
	b, _ := json.Marshal(input)
	out, err := Registry().Invoke(&action.Call{Ctx: context.Background(), Env: &Env{Repo: h.repo}}, verb, b)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		h.t.Fatalf("%s output is not JSON: %s", verb, out)
	}
	return m, nil
}

func (h *harness) must(verb string, input any) map[string]any {
	h.t.Helper()
	m, err := h.run(verb, input)
	if err != nil {
		h.t.Fatalf("%s: %v", verb, err)
	}
	return m
}

// TestQuickstart runs the spec's validation scenario end to end (Contracts section).
func TestQuickstart(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-a")

	intent := h.must("intend", IntendIn{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})
	I := intent["intent"].(string)
	adv := intent["advice"].(map[string]any)
	if adv["tier"] != "standard" || adv["overlapping_empty_because"] == nil {
		t.Fatalf("advice: %v", adv)
	}

	attempt := h.must("adopt", AdoptIn{Host: "git-worktree", Locator: wt, Intent: I})
	A := attempt["attempt"].(string)
	if attempt["coverage"] != "tree-only" {
		t.Fatalf("coverage %v", attempt["coverage"])
	}

	// Empty claim is rejected before anything changes.
	if _, err := h.run("claim", ClaimIn{Attempt: A}); !errs.Is(err, "E_EMPTY_CLAIM") {
		t.Fatalf("empty claim: %v", err)
	}

	// The agent edits in the worktree.
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644)

	claim := h.must("claim", ClaimIn{Attempt: A, Stamp: true, Fulfills: true, Rationale: "stream lines instead of reading the whole file"})
	C := claim["claim"].(string)
	if claim["trailer"] != "Jiv-Claim: "+C || claim["commit"] == nil {
		t.Fatalf("stamp: %v", claim)
	}
	if !strings.HasPrefix(claim["tree_ref"].(string), "refs/jiv/claims/") {
		t.Fatal(claim["tree_ref"])
	}
	if msg := git(t, wt, "log", "-1", "--format=%B"); !strings.Contains(msg, "Jiv-Claim: "+C) {
		t.Fatalf("commit lacks trailer: %s", msg)
	}

	// Self-verification is impossible through the verbs (verifier:shell/ci != producer).
	verify := h.must("verify", VerifyIn{Claims: []string{C}, Wait: true})
	per := verify["per_claim"].([]any)[0].(map[string]any)
	receipts := per["receipts"].([]any)
	if len(receipts) != 1 || receipts[0].(map[string]any)["final_state"] != "pass" {
		t.Fatalf("receipts: %v", receipts)
	}
	if !strings.HasPrefix(per["state"].(string), "verified under policy default@0") {
		t.Fatalf("state %v", per["state"])
	}
	// Memoization: a second verify reuses the receipt without re-running.
	verify2 := h.must("verify", VerifyIn{Claims: []string{C}})
	per2 := verify2["per_claim"].([]any)[0].(map[string]any)
	if per2["memo_hits"].(float64) != 1 {
		t.Fatalf("memo_hits %v", per2["memo_hits"])
	}

	admit := h.must("admit", AdmitIn{Claim: C, Mode: "local"})
	if admit["decision"] != "admit" || !strings.HasPrefix(admit["text"].(string), "admitted under policy default@0") {
		t.Fatalf("admit: %v", admit)
	}
	if admit["produced"] == nil {
		t.Fatalf("no produced commit: %v", admit)
	}
	if admit["intent"].(map[string]any)["state"] != "fulfilled" {
		t.Fatalf("intent not fulfilled: %v", admit["intent"])
	}
	if head := git(t, h.dir, "rev-parse", "HEAD"); head != admit["produced"].(map[string]any)["commit"].(map[string]any)["value"] {
		t.Fatal("main was not fast-forwarded to the stamped commit")
	}
	if b, _ := os.ReadFile(filepath.Join(h.dir, "src/parser/reader.py")); !strings.Contains(string(b), "yield") {
		t.Fatal("main worktree does not carry the admitted change")
	}

	why := h.must("why", WhyIn{Target: "src/parser/reader.py:1"})
	if why["record"] != "chain" || why["claim"].(map[string]any)["claim"] != C {
		t.Fatalf("why: %v", why)
	}
	if why["admission"] == nil || why["intent"].(map[string]any)["intent"] != I {
		t.Fatalf("why chain incomplete: %v", why)
	}
	if why["audit"] == nil {
		t.Fatal("no audit entry (FR-703)")
	}
	// A second admission is refused (G-4); a claim against the fulfilled intent is refused (FR-105).
	if _, err := h.run("admit", AdmitIn{Claim: C}); !errs.Is(err, "E_DUPLICATE_ADMISSION") {
		t.Fatalf("duplicate admission: %v", err)
	}
	if _, err := h.run("adopt", AdoptIn{Host: "git-worktree", Locator: wt, Intent: I}); !errs.Is(err, "E_INTENT_CLOSED") {
		t.Fatalf("closed intent: %v", err)
	}
	if err := h.repo.Ledger.Verify(context.Background()); err != nil {
		t.Fatal(err)
	}
	// compare is real now: one claim is not a comparison (FR-704).
	if _, err := h.run("compare", CompareIn{Claims: []string{C}}); !errs.Is(err, "E_SCHEMA") {
		t.Fatalf("compare: %v", err)
	}
	// Stubs teach.
	if _, err := h.run("revoke", RevokeIn{Claim: C}); !errs.Is(err, "E_NOT_IMPLEMENTED") {
		t.Fatalf("revoke: %v", err)
	}
}

func TestWhyNoRecordForPlainCommit(t *testing.T) {
	h := newHarness(t)
	why := h.must("why", WhyIn{Target: "src/parser/reader.py:1"})
	if why["record"] != "none" || !strings.Contains(why["why"].(string), "no Jiv-Claim trailer") {
		t.Fatalf("%v", why)
	}
}

func TestDeniedWhenCheckFails(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-b")
	I := h.must("intend", IntendIn{Goal: "break the parser", Footprint: []string{"src/parser/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    # TODO\n    return []\n"), 0o644)
	C := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	v := h.must("verify", VerifyIn{Claims: []string{C}})
	per := v["per_claim"].([]any)[0].(map[string]any)
	if per["receipts"].([]any)[0].(map[string]any)["final_state"] != "check-failure" {
		t.Fatalf("%v", per)
	}
	adm := h.must("admit", AdmitIn{Claim: C})
	if adm["decision"] != "deny" || !strings.HasPrefix(adm["text"].(string), "denied under policy default@0") {
		t.Fatalf("%v", adm)
	}
	if git(t, h.dir, "log", "--oneline") != git(t, h.dir, "log", "--oneline", "-1") {
		t.Fatal("durable line moved on a denial")
	}
	// Permanent failure is not retried: a second verify reuses it (FR-405).
	v2 := h.must("verify", VerifyIn{Claims: []string{C}})
	if v2["per_claim"].([]any)[0].(map[string]any)["memo_hits"].(float64) != 1 {
		t.Fatal("check-failure was re-run")
	}
}

// TestRebasedAdmissionSupersedesAndReruns (FR-504, decided C-5): when the
// durable line moves, admit does not fail — the claim is marked stale, the
// attempt is rebased onto the current base, a superseding claim is recorded,
// and the required check re-runs because its whole-tree default inputs
// changed. The old claim reports superseded afterwards.
func TestRebasedAdmissionSupersedesAndReruns(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-r")
	counter := ciDouble(t, h.dir,
		`{"status": "completed", "conclusion": "success", "url": "https://ci.example.com/runs/1"}`,
		`{"status": "completed", "conclusion": "success", "url": "https://ci.example.com/runs/2"}`)
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return list(open(path))\n"), 0o644)
	C1 := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	h.must("verify", VerifyIn{Claims: []string{C1}})
	if n := ciRuns(t, counter); n != 1 {
		t.Fatalf("first verify ran CI %d times, want 1", n)
	}
	// The durable line moves underneath: the claim is marked stale (FR-504).
	os.WriteFile(filepath.Join(h.dir, "README.md"), []byte("moved\n"), 0o644)
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "someone else landed")
	if why := h.must("why", WhyIn{Target: C1}); why["claim"].(map[string]any)["state"] != "stale" {
		t.Fatalf("moved base not marked stale in why: %v", why["claim"])
	}
	// Admit rebases: the superseding claim is admitted in the same run.
	out := h.must("admit", AdmitIn{Claim: C1})
	C2 := out["claim"].(string)
	if C2 == "" || C2 == C1 {
		t.Fatalf("admit did not produce a superseding claim: %v", out)
	}
	if out["decision"] != "admit" || out["produced"] == nil {
		t.Fatalf("superseding claim not admitted with a produced commit: %v", out)
	}
	if n := ciRuns(t, counter); n != 2 {
		t.Fatalf("whole-tree default check ran %d times after rebase, want 2 (inputs changed)", n)
	}
	n2, err := h.repo.Graph.Get(context.Background(), C2)
	if err != nil {
		t.Fatal(err)
	}
	if str(n2.Pred()["supersedes"]) != C1 {
		t.Fatalf("superseding claim %s does not supersede %s", C2, C1)
	}
	if why := h.must("why", WhyIn{Target: C1}); why["claim"].(map[string]any)["state"] != "superseded" {
		t.Fatalf("old claim state %v, want superseded", why["claim"].(map[string]any)["state"])
	}
}

// TestRebasedAdmissionMemoDiffDeclaredInputs (FR-402 with declared inputs):
// the check declared over src/parser/** keeps its memo key across the rebase
// (the rebase changed only README), so its receipt is reused per D-22 — fresh
// receipt node, copied executions, same memo key — while the whole-tree
// default check re-runs. Only changed inputs re-run.
func TestRebasedAdmissionMemoDiffDeclaredInputs(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-rm")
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
	lintCounter := filepath.Join(t.TempDir(), "count")
	lint := "#!/bin/sh\necho x >> " + lintCounter + "\necho lint ok\n"
	if err := os.WriteFile(filepath.Join(h.dir, ".jiv/checks/lint.sh"), []byte(lint), 0o755); err != nil {
		t.Fatal(err)
	}
	ciCounter := ciDouble(t, h.dir,
		`{"status": "completed", "conclusion": "success", "url": "https://ci.example.com/runs/1"}`,
		`{"status": "completed", "conclusion": "success", "url": "https://ci.example.com/runs/2"}`)
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return list(open(path))\n"), 0o644)
	C1 := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	v1 := h.must("verify", VerifyIn{Claims: []string{C1}})
	if n := ciRuns(t, ciCounter); n != 1 {
		t.Fatalf("ci ran %d times on first verify, want 1", n)
	}
	if n := lintRuns(lintCounter); n != 1 {
		t.Fatalf("lint ran %d times on first verify, want 1", n)
	}
	// The declared check's receipt carries per-path inputs, not the whole candidate.
	rc1 := receiptNodeByID(t, h, firstReceiptOf(t, v1))
	inputs := rc1.Pred()["check"].(map[string]any)["inputs"].([]any)
	found := false
	for _, in := range inputs {
		if in.(map[string]any)["name"] == "src/parser/**" {
			found = true
		}
	}
	if !found {
		t.Fatalf("declared check's inputs not per-path: %v", inputs)
	}
	// The durable line moves, outside the declared input paths. The custom
	// policy itself was committed before adopt, so the landing commit does
	// not collide with the attempt's change.
	os.WriteFile(filepath.Join(h.dir, "README.md"), []byte("moved\n"), 0o644)
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "someone else landed")
	out := h.must("admit", AdmitIn{Claim: C1})
	C2 := out["claim"].(string)
	if C2 == "" || C2 == C1 {
		t.Fatalf("admit did not produce a superseding claim: %v", out)
	}
	// Subset re-run: the declared check was reused (no re-execution), the
	// whole-tree default check re-ran.
	if n := ciRuns(t, ciCounter); n != 1 {
		t.Fatalf("declared check re-ran after rebase (%d runs), want 1: its inputs did not change", n)
	}
	if n := lintRuns(lintCounter); n != 2 {
		t.Fatalf("whole-tree check ran %d times, want 2: the candidate tree changed", n)
	}
	// D-22 reuse: a fresh receipt node for the superseding claim with the same
	// memo key and the memoized executions copied in.
	rc2 := firstReceiptOfClaim(t, h, C2, "ci")
	if rc2.Pred()["memo_key"] != rc1.Pred()["memo_key"] {
		t.Fatalf("reused receipt memo keys differ across an unchanged input set")
	}
	if got, want := receiptExecIDs(t, h, rc2.ID), receiptExecIDs(t, h, rc1.ID); !equalStrings(got, want) {
		t.Fatalf("reused receipt executions %v, want memoized %v", got, want)
	}
	// memo_hits counted (FR-402/D-22): re-verifying the admitted claim reports reuse.
	v2 := h.must("verify", VerifyIn{Claims: []string{C2}})
	per := v2["per_claim"].([]any)[0].(map[string]any)
	if per["memo_hits"].(float64) < 1 {
		t.Fatalf("memo_hits not counted on reuse: %v", per)
	}
}

// TestRebasedAdmissionPolicyEditHighestTier (FR-502 through a rebase): the
// claim edits .jiv/policy.yaml and the base moves. The rebased superseding
// claim is classified by the policy version current before it — the prior
// version governs (the candidate's own edit never does) — into the highest
// tier.
func TestRebasedAdmissionPolicyEditHighestTier(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-rp")
	os.WriteFile(filepath.Join(h.dir, ".jiv/policy.yaml"), []byte(`name: team
version: 1
signed_by: role:security-owner
tiers:
  - name: standard
    classify: { max_lines: 1 }
    require_check: [{ check: ci }]
  - name: strict
    require_check: [{ check: ci }, { check: lint }]
retry: { max_inconclusive: 2 }
`), 0o644)
	if _, _, err := repo.Init(h.dir, repo.InitOptions{SignPolicy: true}); err != nil {
		t.Fatal(err)
	}
	// The durable line carries policy v1; the attempt's base is this
	// commit, so the landing commit cannot collide with the attempt's
	// policy edit.
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "policy v1")
	lint := "#!/bin/sh\necho lint ok\n"
	if err := os.WriteFile(filepath.Join(h.dir, ".jiv/checks/lint.sh"), []byte(lint), 0o755); err != nil {
		t.Fatal(err)
	}
	docs := []string{
		`{"status": "completed", "conclusion": "success"}`, `{"status": "completed", "conclusion": "success"}`,
		`{"status": "completed", "conclusion": "success"}`, `{"status": "completed", "conclusion": "success"}`,
	}
	ciDouble(t, h.dir, docs...)
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	// The agent edits the policy (a self-lowering v2) and the parser.
	os.WriteFile(filepath.Join(wt, ".jiv/policy.yaml"), []byte("name: team\nversion: 2\nsigned_by: role:security-owner\ntiers:\n  - name: weak\n    require_check: []\n"), 0o644)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return list(open(path))\n"), 0o644)
	C1 := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	cv := h.must("verify", VerifyIn{Claims: []string{C1}})["per_claim"].([]any)[0].(map[string]any)
	if cv["tier"] != "strict" {
		t.Fatalf("policy-edit claim classified %v, want the highest tier strict", cv["tier"])
	}
	os.WriteFile(filepath.Join(h.dir, "README.md"), []byte("moved\n"), 0o644)
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "someone else landed")
	out := h.must("admit", AdmitIn{Claim: C1})
	pol := out["policy"].(map[string]any)
	if pol["tier"] != "strict" {
		t.Fatalf("rebased admission tier %v, want strict (FR-502: policy edits are the highest tier)", pol)
	}
	if pol["version"].(float64) != 1 {
		t.Fatalf("admission governed by policy version %v, want the prior version 1", pol["version"])
	}
}

// TestRebasedAdmissionConflictFailsClosed: when the rebase cannot replay the
// attempt's change, admit fails with a named error, the durable line stays,
// and the claim remains stale — never superseded, never admitted.
func TestRebasedAdmissionConflictFailsClosed(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-rc")
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return list(open(path))\n"), 0o644)
	C1 := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	h.must("verify", VerifyIn{Claims: []string{C1}})
	// The durable line rewrites the same file: the replay cannot merge.
	os.WriteFile(filepath.Join(h.dir, "src/parser/reader.py"), []byte("def read(path):\n    return path\n"), 0o644)
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "conflicting landing")
	main := git(t, h.dir, "rev-parse", "HEAD")
	if _, err := h.run("admit", AdmitIn{Claim: C1}); !errs.Is(err, "E_STALE") {
		t.Fatalf("conflicted rebase admitted: %v", err)
	}
	if got := git(t, h.dir, "rev-parse", "HEAD"); got != main {
		t.Fatalf("durable line moved on a failed rebase: %s", got)
	}
	if why := h.must("why", WhyIn{Target: C1}); why["claim"].(map[string]any)["state"] != "stale" {
		t.Fatalf("failed rebase must leave the claim stale, got %v", why["claim"].(map[string]any)["state"])
	}
}

// TestRebasedAdmissionDirtyWorkspaceFailsClosed: an attempt workspace with
// uncommitted changes cannot be rebased; admit refuses with a named error.
func TestRebasedAdmissionDirtyWorkspaceFailsClosed(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-rd")
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return list(open(path))\n"), 0o644)
	C1 := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	h.must("verify", VerifyIn{Claims: []string{C1}})
	os.WriteFile(filepath.Join(h.dir, "README.md"), []byte("moved\n"), 0o644)
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "someone else landed")
	os.WriteFile(filepath.Join(wt, "src/parser/test_reader.py"), []byte("from reader import read  # uncommitted\n"), 0o644)
	if _, err := h.run("admit", AdmitIn{Claim: C1}); !errs.Is(err, "E_STALE") {
		t.Fatalf("dirty workspace rebased: %v", err)
	}
}

// firstReceiptOf returns the receipt id of the first receipt in a verify output.
func firstReceiptOf(t *testing.T, out map[string]any) string {
	t.Helper()
	per := out["per_claim"].([]any)[0].(map[string]any)
	rcs := per["receipts"].([]any)
	if len(rcs) == 0 {
		t.Fatalf("no receipts: %v", per)
	}
	return rcs[0].(map[string]any)["receipt"].(string)
}

func receiptNodeByID(t *testing.T, h *harness, id string) *graph.Node {
	t.Helper()
	n, err := h.repo.Graph.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// firstReceiptOfClaim returns the ledger receipt node of a check that attests
// a claim, via the claim's receipts.
func firstReceiptOfClaim(t *testing.T, h *harness, claimID, check string) *graph.Node {
	t.Helper()
	rcs, err := h.repo.Graph.ReceiptsFor(context.Background(), claimID)
	if err != nil {
		t.Fatal(err)
	}
	for _, rc := range rcs {
		if str(rc.Pred()["check"].(map[string]any)["id"]) == check {
			return rc
		}
	}
	t.Fatalf("no %s receipt for %s", check, claimID)
	return nil
}

func lintRuns(counter string) int {
	b, err := os.ReadFile(counter)
	if err != nil {
		return 0
	}
	s := strings.TrimSpace(string(b))
	if s == "" {
		return 0
	}
	return len(strings.Split(s, "\n"))
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSiblingsAndLostState(t *testing.T) {
	h := newHarness(t)
	I := h.must("intend", IntendIn{Goal: "two agents", Footprint: []string{"src/parser/**"}})["intent"].(string)
	wa := filepath.Join(filepath.Dir(h.dir), "wt-x")
	wb := filepath.Join(filepath.Dir(h.dir), "wt-y")
	A := h.must("adopt", AdoptIn{Locator: wa, Intent: I, Producer: "agent:claude-code/run-1"})["attempt"].(string)
	B := h.must("adopt", AdoptIn{Locator: wb, Intent: I, Producer: "agent:codex/run-2"})["attempt"].(string)
	os.WriteFile(filepath.Join(wa, "src/parser/reader.py"), []byte("def read(path):\n    return [l for l in open(path)]\n"), 0o644)
	os.WriteFile(filepath.Join(wb, "src/parser/reader.py"), []byte("def read(path):\n    return open(path).readlines()\n"), 0o644)
	CA := h.must("claim", ClaimIn{Attempt: A, Stamp: true, Fulfills: true})["claim"].(string)
	cb := h.must("claim", ClaimIn{Attempt: B, Stamp: true})
	CB := cb["claim"].(string)
	if sibs := cb["siblings"].([]any); len(sibs) != 1 || sibs[0] != CA {
		t.Fatalf("siblings %v", sibs)
	}
	// Advice for a new overlapping intent names the open one with both producers.
	adv := h.must("intend", IntendIn{Goal: "third", Footprint: []string{"src/parser/reader.py"}})["advice"].(map[string]any)
	ov := adv["overlapping"].([]any)
	if len(ov) != 1 || len(ov[0].(map[string]any)["producers"].([]any)) != 2 {
		t.Fatalf("overlap advice %v", adv)
	}
	h.must("verify", VerifyIn{Claims: []string{CA}})
	adm := h.must("admit", AdmitIn{Claim: CA})
	if adm["decision"] != "admit" {
		t.Fatalf("%v", adm)
	}
	sib := adm["siblings"].([]any)[0].(map[string]any)
	if sib["claim"] != CB || sib["state"] != "lost" {
		t.Fatalf("sibling state %v", sib)
	}
	if _, err := h.run("admit", AdmitIn{Claim: CB}); !errs.Is(err, "E_STALE") {
		t.Fatalf("lost claim admitted: %v", err)
	}
	// History advice now reports the lost claim.
	adv2 := h.must("intend", IntendIn{Goal: "fourth", Footprint: []string{"src/parser/**"}})["advice"].(map[string]any)
	hist := adv2["history"].([]any)
	if len(hist) != 1 || hist[0].(map[string]any)["state"] != "lost" {
		t.Fatalf("history %v", hist)
	}
}

func TestSingleWriterChildAttempt(t *testing.T) {
	h := newHarness(t)
	I := h.must("intend", IntendIn{Goal: "handoff", Footprint: []string{"src/**"}})["intent"].(string)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-h")
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I, Producer: "agent:one"})["attempt"].(string)
	child := h.must("adopt", AdoptIn{Locator: wt, Intent: I, Producer: "agent:two", Parent: A})
	if child["parent"] != A {
		t.Fatalf("%v", child)
	}
}

func TestLeasesEnforcedAtClaim(t *testing.T) {
	h := newHarness(t)
	os.WriteFile(filepath.Join(h.dir, ".jiv/policy.yaml"), []byte(`name: team
version: 1
signed_by: role:security-owner
tiers:
  - name: standard
    require_check: [{ check: ci }]
    require_distinct_verifier: { dimension: identity }
lease: { paths: ["**/schema.json"], ttl: 1h, breakable_by: security-owner }
`), 0o644)
	if _, err := h.run("intend", IntendIn{Goal: "g", Footprint: []string{"src/**"}}); !errs.Is(err, "E_POLICY_UNSIGNED") {
		t.Fatalf("unsigned policy accepted: %v", err)
	}
	if _, _, err := repo.Init(h.dir, repo.InitOptions{SignPolicy: true}); err != nil {
		t.Fatal(err)
	}
	holder := h.must("intend", IntendIn{Goal: "schema owner", Footprint: []string{"schema.json"}, Lease: []string{"schema.json"}})
	if len(holder["leases"].([]any)) != 1 {
		t.Fatalf("lease not granted: %v", holder)
	}
	other := h.must("intend", IntendIn{Goal: "also schema", Footprint: []string{"schema.json"}})
	need := other["advice"].(map[string]any)["leases"].([]any)[0].(map[string]any)
	if need["holder"] != holder["intent"] {
		t.Fatalf("advice does not name the holder: %v", need)
	}
	wt := filepath.Join(filepath.Dir(h.dir), "wt-l")
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: other["intent"].(string)})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "schema.json"), []byte("{}\n"), 0o644)
	_, err := h.run("claim", ClaimIn{Attempt: A})
	if !errs.Is(err, "E_LEASE_HELD") {
		t.Fatalf("want E_LEASE_HELD, got %v", err)
	}
	if e, ok := err.(*errs.Error); !ok || e.Details.(map[string]any)["holder"] != holder["intent"] {
		t.Fatalf("error does not name holder and expiry: %v", err)
	}
	// Release by the holder, then the other intent can claim after taking its own lease.
	h.must("intend", IntendIn{Release: holder["intent"].(string)})
	if _, err := h.run("intend", IntendIn{Break: "nope", Reason: "x"}); err == nil {
		t.Fatal("break of unknown lease accepted")
	}
}

// Article III / FR-508: no output template says verified, correct or safe
// without a policy name and version adjacent. Every Go string literal in the
// verbs and CLI packages that contains one of those words must contain
// "policy" too.
func TestNoUnqualifiedVerdictWords(t *testing.T) {
	word := regexp.MustCompile(`(?i)\b(verified|correct|safe)\b`)
	lit := regexp.MustCompile("`[^`]*`|\"(?:[^\"\\\\]|\\\\.)*\"")
	for _, dir := range []string{".", "../../cmd/jiv"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range lit.FindAllString(string(src), -1) {
				if word.MatchString(s) && !strings.Contains(strings.ToLower(s), "policy") {
					t.Errorf("%s: literal %s uses a verdict word without a policy adjacent (FR-508)", f, s)
				}
			}
		}
	}
}

func TestClaimRefSweptAfterTTL(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-ttl")
	I := h.must("intend", IntendIn{Goal: "ttl", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return 1\n"), 0o644)
	C := h.must("claim", ClaimIn{Attempt: A})["claim"].(string)
	if _, ok, _ := h.repo.Git.ClaimRef(C); !ok {
		t.Fatal("claim ref missing")
	}
	// 31 days later, another claim triggers the sweep.
	base := h.repo.Now()
	h.repo.Now = func() time.Time { return base.Add(31 * 24 * time.Hour) }
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return 2\n"), 0o644)
	out := h.must("claim", ClaimIn{Attempt: A})
	if swept := out["swept_expired_refs"].([]any); len(swept) != 1 || swept[0] != C {
		t.Fatalf("swept %v", swept)
	}
	if _, ok, _ := h.repo.Git.ClaimRef(C); ok {
		t.Fatal("expired ref survived")
	}
	// The claim record itself is retained (FR-507): why still answers from the ledger.
	if why := h.must("why", WhyIn{Target: C}); why["record"] != "chain" {
		t.Fatalf("%v", why)
	}
}

// ---- T-32: CI wrapper verifier ----

// ciDouble installs a recorded CI run double for check ci: .jiv/ci/ci.json
// points at a script that replays one recorded result document per
// invocation, in order, and never touches a forge. It returns the double's
// counter file, whose value is how many times "CI" ran.
func ciDouble(t *testing.T, dir string, recorded ...string) string {
	t.Helper()
	ciDir := filepath.Join(dir, ".jiv", "ci")
	if err := os.MkdirAll(ciDir, 0o755); err != nil {
		t.Fatal(err)
	}
	caseDir := filepath.Join(t.TempDir(), "ci-case")
	if err := os.MkdirAll(caseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var docs strings.Builder
	for _, doc := range recorded {
		docs.WriteString(doc + "\n")
	}
	if err := os.WriteFile(filepath.Join(caseDir, "recorded.txt"), []byte(docs.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
# Recorded CI run double: replays recorded result documents in order.
case_dir="` + caseDir + `"
n=$(cat "$case_dir/count" 2>/dev/null || echo 0)
n=$((n+1))
echo "$n" > "$case_dir/count"
doc=$(sed -n "$n p" "$case_dir/recorded.txt")
[ -n "$doc" ] && printf '%s\n' "$doc"
`
	if err := os.WriteFile(filepath.Join(ciDir, "double.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ciDir, "ci.json"), []byte(`{"invoke": "sh .jiv/ci/double.sh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(caseDir, "count")
}

func ciRuns(t *testing.T, counter string) int {
	t.Helper()
	b, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("counter %q: %v", b, err)
	}
	return n
}

// ciConfigInstalls writes a raw wrapper config (for fail-closed cases).
func ciConfigInstalls(t *testing.T, dir, config string) {
	t.Helper()
	ciDir := filepath.Join(dir, ".jiv", "ci")
	if err := os.MkdirAll(ciDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ciDir, "ci.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
}

// claimForCI walks intend → adopt → edit → claim and returns the claim id.
func claimForCI(t *testing.T, h *harness, wt, content string) string {
	t.Helper()
	I := h.must("intend", IntendIn{Goal: "verify through existing CI", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	if err := os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
}

// firstReceipt returns per_claim[0] and its first receipt (test sugar).
func firstReceipt(t *testing.T, out map[string]any) (map[string]any, map[string]any) {
	t.Helper()
	per := out["per_claim"].([]any)[0].(map[string]any)
	rcs := per["receipts"].([]any)
	if len(rcs) == 0 {
		t.Fatalf("no receipts: %v", per)
	}
	return per, rcs[0].(map[string]any)
}

// receiptExecIDs reads a receipt node's ordered execution ids from the ledger.
func receiptExecIDs(t *testing.T, h *harness, receiptID string) []string {
	t.Helper()
	n, err := h.repo.Graph.Get(context.Background(), receiptID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range n.Pred()["executions"].([]any) {
		ids = append(ids, e.(map[string]any)["exec_id"].(string))
	}
	return ids
}

// TestCIWrapperVerifyThroughRecordedRun: with .jiv/ci/ci.json present, verify
// invokes the repository's existing CI for the candidate tree through the
// wrapper (never the shell verifier), parses the machine-readable result,
// and emits a receipt signed by the wrapper's identity with the raw CI
// output stored as plaintext evidence (D-27). A second verify memoizes: CI
// runs once per input digest set (FR-402).
func TestCIWrapperVerifyThroughRecordedRun(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-ci")
	counter := ciDouble(t, h.dir, `{"status": "completed", "conclusion": "success", "url": "https://ci.example.com/runs/987"}`)
	C := claimForCI(t, h, wt, "def read(path):\n    return list(open(path))\n")

	per, rc := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
	if rc["verifier"] != "verifier:ci/ci" {
		t.Fatalf("the CI wrapper did not run the check: %v", rc)
	}
	if rc["final_state"] != "pass" {
		t.Fatalf("final_state %v", rc["final_state"])
	}
	if rc["executions"].(float64) != 1 || ciRuns(t, counter) != 1 {
		t.Fatalf("one invocation expected: %v executions, CI ran %d times", rc["executions"], ciRuns(t, counter))
	}
	if !strings.HasPrefix(per["state"].(string), "verified under policy default@0") {
		t.Fatalf("state %v", per["state"])
	}

	// The recorded machine-readable output is the receipt's evidence blob,
	// stored plaintext under .jiv/evidence with mode 0600 (D-27).
	value := strings.TrimPrefix(rc["evidence"].([]any)[0].(string), "sha256:")
	path := filepath.Join(h.dir, ".jiv", "evidence", value)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"conclusion": "success"`) || !strings.Contains(string(b), "tree=") {
		t.Fatalf("evidence lacks the recorded CI output: %s", b)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("evidence mode %v (D-27 wants 0600)", info.Mode())
	}

	// A second verify reuses the receipt: CI runs once for the input digest set.
	v2 := h.must("verify", VerifyIn{Claims: []string{C}})
	per2 := v2["per_claim"].([]any)[0].(map[string]any)
	if per2["memo_hits"].(float64) != 1 || ciRuns(t, counter) != 1 {
		t.Fatalf("memo hit expected without a second CI run: %v / %d runs", per2["memo_hits"], ciRuns(t, counter))
	}
}

// TestCIWrapperRetryFollowsFR405: a CI-reported inconclusive run (timed_out)
// is recorded honestly, retried with a fresh execution identity, and only a
// complete pass replaces it; once pass, CI is not invoked again.
func TestCIWrapperRetryFollowsFR405(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-retry")
	counter := ciDouble(t, h.dir, `{"conclusion": "timed_out"}`, `{"conclusion": "success"}`, `{"conclusion": "success"}`)
	C := claimForCI(t, h, wt, "def read(path):\n    return [l for l in open(path)]\n")

	per, rc := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
	if rc["final_state"] != "timeout" {
		t.Fatalf("inconclusive run not recorded: %v", rc["final_state"])
	}
	if gaps := per["gaps"].([]any); len(gaps) != 1 ||
		!strings.Contains(gaps[0].(map[string]any)["reason"].(string), "FR-405") {
		t.Fatalf("gap must name the retry rule: %v", per["gaps"])
	}
	firstIDs := receiptExecIDs(t, h, rc["receipt"].(string))

	per2, rc2 := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
	if rc2["final_state"] != "pass" {
		t.Fatalf("retry did not pass: %v", rc2)
	}
	if rc2["executions"].(float64) != 2 || ciRuns(t, counter) != 2 {
		t.Fatalf("two executions expected: %v, CI ran %d times", rc2["executions"], ciRuns(t, counter))
	}
	ids := receiptExecIDs(t, h, rc2["receipt"].(string))
	if len(ids) != 2 || ids[0] != firstIDs[0] || ids[0] == ids[1] {
		t.Fatalf("retry must carry a fresh execution identity: %v then %v", firstIDs, ids)
	}
	if !strings.HasPrefix(per2["state"].(string), "verified under policy default@0") {
		t.Fatalf("state %v", per2["state"])
	}

	// The pass receipt settles the check; no third CI invocation.
	v3 := h.must("verify", VerifyIn{Claims: []string{C}})
	per3 := v3["per_claim"].([]any)[0].(map[string]any)
	if per3["memo_hits"].(float64) != 1 || ciRuns(t, counter) != 2 {
		t.Fatalf("a settled check must not invoke CI again: %v / %d runs", per3["memo_hits"], ciRuns(t, counter))
	}
}

// TestCIWrapperRetryBudgetExhausted: FR-405's N (policy default 2) bounds
// retries — the initial run plus two retries — then verify refuses to invoke
// CI again for that input digest set.
func TestCIWrapperRetryBudgetExhausted(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-budget")
	counter := ciDouble(t, h.dir,
		`{"conclusion": "timed_out"}`, `{"conclusion": "timed_out"}`,
		`{"conclusion": "timed_out"}`, `{"conclusion": "timed_out"}`)
	C := claimForCI(t, h, wt, "def read(path):\n    return sorted(open(path))\n")

	for i := 1; i <= 3; i++ {
		out := h.must("verify", VerifyIn{Claims: []string{C}})
		if rs := out["per_claim"].([]any)[0].(map[string]any)["receipts"].([]any); len(rs) != 1 {
			t.Fatalf("run %d: receipts %v", i, rs)
		}
	}
	if runs := ciRuns(t, counter); runs != 3 {
		t.Fatalf("initial run plus two retries expected, CI ran %d times", runs)
	}

	// The retry budget is spent: verify refuses before invoking CI.
	out := h.must("verify", VerifyIn{Claims: []string{C}})
	per := out["per_claim"].([]any)[0].(map[string]any)
	if rs := per["receipts"].([]any); len(rs) != 0 {
		t.Fatalf("budget spent but a receipt was written: %v", rs)
	}
	gaps := per["gaps"].([]any)
	if len(gaps) != 1 || !strings.Contains(gaps[0].(map[string]any)["reason"].(string), "retry budget exhausted") {
		t.Fatalf("budget gap expected: %v", gaps)
	}
	if runs := ciRuns(t, counter); runs != 3 {
		t.Fatalf("CI was invoked after the retry budget was spent: %d runs", runs)
	}
}

// TestCIWrapperFailClosed: the wrapper never fabricates a pass. A CI
// check-failure is permanent for the input digest set; unparseable output, a
// failed invocation, and unknown conclusions are inconclusive
// (infrastructure-error); cancelled is retried, never promoted.
func TestCIWrapperFailClosed(t *testing.T) {
	t.Run("check-failure is permanent for the input digest set", func(t *testing.T) {
		h := newHarness(t)
		wt := filepath.Join(filepath.Dir(h.dir), "wt-f1")
		counter := ciDouble(t, h.dir, `{"conclusion": "failure"}`)
		C := claimForCI(t, h, wt, "def read(path):\n    return []\n")
		per, rc := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
		if rc["final_state"] != "check-failure" {
			t.Fatalf("final_state %v", rc["final_state"])
		}
		if !strings.HasPrefix(per["state"].(string), "denied under policy default@0") {
			t.Fatalf("state %v", per["state"])
		}
		v2 := h.must("verify", VerifyIn{Claims: []string{C}})
		per2 := v2["per_claim"].([]any)[0].(map[string]any)
		if per2["memo_hits"].(float64) != 1 || ciRuns(t, counter) != 1 {
			t.Fatalf("a permanent failure must not invoke CI again (FR-405): %v / %d runs", per2["memo_hits"], ciRuns(t, counter))
		}
	})
	t.Run("unparseable CI output is inconclusive, never pass", func(t *testing.T) {
		h := newHarness(t)
		wt := filepath.Join(filepath.Dir(h.dir), "wt-f2")
		counter := ciDouble(t, h.dir, "the CI daemon exploded\n")
		C := claimForCI(t, h, wt, "def read(path):\n    return dict()\n")
		per, rc := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
		if rc["final_state"] != "infrastructure-error" {
			t.Fatalf("garbage output must be inconclusive: %v", rc["final_state"])
		}
		if len(per["gaps"].([]any)) != 1 {
			t.Fatalf("gap expected: %v", per["gaps"])
		}
		if ciRuns(t, counter) != 1 {
			t.Fatal("one invocation expected")
		}
		// The garbage itself is the evidence.
		value := strings.TrimPrefix(rc["evidence"].([]any)[0].(string), "sha256:")
		b, err := os.ReadFile(filepath.Join(h.dir, ".jiv", "evidence", value))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "exploded") {
			t.Fatalf("evidence lacks the raw output: %s", b)
		}
	})
	t.Run("failed invoke command is infrastructure-error", func(t *testing.T) {
		h := newHarness(t)
		wt := filepath.Join(filepath.Dir(h.dir), "wt-f3")
		ciConfigInstalls(t, h.dir, `{"invoke": "echo triggering the run >&2; exit 7"}`)
		C := claimForCI(t, h, wt, "def read(path):\n    return {}\n")
		_, rc := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
		if rc["final_state"] != "infrastructure-error" {
			t.Fatalf("failed invocation must be inconclusive: %v", rc["final_state"])
		}
	})
	t.Run("unknown conclusion never becomes pass", func(t *testing.T) {
		h := newHarness(t)
		wt := filepath.Join(filepath.Dir(h.dir), "wt-f4")
		ciDouble(t, h.dir, `{"conclusion": "startup_failure"}`)
		C := claimForCI(t, h, wt, "def read(path):\n    return 1\n")
		_, rc := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
		if rc["final_state"] != "infrastructure-error" {
			t.Fatalf("unknown conclusion must be inconclusive: %v", rc["final_state"])
		}
	})
	t.Run("cancelled is retried, never promoted", func(t *testing.T) {
		h := newHarness(t)
		wt := filepath.Join(filepath.Dir(h.dir), "wt-f5")
		ciDouble(t, h.dir, `{"conclusion": "cancelled"}`, `{"conclusion": "success"}`)
		C := claimForCI(t, h, wt, "def read(path):\n    return 2\n")
		_, rc := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
		if rc["final_state"] != "cancelled" {
			t.Fatalf("cancelled not recorded: %v", rc["final_state"])
		}
		per2, rc2 := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
		if rc2["final_state"] != "pass" || rc2["executions"].(float64) != 2 {
			t.Fatalf("a complete pass must replace cancelled: %v", rc2)
		}
		if !strings.HasPrefix(per2["state"].(string), "verified under policy default@0") {
			t.Fatalf("state %v", per2["state"])
		}
	})
}

// TestCIWrapperConfigFailClosed: a broken wrapper declaration is a named
// error, and a repository with no wrapper keeps the shell verifier.
func TestCIWrapperConfigFailClosed(t *testing.T) {
	t.Run("unknown field rejected", func(t *testing.T) {
		h := newHarness(t)
		wt := filepath.Join(filepath.Dir(h.dir), "wt-c1")
		ciConfigInstalls(t, h.dir, `{"invoke": "true", "trigger": "true"}`)
		C := claimForCI(t, h, wt, "def read(path):\n    return 1\n")
		if _, err := h.run("verify", VerifyIn{Claims: []string{C}}); !errs.Is(err, "E_CI_CONFIG") {
			t.Fatalf("want E_CI_CONFIG, got %v", err)
		}
	})
	t.Run("empty invoke rejected", func(t *testing.T) {
		h := newHarness(t)
		wt := filepath.Join(filepath.Dir(h.dir), "wt-c2")
		ciConfigInstalls(t, h.dir, `{"invoke": "   "}`)
		C := claimForCI(t, h, wt, "def read(path):\n    return 1\n")
		if _, err := h.run("verify", VerifyIn{Claims: []string{C}}); !errs.Is(err, "E_CI_CONFIG") {
			t.Fatalf("want E_CI_CONFIG, got %v", err)
		}
	})
	t.Run("no wrapper keeps the shell verifier", func(t *testing.T) {
		h := newHarness(t)
		wt := filepath.Join(filepath.Dir(h.dir), "wt-c3")
		C := claimForCI(t, h, wt, "def read(path):\n    return list(open(path))\n")
		_, rc := firstReceipt(t, h.must("verify", VerifyIn{Claims: []string{C}}))
		if rc["verifier"] != "verifier:shell/ci" {
			t.Fatalf("shell verifier expected: %v", rc["verifier"])
		}
	})
}

// TestParseCIResult: the recorded result-document vocabulary (the shape `gh
// run view <id> --json conclusion` prints). Anything the wrapper cannot
// understand is inconclusive — never pass (Article VII).
func TestParseCIResult(t *testing.T) {
	cases := []struct{ name, out, want string }{
		{"gh run view --json, compact", "{\"conclusion\":\"success\"}\n", "pass"},
		{"gh run view --json, pretty", "{\n  \"status\": \"completed\",\n  \"conclusion\": \"success\"\n}\n", "pass"},
		{"failure", "{\"conclusion\":\"failure\"}", "check-failure"},
		{"timed_out", "{\"conclusion\":\"timed_out\"}", "timeout"},
		{"cancelled", "{\"conclusion\":\"cancelled\"}", "cancelled"},
		{"startup_failure", "{\"conclusion\":\"startup_failure\"}", "infrastructure-error"},
		{"skipped", "{\"conclusion\":\"skipped\"}", "infrastructure-error"},
		{"unknown conclusion", "{\"conclusion\":\"mystery\"}", "infrastructure-error"},
		{"null conclusion", "{\"conclusion\":null}", "infrastructure-error"},
		{"progress lines then the result", "watching run 987\nstatus: in progress\n{\"conclusion\":\"failure\"}\n", "check-failure"},
		{"no json", "it depends\n", "infrastructure-error"},
		{"empty", "", "infrastructure-error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseCIResult([]byte(tc.out)); got != tc.want {
				t.Errorf("parseCIResult(%q) = %s, want %s", tc.out, got, tc.want)
			}
		})
	}
}
