// Tests for the SC-05 detection scan (Draft 0.2: SC-05 is "measured by
// scanning durable-line commits for trailers and matching admissions"; the
// threat model's residual for a human with bypass rights is "SC-05 detects
// it"). The scan walks the durable line, classifies every commit against
// the ledger, and words findings so the unmet rules are named — the same
// FR-508 discipline as check runs. Git and ledger sit behind seams; tests
// double them, plus one integration test over a real repository and ledger.
package forge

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
	"jiv.dev/jiv/internal/repo"
	"jiv.dev/jiv/internal/verbs"
)

// fakeScanGit is the durable-line double: a fixed commit list.
type fakeScanGit struct {
	commits []ScanCommit
	err     error
}

func (f *fakeScanGit) DurableCommits(durableRef, since string) ([]ScanCommit, error) {
	return f.commits, f.err
}

// fakeScanLedger is the ledger double: staged claim states and
// commit→admission matches.
type fakeScanLedger struct {
	claims   map[string]ClaimLedgerState
	byCommit map[string]CommitAdmission
}

func (f *fakeScanLedger) ClaimState(_ context.Context, claimID string) (ClaimLedgerState, error) {
	if st, ok := f.claims[claimID]; ok {
		return st, nil
	}
	return ClaimLedgerState{}, nil
}

func (f *fakeScanLedger) AdmissionByCommit(_ context.Context, commit string) (CommitAdmission, error) {
	if ca, ok := f.byCommit[commit]; ok {
		return ca, nil
	}
	return CommitAdmission{}, nil
}

func scanLine(commits ...ScanCommit) *fakeScanGit { return &fakeScanGit{commits: commits} }

func commit(sha, msg string) ScanCommit { return ScanCommit{SHA: sha, Message: msg} }

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	shaC = "cccccccccccccccccccccccccccccccccccccccc"
)

func TestScanCleanDurableLine(t *testing.T) {
	g := scanLine(
		commit(shaA, "first\n\nJiv-Claim: claim-1\n"),
		commit(shaB, "second\n\nJiv-Claim: claim-2\n"),
	)
	l := &fakeScanLedger{claims: map[string]ClaimLedgerState{
		"claim-1": {Exists: true, State: "admitted", PolicyRef: "default@1", AdmitCommit: shaA},
		"claim-2": {Exists: true, State: "admitted", PolicyRef: "default@1", AdmitCommit: shaB},
	}}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if !res.Clean() {
		t.Fatalf("clean line reported findings: %+v", res.Findings)
	}
	if res.Commits != 2 || res.Admitted != 2 {
		t.Fatalf("counts = %d commits, %d admitted; want 2 and 2", res.Commits, res.Admitted)
	}
	if len(res.Findings) != 0 {
		t.Fatalf("findings = %+v, want empty", res.Findings)
	}
	if res.Summary() != "" {
		t.Fatalf("summary on a clean line = %q, want empty", res.Summary())
	}
}

func TestScanUnclaimedCommitFinding(t *testing.T) {
	// The bypass signal: a durable-line commit with no trailer and no
	// recorded admission — exactly what a human with bypass rights leaves
	// behind (threat model, §0.6).
	g := scanLine(commit(shaA, "hotfix without a claim\n"))
	l := &fakeScanLedger{}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if res.Clean() {
		t.Fatal("unclaimed merge read as clean")
	}
	if len(res.Findings) != 1 {
		t.Fatalf("findings = %+v, want 1", res.Findings)
	}
	f := res.Findings[0]
	if f.Commit != shaA || f.Classification != "unclaimed" || f.Claim != "" {
		t.Fatalf("finding = %+v", f)
	}
	if len(f.Unmet) == 0 {
		t.Fatal("finding must name the unmet rule")
	}
	if !strings.Contains(f.Detail, shaA[:12]) || !strings.Contains(f.Detail, "FR-503") {
		t.Fatalf("detail %q must name the commit and the rule", f.Detail)
	}
	if !strings.Contains(res.Summary(), "lack a trailer'd admitted claim") {
		t.Fatalf("summary %q is not the SC-05 failure wording", res.Summary())
	}
}

