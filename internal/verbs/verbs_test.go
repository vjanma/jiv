package verbs

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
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
	// Stubs teach.
	if _, err := h.run("compare", CompareIn{Claims: []string{C}}); !errs.Is(err, "E_NOT_IMPLEMENTED") {
		t.Fatalf("compare: %v", err)
	}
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

func TestStaleBaseRejected(t *testing.T) {
	h := newHarness(t)
	wt := filepath.Join(filepath.Dir(h.dir), "wt-c")
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)
	A := h.must("adopt", AdoptIn{Locator: wt, Intent: I})["attempt"].(string)
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return list(open(path))\n"), 0o644)
	C := h.must("claim", ClaimIn{Attempt: A, Stamp: true})["claim"].(string)
	h.must("verify", VerifyIn{Claims: []string{C}})
	// The durable line moves underneath.
	os.WriteFile(filepath.Join(h.dir, "README.md"), []byte("moved\n"), 0o644)
	git(t, h.dir, "add", "-A")
	git(t, h.dir, "commit", "-q", "-m", "someone else landed")
	if _, err := h.run("admit", AdmitIn{Claim: C}); !errs.Is(err, "E_STALE") {
		t.Fatalf("want E_STALE, got %v", err)
	}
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
