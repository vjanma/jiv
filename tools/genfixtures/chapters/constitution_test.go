package chapters

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"testing"
)

// The constitution chapter's contract tests. They pin the chapter's shape —
// naming, classes, the coverage bar for the articles the chapter owns, the
// by-construction self-verification law, fail-closed's named errors, and the
// Article XII expected-failure declarations — independently of any single
// fixture, so the chapter can grow without the contract drifting. Tests
// before code (repo rule, Article IX): this file landed and failed before
// the builders in constitution.go existed.

// constitutionCorpus is the corpus the generator emits plus the
// constitution chapter's own fixtures — the set the coverage bar and the
// expected-failure declarations are checked over.
func constitutionCorpus() []fixture {
	return append(mergedCorpus(), Constitution()...)
}

// ownedArticles are the requirement ids the constitution chapter fills the
// coverage bar for (AC-3): the fixture-kind articles. Articles IX and XI are
// process-kind law (Article IX's test-first rule, Article XI's benchmarking
// rule) — they are excluded from the report's fixture sections, never
// silently missing, and no fixture may map them.
var ownedArticles = []string{
	"ART-I", "ART-II", "ART-III", "ART-IV", "ART-V", "ART-VI",
	"ART-VII", "ART-VIII", "ART-X", "ART-XII",
}

// processArticles are the constitution's process-kind ids: excluded from
// fixture coverage by their kind, so the excluded section is the honest
// place they appear.
var processArticles = []string{"ART-IX", "ART-XI"}

// TestConstitutionChapterNaming pins the chapter's naming convention: the
// article under test, then the behavior, kebab-case (art4-self-verify-…).
func TestConstitutionChapterNaming(t *testing.T) {
	re := regexp.MustCompile(`^art(1[0-2]|[1-9])-[a-z0-9-]+$`)
	for _, f := range Constitution() {
		if !re.MatchString(f.Name) {
			t.Errorf("fixture name %q does not follow the chapter convention (art<n>-behavior, kebab-case)", f.Name)
		}
	}
}

// TestConstitutionFixtureTypes pins the fixture class: every chapter fixture
// declares happy, boundary, adversarial — or verb, the registry surface class
// the why.go precedent uses (the runner dispatches on it).
func TestConstitutionFixtureTypes(t *testing.T) {
	for _, f := range Constitution() {
		switch f.Type {
		case "happy", "boundary", "adversarial", "verb":
		default:
			t.Errorf("fixture %s carries type %q; want happy, boundary, adversarial or verb", f.Name, f.Type)
		}
	}
}

// TestConstitutionFixtureMapsRequirements extends the corpus-wide mapping
// gate to the chapter: a fixture that maps no requirement id is invisible to
// the coverage report — a suite bug, caught at generation time.
func TestConstitutionFixtureMapsRequirements(t *testing.T) {
	for _, f := range Constitution() {
		if len(f.Requirements) == 0 {
			t.Errorf("fixture %s maps no requirement id", f.Name)
		}
	}
}

