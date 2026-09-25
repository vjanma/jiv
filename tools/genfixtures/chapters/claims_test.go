package chapters

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The claims chapter's contract (fail first, per the repo rule: these
// tests landed before the builders they test). They pin, for the
// FR-3xx/4xx requirement family:
//
//   - naming and uniqueness inside the chapter (cl- prefix, kebab-case);
//   - envelope fixtures carry a happy/boundary/adversarial class, verb
//     fixtures carry type "verb" (the why chapter's convention);
//   - every fixture maps at least one requirement id, and the chapter
//     covers its owned ids at the >=3 fixtures, >=2 classes bar;
//   - the named semantic anchors exist: D-22 memo reuse (memo hit implies
//     a fresh receipt for the new claim), the FR-405 retry rule and
//     FR-406 stop-on-permanent, the FR-301 both-source rationale
//     labelling, and the Article IV self-verification guard at both
//     layers it can fire (receipt rule, verification engine);
//   - the fixture scaffold's tree digest convention matches real git
//     (AC-7: digest drift fails here, not three PRs later).

// claimsOwnedIDs are the fixture-kind must requirements this chapter
// owns. FR-302 (per-run OIDC tokens) is deferred-surface, FR-407 is
// class may (informational), so neither is in the bar; both still get
// fixtures or row declarations.
var claimsOwnedIDs = []string{
	"FR-301", "FR-303", "FR-304", "FR-305", "FR-306",
	"FR-401", "FR-402", "FR-403", "FR-404", "FR-405", "FR-406", "FR-408", "FR-409",
}

func claimsMergedCorpus(t *testing.T) []fixture {
	t.Helper()
	return append(Design(), append(Compare(), append(Why(), append(Graph(), Claims()...)...)...)...)
}

func TestClaimsChapterNaming(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range Claims() {
		if seen[f.Name] {
			t.Errorf("duplicate fixture name %q", f.Name)
		}
		seen[f.Name] = true
		if !strings.HasPrefix(f.Name, "cl-") {
			t.Errorf("%s: claims fixtures are named cl-<behavior>", f.Name)
		}
		if f.Name != strings.ToLower(f.Name) || strings.ContainsAny(f.Name, " _") {
			t.Errorf("%s: fixture names are kebab-case", f.Name)
		}
	}
}

func TestClaimsFixtureTypes(t *testing.T) {
	for _, f := range Claims() {
		switch f.Type {
		case typeHappy, typeBoundary, typeAdversarial:
			// envelope fixture, classed
		case typeVerb:
			// verb fixture, judged in-process
		default:
			t.Errorf("%s: type %q — envelope fixtures are happy|boundary|adversarial, verb fixtures are %q", f.Name, f.Type, typeVerb)
		}
	}
}

func TestClaimsFixtureMapsRequirements(t *testing.T) {
	for _, f := range Claims() {
		if len(f.Requirements) == 0 {
			t.Errorf("%s: maps no requirement id", f.Name)
		}
	}
}

// TestClaimsChapterOwnsCoverageBar pins AC-3 for the chapter: every
// owned fixture-kind must requirement carries >=3 fixtures spanning
// >=2 classes (happy/boundary/adversarial; verb fixtures count as a
// class the way the why chapter's do).
func TestClaimsChapterOwnsCoverageBar(t *testing.T) {
	byID, classed := map[string][]fixture{}, map[string]map[string]bool{}
	for _, f := range Claims() {
		for _, id := range f.Requirements {
			byID[id] = append(byID[id], f)
			if classed[id] == nil {
				classed[id] = map[string]bool{}
			}
			classed[id][f.Type] = true
		}
	}
	for _, id := range claimsOwnedIDs {
		fs, ok := byID[id]
		if !ok {
			t.Errorf("%s: no fixture in the claims chapter maps it", id)
			continue
		}
		if len(fs) < 3 {
			t.Errorf("%s: %d fixtures mapped, the chapter bar is >=3", id, len(fs))
		}
		if len(classed[id]) < 2 {
			t.Errorf("%s: fixtures span %d classes (%v), the chapter bar is >=2", id, len(classed[id]), keysOf(classed[id]))
		}
	}
}