func TestScanUnknownClaimFinding(t *testing.T) {
	// A trailer naming a claim the ledger does not have.
	g := scanLine(commit(shaA, "x\n\nJiv-Claim: claim-ghost\n"))
	l := &fakeScanLedger{}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if len(res.Findings) != 1 {
		t.Fatalf("findings = %+v, want 1", res.Findings)
	}
	f := res.Findings[0]
	if f.Classification != "unknown_claim" || f.Claim != "claim-ghost" {
		t.Fatalf("finding = %+v", f)
	}
	if !strings.Contains(f.Detail, "claim-ghost") {
		t.Fatalf("detail %q must name the claim", f.Detail)
	}
}

func TestScanDeniedClaimFindingNamesUnmetRules(t *testing.T) {
	// FR-508 discipline: a failed merge summary names the unmet rules, and
	// the policy is always named.
	g := scanLine(commit(shaA, "x\n\nJiv-Claim: claim-1\n"))
	l := &fakeScanLedger{claims: map[string]ClaimLedgerState{
		"claim-1": {
			Exists:    true,
			State:     "denied",
			Decision:  "deny",
			PolicyRef: "default@1",
			Tier:      "standard",
			Unmet:     []string{"require_check format: no receipt", "require_check typecheck: receipt r1 is fail"},
		},
	}}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if len(res.Findings) != 1 {
		t.Fatalf("findings = %+v, want 1", res.Findings)
	}
	f := res.Findings[0]
	if f.Classification != "not_admitted" || f.Claim != "claim-1" {
		t.Fatalf("finding = %+v", f)
	}
	if !strings.Contains(f.Detail, "denied under policy default@1") {
		t.Fatalf("detail %q does not name the policy (FR-508)", f.Detail)
	}
	for _, u := range l.claims["claim-1"].Unmet {
		if !strings.Contains(f.Detail, u) {
			t.Fatalf("detail %q does not name unmet rule %q", f.Detail, u)
		}
	}
	if len(f.Unmet) != 2 {
		t.Fatalf("unmet = %v, want the two named rules", f.Unmet)
	}
}

func TestScanPresentButNotAdmittedFinding(t *testing.T) {
	// A claim that exists but never reached admission (recorded, superseded,
	// routed...) is still a merge without an admitted claim.
	g := scanLine(commit(shaA, "x\n\nJiv-Claim: claim-1\n"))
	l := &fakeScanLedger{claims: map[string]ClaimLedgerState{
		"claim-1": {Exists: true, State: "recorded"},
	}}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if len(res.Findings) != 1 {
		t.Fatalf("findings = %+v, want 1", res.Findings)
	}
	f := res.Findings[0]
	if f.Classification != "not_admitted" {
		t.Fatalf("classification = %q", f.Classification)
	}
	if !strings.Contains(f.Detail, "claim-1") || !strings.Contains(f.Detail, "recorded") {
		t.Fatalf("detail %q must name the claim and its state", f.Detail)
	}
}

func TestScanMatchingAdmissionCoversLostTrailer(t *testing.T) {
	// Squash merges rewrite the message, so the trailer can vanish from the
	// durable-line commit. The ledger is the authority (Article I): when an
	// admission records this exact commit, the merge was gated.
	g := scanLine(commit(shaA, "squashed pull request (#7)\n"))
	l := &fakeScanLedger{byCommit: map[string]CommitAdmission{
		shaA: {Found: true, ClaimID: "claim-1", PolicyRef: "default@1"},
	}}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if !res.Clean() || res.Admitted != 1 {
		t.Fatalf("admission-backed merge reported as findings: %+v", res)
	}
}

func TestScanFindingsOrderedOldestFirst(t *testing.T) {
	g := scanLine(
		commit(shaA, "no claim one\n"),
		commit(shaB, "mid\n\nJiv-Claim: claim-1\n"),
		commit(shaC, "no claim two\n"),
	)
	l := &fakeScanLedger{claims: map[string]ClaimLedgerState{
		"claim-1": {Exists: true, State: "admitted", PolicyRef: "default@1", AdmitCommit: shaB},
	}}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if len(res.Findings) != 2 || res.Findings[0].Commit != shaA || res.Findings[1].Commit != shaC {
		t.Fatalf("findings = %+v, want shaA then shaC", res.Findings)
	}
	if res.Commits != 3 || res.Admitted != 1 {
		t.Fatalf("counts = %d commits, %d admitted", res.Commits, res.Admitted)
	}
}