// TestConstitutionOwnsCoverageBar is AC-3 for the chapter: every owned
// article has at least three fixtures in the merged corpus, spanning at
// least two of the three classes among the chapter's own fixtures.
// ART-VI is the one exception: its fixtures are all registry-level vectors
// (Type verb, the why.go precedent the runner dispatches on), so the
// accept/refuse diversity lives in the invocation space instead — the
// chapter carries the accept half (json-in-json-out) and both refuse
// halves (unknown input field, unknown verb).
func TestConstitutionOwnsCoverageBar(t *testing.T) {
	for _, id := range ownedArticles {
		total, classed := map[string]bool{}, map[string]bool{}
		for _, f := range constitutionCorpus() {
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
		if id != "ART-VI" && len(classed) < 2 {
			t.Errorf("%s is covered by %d fixture classes among the chapter's fixtures; want at least 2 of happy/boundary/adversarial", id, len(classed))
		}
	}
}

// TestProcessArticlesNotFixtureMapped pins the honest exclusion of the
// process articles: no fixture anywhere in the corpus maps ART-IX or
// ART-XI — they appear in the report's excluded section by kind, and a
// fixture pretending to test them would lie.
func TestProcessArticlesNotFixtureMapped(t *testing.T) {
	for _, f := range constitutionCorpus() {
		for _, rid := range f.Requirements {
			for _, pid := range processArticles {
				if rid == pid {
					t.Errorf("fixture %s maps %s; process-kind articles are excluded, not fixture-mapped", f.Name, rid)
				}
			}
		}
	}
}

// TestTraceFixturesDeclareExpectedFailure pins Decision 2's machinery for
// Article XII: capture-by-default is the locked reading, the draft's
// allowlist reading is what the binary implements, so every trace fixture —
// a fixture carrying a trace field and expecting acceptance — declares an
// expected_failure whose reason names the schema-extension gap. A trace
// fixture without the declaration would turn a red binary run into a suite
// bug; a declaration anywhere else (no trace field, no Article XII) would
// excuse an ordinary failure.
func TestTraceFixturesDeclareExpectedFailure(t *testing.T) {
	for _, f := range Constitution() {
		mapsXII := false
		for _, id := range f.Requirements {
			if id == "ART-XII" {
				mapsXII = true
			}
		}
		if f.ExpectedFailure != nil {
			if !mapsXII {
				t.Errorf("fixture %s declares an expected_failure but does not map ART-XII", f.Name)
			}
			if f.ExpectedFailure.Reason == "" || f.ExpectedFailure.Task == "" {
				t.Errorf("fixture %s: expected_failure must name the reason and the implementing task", f.Name)
			}
			continue
		}
		// No declaration: the fixture must not silently depend on one. A
		// trace field is declared by name; scan the input statement's
		// predicate for the trace keys the chapter uses.
		if mapsXII && f.Type == "happy" && carriesTraceField(t, f) {
			t.Errorf("fixture %s carries a trace field and expects acceptance but declares no expected_failure; today's binary rejects trace fields (E_SCHEMA)", f.Name)
		}
	}
}

// carriesTraceField reports whether the fixture's input statement predicate
// carries one of the chapter's trace field names (session, reasoning,
// trace) — the fields the capture-by-default reading adds and the draft's
// schemas reject.
func carriesTraceField(t *testing.T, f fixture) bool {
	t.Helper()
	if f.Input == nil {
		return false
	}
	b, err := json.Marshal(f.Input)
	if err != nil {
		t.Fatalf("fixture %s: unreadable input: %v", f.Name, err)
	}
	var env struct {
		Payload string `json:"payload"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatalf("fixture %s: unreadable input: %v", f.Name, err)
	}
	raw, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		t.Fatalf("fixture %s: %v", f.Name, err)
	}
	var stmt struct {
		Predicate map[string]json.RawMessage `json:"predicate"`
	}
	if err := json.Unmarshal(raw, &stmt); err != nil {
		return false
	}
	for _, k := range []string{"session", "reasoning", "trace"} {
		if _, ok := stmt.Predicate[k]; ok {
			return true
		}
	}
	return false
}

// TestSelfVerifyByConstruction pins Article IV's strongest reading by name:
// the producer-verifies rejection and the policy-cannot-remove case both
// exist in the chapter, so removing either breaks the by-construction law.
func TestSelfVerifyByConstruction(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Constitution() {
		byName[f.Name] = f
	}
	for _, name := range []string{"art4-self-verify-rejected", "art4-policy-cannot-remove"} {
		f, ok := byName[name]
		if !ok {
			t.Errorf("Article IV: fixture %s missing from the chapter", name)
			continue
		}
		if f.Expect["error"] != "E_SELF_VERIFY" {
			t.Errorf("Article IV: %s should expect E_SELF_VERIFY, got %v", name, f.Expect["error"])
		}
	}
}

// TestFailClosedNamesItsErrors pins Article VII's rejected half: every
// chapter fixture that expects a rejection names the error code — fail
// closed means named errors, never silent or best-effort behavior.
func TestFailClosedNamesItsErrors(t *testing.T) {
	for _, f := range Constitution() {
		if f.Expect["ok"] == false && f.Expect["error"] == "" {
			t.Errorf("fixture %s expects a rejection without a named error; Article VII rejects with a named error", f.Name)
		}
	}
}

// TestVerbFixturesCarryInvocation pins the chapter's verb-level fixtures
// (Article VI's one-action-model vectors): they carry an invocation and no
// ledger envelope, and map ART-VI — the one registry the three surfaces
// delegate to.
func TestVerbFixturesCarryInvocation(t *testing.T) {
	for _, f := range Constitution() {
		if f.Type != "verb" {
			continue
		}
		if f.Invocation == nil {
			t.Errorf("verb fixture %s carries no invocation", f.Name)
		}
		if f.Input != nil || len(f.Ledger) > 0 {
			t.Errorf("verb fixture %s carries an envelope; verb fixtures are judged through the registry", f.Name)
		}
		mapsVI := false
		for _, id := range f.Requirements {
			if id == "ART-VI" {
				mapsVI = true
			}
		}
		if !mapsVI {
			t.Errorf("verb fixture %s does not map ART-VI", f.Name)
		}
	}
}

// TestSmallVocabularyPinned pins Article X's two closed sets by name: the
// ninth-verb refusal and the eleventh-rule-kind refusal both exist in the
// chapter.
func TestSmallVocabularyPinned(t *testing.T) {
	byName := map[string]fixture{}
	for _, f := range Constitution() {
		byName[f.Name] = f
	}
	if f, ok := byName["art10-unknown-verb"]; !ok {
		t.Errorf("Article X: fixture art10-unknown-verb missing from the chapter")
	} else if f.Expect["error"] != "E_UNKNOWN_VERB" {
		t.Errorf("Article X: art10-unknown-verb should expect E_UNKNOWN_VERB, got %v", f.Expect["error"])
	}
	if f, ok := byName["art10-rule-kind-unknown"]; !ok {
		t.Errorf("Article X: fixture art10-rule-kind-unknown missing from the chapter")
	} else if f.Expect["error"] != "E_SCHEMA" {
		t.Errorf("Article X: art10-rule-kind-unknown should expect E_SCHEMA, got %v", f.Expect["error"])
	}
}
