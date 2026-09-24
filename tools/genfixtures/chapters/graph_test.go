package chapters

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// The graph chapter's contract tests. They pin the chapter's shape — naming,
// classes, the coverage bar for the ids the chapter owns, the five state
// machines, the D-20 digest kinds, and the NFR-06 boundary pairs —
// independently of any single fixture, so the chapter can grow without the
// contract drifting. Tests before code (repo rule): this file landed and
// failed before the builders in graph.go existed.

// mergedCorpus is every fixture the generator emits: the design chapter's
// corpus (the original 36 plus the skeleton's samples) and the graph
// chapter's fixtures. The per-invariant report and the coverage matrix see
// exactly this set.
func mergedCorpus() []fixture {
	return append(Design(), Graph()...)
}

// ownedIDs are the requirement ids the graph chapter fills the coverage bar
// for (AC-3): the eight G-invariants, the NFR-06 size bounds, and ART-II's
// references-by-digest-and-kind rule. Every other fixture-kind id belongs
// to a later chapter PR.
var ownedIDs = []string{
	"G-1", "G-2", "G-3", "G-4", "G-5", "G-6", "G-7", "G-8",
	"NFR-06", "ART-II",
}

// TestGraphChapterNaming pins the fixture naming convention the later
// chapter files copy: kebab-case, prefixed by the rule under test —
// g1..g8 for the graph invariants, sm- for state-machine transitions,
// dm- for data-model rules.
func TestGraphChapterNaming(t *testing.T) {
	re := regexp.MustCompile(`^(g[1-8]|sm|dm)-[a-z0-9-]+$`)
	for _, f := range Graph() {
		if !re.MatchString(f.Name) {
			t.Errorf("fixture name %q does not follow the chapter convention (area-behavior, kebab-case)", f.Name)
		}
	}
}

// TestGraphFixtureTypes pins the fixture class: every chapter fixture
// declares happy, boundary or adversarial — the three classes the coverage
// bar spans per requirement.
func TestGraphFixtureTypes(t *testing.T) {
	for _, f := range Graph() {
		switch f.Type {
		case "happy", "boundary", "adversarial":
		default:
			t.Errorf("fixture %s carries type %q; want happy, boundary or adversarial", f.Name, f.Type)
		}
	}
}

// TestGraphFixtureMapsRequirements extends the corpus-wide mapping gate to
// the chapter: a fixture that maps no requirement id is invisible to the
// coverage report — a suite bug, caught at generation time.
func TestGraphFixtureMapsRequirements(t *testing.T) {
	for _, f := range Graph() {
		if len(f.Requirements) == 0 {
			t.Errorf("fixture %s maps no requirement id", f.Name)
		}
	}
}