func TestScanEmptyDurableLine(t *testing.T) {
	res, err := ScanDurableLine(context.Background(), scanLine(), &fakeScanLedger{}, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if !res.Clean() || res.Commits != 0 || res.Summary() != "" {
		t.Fatalf("empty line: %+v", res)
	}
}

func TestScanFindingsCarryUnmetNeverNull(t *testing.T) {
	// Parity with CheckResponse.Unmet: a list, never null, on every finding.
	g := scanLine(commit(shaA, "x\n\nJiv-Claim: claim-1\n"))
	l := &fakeScanLedger{claims: map[string]ClaimLedgerState{
		"claim-1": {Exists: true, State: "recorded"},
	}}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(b), `"unmet":null`) || strings.Contains(string(b), `"findings":null`) {
		t.Fatalf("wire carries null where a list is required: %s", b)
	}
}

func TestScanSummary508Lint(t *testing.T) {
	// Article III extends to the scan: no wording may say verified/correct/
	// safe without a policy name and version adjacent.
	g := scanLine(
		commit(shaA, "x\n\nJiv-Claim: claim-1\n"),
		commit(shaB, "no claim\n"),
	)
	l := &fakeScanLedger{claims: map[string]ClaimLedgerState{
		"claim-1": {Exists: true, State: "denied", Decision: "deny", PolicyRef: "default@1", Tier: "standard",
			Unmet: []string{"require_check format: no receipt"}},
	}}
	res, err := ScanDurableLine(context.Background(), g, l, "refs/heads/main", "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	for _, s := range append([]string{res.Summary()}, func() []string {
		out := []string{}
		for _, f := range res.Findings {
			out = append(out, f.Detail)
		}
		return out
	}()...) {
		for _, word := range []string{"verified", "correct", "safe"} {
			if strings.Contains(strings.ToLower(s), word) {
				t.Errorf("text %q contains forbidden word %q (Article III)", s, word)
			}
		}
	}
}

func TestScanGitErrorSurfaces(t *testing.T) {
	// Never swallow: an unreadable durable line is an error, not a clean
	// scan (Article VII).
	g := &fakeScanGit{err: errs.New("E_NOT_FOUND", "no such ref", "refs/heads/main", "", "")}
	if _, err := ScanDurableLine(context.Background(), g, &fakeScanLedger{}, "refs/heads/main", ""); err == nil {
		t.Fatal("scan succeeded against a broken durable line; want an error")
	}
}

