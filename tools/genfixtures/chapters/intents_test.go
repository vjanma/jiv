package chapters

import (
	"regexp"
	"strings"
	"testing"
)

// The intents chapter's contract tests (FR-101..106, FR-201..206): the
// producer side of the ledger through the binary. They pin the chapter's
// shape — naming, classes, the coverage bar for the ids the chapter owns,
// the D-26 lease lifecycle, the host-kind contract, and the FR-104
// holder-and-expiry assertions — independently of any single fixture, so
// the chapter can grow without the contract drifting. Tests before code
// (repo rule): this file landed and failed before the builders in
// intents.go existed.

// allChapters is every fixture the generator emits: the design chapter's
// corpus (the original 36 plus the skeleton's samples), compare, why,
// graph, and the intents chapter. The per-invariant report and the
// coverage matrix see exactly this set.
func allCorpus() []fixture {
	return append(append(append(append(Design(), Compare()...), Why()...), Graph()...), Intents()...)
}

// intentOwnedIDs are the requirement ids the intents chapter fills the
// coverage bar for (AC-3): the six intent FRs and the six attempt/adapter
// FRs. Every other fixture-kind id belongs to another chapter PR.
var intentOwnedIDs = []string{
	"FR-101", "FR-102", "FR-103", "FR-104", "FR-105", "FR-106",
	"FR-201", "FR-202", "FR-203", "FR-204", "FR-205", "FR-206",
}

// TestIntentChapterNaming pins the chapter's naming convention: every
// fixture is prefixed int- (the intents/attempts/adapters chapter's area)
// and kebab-case throughout.
func TestIntentChapterNaming(t *testing.T) {
	re := regexp.MustCompile(`^int-[a-z0-9-]+$`)
	for _, f := range Intents() {
		if !re.MatchString(f.Name) {
			t.Errorf("fixture name %q does not follow the chapter convention (int-behavior, kebab-case)", f.Name)
		}
	}
}

// intentClass is a fixture's happy/boundary/adversarial nature: envelope
// fixtures carry it in type; verb fixtures carry "verb" there and the class
// in the class field.
func intentClass(f fixture) string {
	if f.Type == "verb" {
		return f.Class
	}
	return f.Type
}

// TestIntentFixtureTypes pins the fixture class: every chapter fixture
// declares happy, boundary or adversarial — verb-level fixtures in the
// class field (their type is occupied by "verb"), envelope fixtures in
// type.
func TestIntentFixtureTypes(t *testing.T) {
	for _, f := range Intents() {
		switch intentClass(f) {
		case "happy", "boundary", "adversarial":
		default:
			t.Errorf("fixture %s carries class %q; want happy, boundary or adversarial", f.Name, intentClass(f))
		}
	}
}

// TestIntentFixtureMapsRequirements extends the corpus-wide mapping gate to
// the chapter: a fixture that maps no requirement id is invisible to the
// coverage report — a suite bug, caught at generation time.
func TestIntentFixtureMapsRequirements(t *testing.T) {
	for _, f := range Intents() {
		if len(f.Requirements) == 0 {
			t.Errorf("fixture %s maps no requirement id", f.Name)
		}
	}
}

// TestIntentChapterOwnsCoverageBar is AC-3 for the chapter: every owned id
// has at least three fixtures in the merged corpus, spanning at least two
// of the three classes among the chapter's own fixtures (pre-existing
// corpus fixtures carry no type).
func TestIntentChapterOwnsCoverageBar(t *testing.T) {
	for _, id := range intentOwnedIDs {
		total, classed := map[string]bool{}, map[string]bool{}
		for _, f := range allCorpus() {
			for _, rid := range f.Requirements {
				if rid != id {
					continue
				}
				total[f.Name] = true
				switch intentClass(f) {
				case "happy", "boundary", "adversarial":
					classed[intentClass(f)] = true
				}
			}
		}
		if len(total) < 3 {
			t.Errorf("%s has %d fixtures; the coverage bar wants at least 3", id, len(total))
		}
		if len(classed) < 2 {
			t.Errorf("%s is covered by %d fixture classes among the chapter's fixtures; want at least 2 of happy/boundary/adversarial", id, len(classed))
		}
	}
}

// TestIntentVerbSurfaces pins the verb-fixture shape: verbs come from the
// closed agent-facing registry (Article X), every invocation names a caller
// identity, and the verb-level fixtures carry no ledger input envelope of
// their own — verb fixtures are judged in-process.
func TestIntentVerbSurfaces(t *testing.T) {
	for _, f := range Intents() {
		if f.Type != "verb" {
			continue
		}
		verb, _ := f.Invocation["verb"].(string)
		if !allowedVerbs[verb] {
			t.Errorf("fixture %s invokes verb %q, which is not one of the eight closed verbs", f.Name, verb)
		}
		caller, _ := f.Invocation["caller"].(string)
		if caller == "" {
			t.Errorf("fixture %s carries no caller identity", f.Name)
		}
		if f.Input != nil {
			t.Errorf("verb fixture %s carries a ledger input envelope; verb fixtures are judged in-process", f.Name)
		}
	}
}

// allowedVerbs is the closed verb registry (Article X) the chapter's verb
// fixtures may drive.
var allowedVerbs = map[string]bool{
	"intend": true, "adopt": true, "claim": true, "verify": true,
	"compare": true, "admit": true, "revoke": true, "why": true,
}