// TestChapterOwnsCoverageBar is AC-3 for the chapter: every owned id has at
// least three fixtures in the merged corpus, spanning at least two of the
// three classes among the chapter's own fixtures (the pre-existing corpus
// carries no type).
func TestChapterOwnsCoverageBar(t *testing.T) {
	for _, id := range ownedIDs {
		total, classed := map[string]bool{}, map[string]bool{}
		for _, f := range mergedCorpus() {
			for _, rid := range f.Requirements {
				if rid != id {
					continue
				}
				total[f.Name] = true
				if f.Type != "" {
					classed[f.Type] = true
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

// stateMachines is the six transition machines the fixtures pin, with one
// legal and one illegal transition fixture each (the admission machine's
// illegal transition doubles as the G-4 re-admission case).
var stateMachines = map[string]struct {
	legal   string
	illegal string
}{
	"intent":    {"sm-intent-close-event", "sm-intent-fulfilled-then-attempt"},
	"attempt":   {"sm-attempt-release-event", "sm-attempt-after-close"},
	"claim":     {"sm-claim-revert-transition", "sm-claim-supersede-dangling"},
	"admission": {"sm-admission-route-decision", "g4-re-admission-after-revocation"},
	"lease":     {"sm-lease-release-then-regrant", "sm-lease-conflict-active"},
	"receipt":   {"sm-receipt-timeout-state", "sm-receipt-state-unknown"},
}

// TestStateMachinesCovered pins the transition fixtures: each machine has
// its legal transition accepted and its illegal transition rejected with a
// named error, both present in the chapter by name.
func TestStateMachinesCovered(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Graph() {
		byName[f.Name] = f
	}
	for machine, want := range stateMachines {
		for _, name := range []string{want.legal, want.illegal} {
			f, ok := byName[name]
			if !ok {
				t.Errorf("state machine %s: transition fixture %s missing from the chapter", machine, name)
				continue
			}
			isLegal := f.Expect["ok"] == true
			if name == want.legal && !isLegal {
				t.Errorf("state machine %s: %s should be the legal transition", machine, name)
			}
			if name == want.illegal && isLegal {
				t.Errorf("state machine %s: %s should be the illegal transition", machine, name)
			}
		}
	}
}

// digestKindsFromFixture decodes the fixture's input envelope and walks the
// statement, collecting every {kind, value} digest kind it references.
func digestKindsFromFixture(t *testing.T, f fixture) map[string]bool {
	t.Helper()
	payload, ok := f.Input["payload"].(string)
	if !ok {
		t.Fatalf("fixture %s: input carries no payload string", f.Name)
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatalf("fixture %s: %v", f.Name, err)
	}
	kinds := map[string]bool{}
	var stmt M
	if err := json.Unmarshal(raw, &stmt); err != nil {
		return kinds // payloads that are not JSON carry no digest kinds by construction
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			if k, ok := x["kind"].(string); ok {
				if _, isValue := x["value"]; isValue {
					kinds[k] = true
				}
			}
			// the compact digest form names the kind as its key: {"git-tree-sha1": "<hex>"}
			for k, v := range x {
				if _, isStr := v.(string); !isStr {
					continue
				}
				if k == "sha256" || k == "blake3" || strings.HasPrefix(k, "git-") {
					kinds[k] = true
				}
			}
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(stmt)
	return kinds
}

// TestDigestKindsCovered pins D-20: every digest kind of the closed list
// appears in some chapter fixture, so the corpus exercises the whole enum —
// accepted and rejected kinds alike.
func TestDigestKindsCovered(t *testing.T) {
	want := []string{
		"git-tree-sha1", "git-tree-sha256", "git-commit-sha1",
		"git-commit-sha256", "sha256", "blake3",
	}
	have := map[string]bool{}
	for _, f := range Graph() {
		for k := range digestKindsFromFixture(t, f) {
			have[k] = true
		}
	}
	for _, k := range want {
		if !have[k] {
			t.Errorf("no chapter fixture references digest kind %s (D-20's closed list)", k)
		}
	}
}

// TestEventOfKindsCovered pins D-06: the event-v0 of-edge resolves attempt,
// intent and lease nodes — all three kinds appear across the chapter's
// event fixtures, legal and illegal alike.
func TestEventOfKindsCovered(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Graph() {
		byName[f.Name] = f
	}
	want := map[string][]string{
		"attempt": {"sm-attempt-release-event", "dm-event-of-kind-mismatch"},
		"intent":  {"sm-intent-close-event", "dm-event-of-intent-mismatch"},
		"lease":   {"sm-lease-expire-event", "dm-event-of-kind-claim"},
	}
	for kind, names := range want {
		for _, n := range names {
			f, ok := byName[n]
			if !ok {
				t.Errorf("event of-kind %s: fixture %s missing from the chapter", kind, n)
				continue
			}
			if !strings.Contains(f.Description, "of "+kind) && !strings.Contains(f.Description, kind) {
				t.Errorf("fixture %s should exercise the event of-kind %s; description does not name it", n, kind)
			}
		}
	}
}

// TestSizeBoundaryPairs pins NFR-06's off-by-one semantics: for each bounded
// kind, an at-the-limit fixture is accepted and a one-byte-over fixture is
// rejected with E_SIZE — the bounds are > limits, and a fixture pair is the
// only way to pin that.
func TestSizeBoundaryPairs(t *testing.T) {
	pairs := map[string][2]string{
		"event":   {"dm-size-event-at-bound", "dm-size-event-over-bound"},
		"receipt": {"dm-size-receipt-at-bound", "dm-size-receipt-over-bound"},
		"claim":   {"dm-size-claim-at-bound", "dm-size-claim-over-bound"},
	}
	byName := map[string]fixture{}
	for _, f := range Graph() {
		byName[f.Name] = f
	}
	for kind, pair := range pairs {
		at, over := pair[0], pair[1]
		atFx, atOK := byName[at]
		overFx, overOK := byName[over]
		if !atOK {
			t.Errorf("NFR-06 %s: at-bound fixture %s missing", kind, at)
		} else if atFx.Expect["ok"] != true {
			t.Errorf("NFR-06 %s: %s should sit at the limit and be accepted", kind, at)
		}
		if !overOK {
			t.Errorf("NFR-06 %s: over-bound fixture %s missing", kind, over)
		} else if atFx.Expect["ok"] == true && overFx.Expect["error"] != "E_SIZE" {
			t.Errorf("NFR-06 %s: %s should expect E_SIZE, got %v", kind, over, overFx.Expect["error"])
		}
	}
}