// scanLedger builds a real repository and ledger through the verb flow
// (intend → adopt → claim --stamp → verify → admit), then leaves it with one
// admitted commit on the durable line. Returns the directory, the open
// repo, the claim id, and the pre-jiv baseline commit's sha.
func scanLedger(t *testing.T) (dir string, r *repo.Repo, claimID, initial string) {
	t.Helper()
	for _, kv := range [][2]string{
		{"GIT_AUTHOR_NAME", "t"}, {"GIT_AUTHOR_EMAIL", "t@example.com"},
		{"GIT_COMMITTER_NAME", "t"}, {"GIT_COMMITTER_EMAIL", "t@example.com"},
		{"GIT_CONFIG_GLOBAL", "/dev/null"},
	} {
		t.Setenv(kv[0], kv[1])
	}
	dir = filepath.Join(t.TempDir(), "scan-repo")
	os.MkdirAll(filepath.Join(dir, "src/parser"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/parser/reader.py"), []byte("def read(path):\n    return open(path).read()\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"), []byte("#!/bin/sh\necho ci ok\n"), 0o755)
	gitCmd(t, dir, "init", "-q", "-b", "main")
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-q", "-m", "initial")
	initial = gitCmd(t, dir, "rev-parse", "HEAD")

	t.Setenv("JIV_PRINCIPAL", "user:vj@example.com")
	r, _, err := repo.Init(dir, repo.InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	invoke := func(verb string, in any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(in)
		out, err := verbs.Registry().Invoke(&action.Call{Ctx: context.Background(), Env: &verbs.Env{Repo: r}}, verb, b)
		if err != nil {
			t.Fatalf("%s: %v", verb, err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatalf("%s output is not JSON: %s", verb, out)
		}
		return m
	}
	intent := invoke("intend", verbs.IntendIn{Goal: "make the parser streaming", Footprint: []string{"src/parser/**"}})
	wt := filepath.Join(filepath.Dir(dir), "scan-wt")
	attempt := invoke("adopt", verbs.AdoptIn{Host: "git-worktree", Locator: wt, Intent: intent["intent"].(string)})
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("def read(path):\n    return 'streamed'\n"), 0o644)
	claim := invoke("claim", verbs.ClaimIn{Attempt: attempt["attempt"].(string), Stamp: true, Fulfills: true})
	claimID = claim["claim"].(string)
	invoke("verify", verbs.VerifyIn{Claims: []string{claimID}, Wait: true})
	invoke("admit", verbs.AdmitIn{Claim: claimID, Mode: "local"})
	return dir, r, claimID, initial
}

func gitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestScanOverRealLedgerAndGit is the acceptance run: a real admitted commit
// reads clean, and bypasses — a plain merge and a forged trailer — become
// findings through the production adapters (graph + gitstore).
func TestScanOverRealLedgerAndGit(t *testing.T) {
	dir, r, _, initial := scanLedger(t)
	ctx := context.Background()
	gl := GraphLedger{G: r.Graph}
	gd := GitDurable{Repo: r.Git}

	// The admitted stamped commit is the whole line after the baseline.
	res, err := ScanDurableLine(ctx, gd, gl, r.DurableRef(), initial)
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if !res.Clean() || res.Admitted != 1 || res.Commits != 1 {
		t.Fatalf("admitted line: %+v", res)
	}

	// Bypass 1: a human merges without a claim (the §0.6 residual).
	gitCmd(t, dir, "commit", "-q", "--allow-empty", "-m", "hotfix without a claim")
	// Bypass 2: a forged trailer naming a claim the ledger never had.
	gitCmd(t, dir, "commit", "-q", "--allow-empty", "-m", "forged", "-m", "Jiv-Claim: claim-forged")

	res, err = ScanDurableLine(ctx, gd, gl, r.DurableRef(), initial)
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if res.Clean() {
		t.Fatal("bypasses read as clean")
	}
	if res.Commits != 3 || res.Admitted != 1 || len(res.Findings) != 2 {
		t.Fatalf("counts: %+v", res)
	}
	if res.Findings[0].Classification != "unclaimed" || res.Findings[1].Classification != "unknown_claim" {
		t.Fatalf("findings = %+v", res.Findings)
	}
	if !strings.Contains(res.Findings[1].Detail, "claim-forged") {
		t.Fatalf("forged-trailer detail does not name the claim: %q", res.Findings[1].Detail)
	}

	// Without --since the pre-jiv baseline is visible too — three findings.
	res, err = ScanDurableLine(ctx, gd, gl, r.DurableRef(), "")
	if err != nil {
		t.Fatalf("ScanDurableLine: %v", err)
	}
	if len(res.Findings) != 3 {
		t.Fatalf("whole-line findings = %d, want 3 (baseline included)", len(res.Findings))
	}
}

// TestGraphLedgerAdapter pins the production ledger adapter's reads: claim
// state, the admit admission's produced commit, and unknown ids.
func TestGraphLedgerAdapter(t *testing.T) {
	_, r, claimID, _ := scanLedger(t)
	ctx := context.Background()
	gl := GraphLedger{G: r.Graph}

	st, err := gl.ClaimState(ctx, claimID)
	if err != nil {
		t.Fatalf("ClaimState: %v", err)
	}
	if !st.Exists || st.State != "admitted" || st.PolicyRef != "default@0" {
		t.Fatalf("state = %+v, want admitted under default@0", st)
	}
	if st.AdmitCommit == "" {
		t.Fatal("admit admission's produced commit missing")
	}

	ghost, err := gl.ClaimState(ctx, "claim-ghost")
	if err != nil {
		t.Fatalf("ClaimState(ghost): %v", err)
	}
	if ghost.Exists {
		t.Fatalf("unknown claim reported as existing: %+v", ghost)
	}
}