// TestClaimsD22MemoSemantics pins the memo-law anchors: a memo hit is
// served by a receipt that attests THAT claim (fresh, reuse counted),
// and a receipt whose memo_key does not match its check inputs is
// rejected at the ledger layer.
func TestClaimsD22MemoSemantics(t *testing.T) {
	want := map[string]string{
		"cl-verify-memo-hit":                       "memo hit serves verification with the memo key counted (FR-402, FR-401)",
		"cl-verify-memo-cross-claim-fresh-receipt": "a memo hit for another claim still writes a fresh receipt attesting this claim (D-22, FR-402)",
		"cl-receipt-memo-key-mismatch":             "a receipt whose memo_key does not match its check inputs is rejected (G-8)",
	}
	for name, why := range want {
		f := byName(Claims(), name)
		if f == nil {
			t.Errorf("missing fixture %s — %s", name, why)
			continue
		}
		if !hasID(f.Requirements, "FR-402") {
			t.Errorf("%s: must map FR-402", name)
		}
	}
}

// TestClaimsRetryAndStopRule pins the FR-405/FR-406 anchors: inconclusive
// executions consume a bounded retry budget, a permanent failure stops
// remaining checks, and checks run in tier-cost order.
func TestClaimsRetryAndStopRule(t *testing.T) {
	want := []string{
		"cl-verify-retry-budget-exhausted",
		"cl-verify-permanent-no-rerun",
		"cl-verify-superseded-never-pass",
		"cl-verify-stop-on-permanent",
		"cl-verify-tier-order",
	}
	for _, name := range want {
		f := byName(Claims(), name)
		if f == nil {
			t.Errorf("missing fixture %s — the FR-405/FR-406 retry and stop rules", name)
			continue
		}
		if !hasID(f.Requirements, "FR-405") && !hasID(f.Requirements, "FR-406") {
			t.Errorf("%s: must map FR-405 or FR-406", name)
		}
	}
}

// TestClaimsRationaleLabelled pins the C-4 anchors: both rationale
// sources are recordable and labelled, a non-source label is rejected
// at the ledger layer, and the git-worktree host's empty-rationale
// honesty is pinned at the verb layer.
func TestClaimsRationaleLabelled(t *testing.T) {
	want := map[string][]string{
		"cl-claim-full-block":                  {"FR-301"},
		"cl-claim-rationale-adapter-source":    {"FR-301"},
		"cl-claim-rationale-source-closed":     {"FR-301"},
		"cl-claim-rationale-kind-closed":       {"FR-301"},
		"cl-claim-rationale-both-sources-verb": {"FR-301"},
		"cl-claim-recorded-tree-only":          {"FR-301"},
	}
	for name, ids := range want {
		f := byName(Claims(), name)
		if f == nil {
			t.Errorf("missing fixture %s — the rationale labelling story", name)
			continue
		}
		for _, id := range ids {
			if !hasID(f.Requirements, id) {
				t.Errorf("%s: must map %s", name, id)
			}
		}
	}
}

// TestClaimsSelfVerifyBothLayers pins that Article IV's guard is covered
// at both layers it can fire: the receipt rule at the ledger layer and
// the verification engine (a claim whose producer is the check's
// verifier identity) at the verb layer.
func TestClaimsSelfVerifyBothLayers(t *testing.T) {
	f := byName(Claims(), "cl-receipt-self-verify")
	if f == nil || !hasID(f.Requirements, "FR-404") {
		t.Error("missing cl-receipt-self-verify (FR-404, Article IV at the ledger layer)")
	}
	f = byName(Claims(), "cl-verify-self-verify-engine")
	if f == nil || !hasID(f.Requirements, "FR-404") {
		t.Error("missing cl-verify-self-verify-engine (FR-404, Article IV at the verification engine)")
	}
}

// TestClaimsScaffoldTreeDigest is the chapter's AC-7 self-test: the
// generator's tree-digest convention must agree with real git on the
// scaffold file set the claim verb fixtures use, so a scaffold whose
// base tree drifts from the digests baked into fixtures fails here,
// not in a CI run three PRs later.
func TestClaimsScaffoldTreeDigest(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@jiv.dev",
			"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@jiv.dev")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
	}
	run("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(scaffoldReadme), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-q", "-m", "scaffold")
	out, err := exec.Command(git, "-C", dir, "rev-parse", "--verify", "HEAD^{tree}").Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(string(out))
	got := gitTreeDigest(scaffoldFileSet())
	if got["value"] != want || got["kind"] != "git-tree-sha1" {
		t.Errorf("scaffold tree digest drifted: generator says %v, real git says %s", got["value"], want)
	}
}

func byName(fs []fixture, name string) *fixture {
	for i := range fs {
		if fs[i].Name == name {
			return &fs[i]
		}
	}
	return nil
}

func hasID(ids []string, id string) bool {
	for _, s := range ids {
		if s == id {
			return true
		}
	}
	return false
}

func keysOf(m map[string]bool) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}