// TestLeaseLifecycleCovered pins the D-26 flag matrix: grant at intend,
// renew, release, break (authorized and unauthorized), expiry-regrant and
// the unprotected-path refusal are all present by name — the lifecycle the
// spec names must not silently shrink to a single grant fixture.
func TestLeaseLifecycleCovered(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Intents() {
		byName[f.Name] = f
	}
	want := map[string]string{
		"int-lease-granted":            "grant at intend (--lease)",
		"int-lease-renew":              "renew (D-26 --renew)",
		"int-lease-release":            "release (D-26 --release)",
		"int-lease-expired-regrant":    "expiry frees the path",
		"int-lease-break-authorized":   "break by the breakable_by role",
		"int-lease-break-unauthorized": "break refused without the role",
		"int-lease-unprotected-path":   "lease refused off a protected class",
		"int-lease-conflict":           "second holder refused",
	}
	for name, what := range want {
		f, ok := byName[name]
		if !ok {
			t.Errorf("lease lifecycle: %s (%s) missing from the chapter", name, what)
			continue
		}
		if verb, _ := f.Invocation["verb"].(string); verb != "intend" {
			t.Errorf("lease lifecycle: %s must be an intend verb fixture", name)
		}
	}
}

// TestClaimLeaseEnforcement pins FR-104's letter: the rejection fixtures
// for claiming a lease-protected path without holding the lease assert the
// error and name the holder and expiry in the output — a bare error code is
// not the law's wording.
func TestClaimLeaseEnforcement(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Intents() {
		byName[f.Name] = f
	}
	for _, name := range []string{"int-claim-lease-missing", "int-claim-lease-held-by-other"} {
		f, ok := byName[name]
		if !ok {
			t.Errorf("FR-104: fixture %s missing from the chapter", name)
			continue
		}
		if f.Expect["error"] != "E_LEASE_HELD" {
			t.Errorf("fixture %s should expect E_LEASE_HELD, got %v", name, f.Expect["error"])
		}
		sub, _ := f.Expect["contains"].([]string)
		if len(sub) == 0 {
			t.Errorf("fixture %s must assert the holder/expiry naming (FR-104)", name)
		}
	}
}

// TestHostKindsCovered pins the adapter contract's refusal side: the
// codex-cloud adopt (expected failure naming T-61), the unknown host kind,
// and the unshared-object-store rejection are all present by name.
func TestHostKindsCovered(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Intents() {
		byName[f.Name] = f
	}
	want := map[string]string{
		"int-adopt-host-codex-cloud":  "T-61",
		"int-adopt-host-unknown":      "closed five-kind set",
		"int-adopt-host-foreign-repo": "object store",
	}
	for name, marker := range want {
		f, ok := byName[name]
		if !ok {
			t.Errorf("host adapter contract: fixture %s missing from the chapter", name)
			continue
		}
		if !strings.Contains(f.Description, marker) {
			t.Errorf("fixture %s: description must name %q", name, marker)
		}
	}
}

// TestFromClaimExpectedFailure pins FR-205's declaration: the from-claim
// fixture exists and its description names the implementing task (T-53) —
// the expected-failure declaration lives in requirements.yaml, the
// description, or both.
func TestFromClaimExpectedFailure(t *testing.T) {
	for _, f := range Intents() {
		if f.Name != "int-adopt-from-claim" {
			continue
		}
		if !strings.Contains(f.Description, "T-53") {
			t.Errorf("int-adopt-from-claim must name the implementing task T-53 in its description")
		}
		return
	}
	t.Errorf("int-adopt-from-claim missing from the chapter")
}

// TestCodexCloudExpectedFailure pins the T-61 declaration: the codex-cloud
// adopt fixture drives a host that does not exist yet, so the chapter must
// declare it an expected failure naming T-61 (the implementing task) — a
// red run stays meaningful instead of reading as a suite bug.
func TestCodexCloudExpectedFailure(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Intents() {
		byName[f.Name] = f
	}
	f, ok := byName["int-adopt-host-codex-cloud"]
	if !ok {
		t.Fatalf("int-adopt-host-codex-cloud missing from the chapter")
	}
	if !strings.Contains(f.Description, "T-61") {
		t.Errorf("int-adopt-host-codex-cloud: description must name T-61")
	}
	if code, _ := f.Expect["error"].(string); code != "E_HOST_UNREACHABLE" {
		t.Errorf("int-adopt-host-codex-cloud should expect today's E_HOST_UNREACHABLE verdict, got %v", f.Expect["error"])
	}
}

// TestWorkspaceTreeShape pins the real-tree bridge: the verb harness's
// scaffolded workspace (README.md with fixed bytes) has a deterministic git
// tree digest that the seeded attempts and adopt outputs bake in — it must
// look like a real git tree digest, or every claim-level verb fixture would
// be judging against a synthetic tree no git repo can produce.
func TestWorkspaceTreeShape(t *testing.T) {
	if len(verbWorkspaceTree) != 40 {
		t.Errorf("verbWorkspaceTree %q is not a 40-hex git tree digest", verbWorkspaceTree)
	}
	for _, c := range verbWorkspaceTree {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			t.Errorf("verbWorkspaceTree %q is not lowercase hex", verbWorkspaceTree)
			break
		}
	}
}

// TestPinnedClockFixtures pins the deterministic-clock rule: the verb
// fixtures that judge expiry and TTL behavior carry the chapter's pinned
// clock, so JIV_NOW makes their verdicts reproducible.
func TestPinnedClockFixtures(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Intents() {
		byName[f.Name] = f
	}
	for _, name := range []string{"int-lease-expired-regrant", "int-claim-lease-expired", "int-advice-history-lost", "int-advice-history-revoked"} {
		f, ok := byName[name]
		if !ok {
			t.Errorf("fixture %s missing from the chapter", name)
			continue
		}
		if f.Now != chapterNow {
			t.Errorf("fixture %s carries now=%q; the chapter's pinned clock is %s", name, f.Now, chapterNow)
		}
	}
}
