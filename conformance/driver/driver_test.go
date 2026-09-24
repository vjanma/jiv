package driver

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Paths to the real corpus, relative to this package.
const (
	corpusDir        = "../../fixtures/conformance"
	requirementsPath = "../../requirements.yaml"
)

// writeExecutable writes an executable script and returns its path.
func writeExecutable(t *testing.T, dir, name, script string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// stubBinary accepts no fixtures: init succeeds (the harness contract — the
// runner needs a workspace to drive the binary in) and every verb exits 1
// with E_NOT_IMPLEMENTED.
const stubBinary = `#!/bin/sh
case "$1" in
	init) echo '{}'; exit 0 ;;
esac
printf '{"code":"E_NOT_IMPLEMENTED"}'
exit 1
`

// fakeBinary emulates the jiv CLI contract for the genesis and seeded
// flows: init and version succeed, admin append-envelope accepts every
// envelope, intend echoes a record (or returns E_SCHEMA when the input
// carries the marker field "bad").
const fakeBinary = `#!/bin/sh
case "$1" in
	init) echo '{}'; exit 0 ;;
	version) echo '{"jiv":"v0","spec":"draft 0.2","build":"fake"}'; exit 0 ;;
	admin)
		if [ "$2" = "append-envelope" ]; then
			cat > /dev/null
			printf '{"node_id":"sha256:seeded","kind":"intent","seq":1,"seeded":true,"raw":false}'
			exit 0
		fi
		;;
	intend)
		input=$(cat)
		case "$input" in
			*bad*) printf '{"code":"E_SCHEMA","message":"x"}'; exit 1 ;;
			*) printf '{"intent":"sha256:abc","created":"2026-09-03T12:00:00Z"}'; exit 0 ;;
		esac
		;;
esac
printf '{"code":"E_UNKNOWN_VERB"}'
exit 1
`

// minimalRequirementsYAML is the smallest valid requirements file for the
// driver tests.
const minimalRequirementsYAML = `requirements:
  - id: G-7
    family: invariant
    chapter: design
    locator: "Part III § design · G-7"
    quote: "The prev chain of each ledger is unbroken and each node's stored digest equals the digest of its canonical bytes (NFR-03)."
    keyword: imperative
    class: must
    kind: fixture
    fixtures: []
  - id: VC-1
    family: verb-contract
    chapter: contracts
    locator: "Part III § contracts · intend"
    quote: "jiv intend | goal, footprint[], external[]?, parent?, constraints? | {intent, advice: {overlapping[], history[], tier, leases[]}} | E_FOOTPRINT_EMPTY, E_PARENT_CLOSED"
    keyword: imperative
    class: must
    kind: fixture
    fixtures: []
  - id: FR-504
    family: functional
    chapter: requirements
    locator: "Part II § requirements · FR-504"
    quote: "If the durable line's tree digest differs from the claim's base tree digest at evaluation time, then the system shall mark the claim stale."
    keyword: shall
    class: must
    kind: fixture
    fixtures: []
    expected_failure:
      reason: "binary returns E_STALE; C-5 default is the conformant verdict"
      task: "T-21"
waivers: []
`

// genesisFixture writes a ledger:null genesis intent fixture. The payload is
// a base64 in-toto statement (the real fixture shape); its signature is
// irrelevant to the genesis flow, which the binary under test re-signs.
func genesisFixture(t *testing.T, dir, name string, reqs []string, expect, predicate string) {
	t.Helper()
	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"predicateType": "https://jiv.dev/intent/v0",
		"predicate":     json.RawMessage(predicate),
	}
	payload, err := json.Marshal(stmt)
	if err != nil {
		t.Fatal(err)
	}
	fx := map[string]any{
		"name":         name,
		"description":  "driver test fixture",
		"requirements": reqs,
		"expect":       json.RawMessage(expect),
		"keys":         map[string]string{"user:fixture@jiv.dev": "4u+P98J+deSU+2jPaw5MgIg27m70L8DA7AS4skF7ekA="},
		"now":          "2026-09-03T12:00:00Z",
		"ledger":       nil,
		"input": map[string]any{
			"payloadType": "application/vnd.in-toto+json",
			"payload":     base64.StdEncoding.EncodeToString(payload),
			"signatures":  []any{},
		},
	}
	b, err := json.Marshal(fx)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// fmtEnvelope builds a DSSE envelope JSON object around a statement payload,
// base64-encoding the payload as real fixtures do.
func fmtEnvelope(payload []byte) string {
	env := map[string]any{
		"payloadType": "application/vnd.in-toto+json",
		"payload":     base64.StdEncoding.EncodeToString(payload),
		"signatures":  []any{},
	}
	b, err := json.Marshal(env)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func writeRequirements(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "requirements.yaml")
	if err := os.WriteFile(p, []byte(minimalRequirementsYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestTeethAgainstStubBinary is AC-2: against a stub binary that accepts
// nothing, no fixture passes, and the stub is genuinely attempted (an
// all-excluded run would make the assertion vacuous).
func TestTeethAgainstStubBinary(t *testing.T) {
	dir := t.TempDir()
	stub := writeExecutable(t, dir, "jiv-stub", stubBinary)
	rep, err := Run(Options{Bin: stub, FixturesDir: corpusDir, RequirementsPath: requirementsPath})
	if err != nil {
		t.Fatalf("harness error: %v", err)
	}
	if rep.Summary.Pass != 0 {
		t.Fatalf("stub passed %d fixtures; the runner is not discriminating", rep.Summary.Pass)
	}
	if rep.Summary.Fail == 0 {
		t.Fatalf("stub attempted no fixtures; corpus is entirely excluded, teeth are vacuous")
	}
	for _, row := range rep.Requirements {
		for _, fx := range row.Fixtures {
			if fx.Verdict == VerdictPass {
				t.Errorf("fixture %s passed against the stub", fx.Name)
			}
		}
	}
}

// TestCorpusMapsRequirements: every fixture in the corpus maps at least one
// requirement id, and every mapped id exists in requirements.yaml.
func TestCorpusMapsRequirements(t *testing.T) {
	reqs, errs := LoadRequirements(requirementsPath)
	if len(errs) > 0 {
		t.Fatalf("requirements.yaml invalid: %v", errs)
	}
	fixtures, err := LoadFixtures(corpusDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(fixtures) == 0 {
		t.Fatal("no fixtures loaded")
	}
	for _, f := range fixtures {
		if len(f.Requirements) == 0 {
			t.Errorf("fixture %s maps no requirement id", f.Name)
			continue
		}
		for _, id := range f.Requirements {
			if _, ok := reqs.ByID(id); !ok {
				t.Errorf("fixture %s maps unknown requirement id %s", f.Name, id)
			}
		}
	}
}

// TestDriverGenesisFlowAgainstFakeBinary proves the loop end to end on a
// controlled binary: scaffold, key install, translate, run, judge, report.
func TestDriverGenesisFlowAgainstFakeBinary(t *testing.T) {
	dir := t.TempDir()
	bin := writeExecutable(t, dir, "jiv-fake", fakeBinary)
	fxDir := filepath.Join(dir, "fixtures")
	if err := os.MkdirAll(fxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	genesisFixture(t, fxDir, "fake-genesis-valid",
		[]string{"G-7"}, `{"ok": true}`, `{"goal":"g","footprint":["src/**"],"external":[],"principal":"user:fixture@jiv.dev","created":"2026-09-03T10:00:00Z","prev":null}`)
	genesisFixture(t, fxDir, "fake-genesis-schema",
		[]string{"VC-1"}, `{"ok": false, "error": "E_SCHEMA"}`, `{"goal":"g","footprint":["src/**"],"external":[],"principal":"user:fixture@jiv.dev","created":"2026-09-03T10:00:00Z","prev":null,"bad":1}`)
	reqs := writeRequirements(t, dir)

	rep, err := Run(Options{Bin: bin, FixturesDir: fxDir, RequirementsPath: reqs})
	if err != nil {
		t.Fatalf("harness error: %v", err)
	}
	if rep.Summary.Pass != 2 || rep.Summary.Fail != 0 {
		t.Fatalf("want 2 pass / 0 fail, got %+v", rep.Summary)
	}
	if rep.BinaryVersion["jiv"] != "v0" {
		t.Errorf("binary_version not captured: %v", rep.BinaryVersion)
	}
	if rep.ExitCode() != 0 {
		t.Errorf("ExitCode() = %d, want 0", rep.ExitCode())
	}
}

// intentStatementPayload builds an intent in-toto statement for the driver
// tests; the fake binary ignores signatures, the driver reads only the
// predicate fields.
func intentStatementPayload(goal, parent string) []byte {
	pred := map[string]any{
		"goal":      goal,
		"footprint": []any{"src/**"},
		"external":  []any{},
		"principal": "user:fixture@jiv.dev",
		"created":   "2026-09-03T10:00:00Z",
	}
	if parent != "" {
		pred["parent"] = parent
	}
	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"predicateType": "https://jiv.dev/intent/v0",
		"predicate":     pred,
	}
	b, err := json.Marshal(stmt)
	if err != nil {
		panic(err)
	}
	return b
}

// seededFixture writes a fixture with a two-envelope ledger prefix; the
// input is a child intent naming a parent, so the seeded flow exercises an
// edge into the prefix.
func seededFixture(t *testing.T, dir, name string, reqs []string, expect string) {
	t.Helper()
	envelope := func(goal string) json.RawMessage {
		return json.RawMessage(fmtEnvelope(intentStatementPayload(goal, "")))
	}
	input := fmtEnvelope(intentStatementPayload("child goal", "sha256:"+strings.Repeat("ab", 32)))
	fx := map[string]any{
		"name":         name,
		"description":  "driver seeded-flow test fixture",
		"requirements": reqs,
		"expect":       json.RawMessage(expect),
		"keys":         map[string]string{"user:fixture@jiv.dev": "4u+P98J+deSU+2jPaw5MgIg27m70L8DA7AS4skF7ekA="},
		"now":          "2026-09-03T12:00:00Z",
		"ledger":       []json.RawMessage{envelope("seed a"), envelope("seed b")},
		"input":        json.RawMessage(input),
	}
	b, err := json.Marshal(fx)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestDriverSeededFlowAgainstFakeBinary: a ledger-prefix fixture is seeded
// through the binary's admin append-envelope and then driven — the first
// use of the seed path.
func TestDriverSeededFlowAgainstFakeBinary(t *testing.T) {
	dir := t.TempDir()
	bin := writeExecutable(t, dir, "jiv-fake", fakeBinary)
	fxDir := filepath.Join(dir, "fixtures")
	if err := os.MkdirAll(fxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	seededFixture(t, fxDir, "fake-seeded-child", []string{"G-7"}, `{"ok": true}`)
	reqs := writeRequirements(t, dir)

	rep, err := Run(Options{Bin: bin, FixturesDir: fxDir, RequirementsPath: reqs})
	if err != nil {
		t.Fatalf("harness error: %v", err)
	}
	if rep.Summary.Pass != 1 || rep.Summary.Fail != 0 || rep.Summary.Excluded != 0 {
		t.Fatalf("want 1 pass / 0 fail / 0 excluded, got %+v", rep.Summary)
	}
}

// TestSeedRejectionIsELEDGERSetup: a binary that cannot seed produces the
// E_LEDGER_SETUP setup failure — recorded as a fail (the run is not green)
// whose reason names the setup failure, distinctly from a fixture-verdict
// mismatch.
func TestSeedRejectionIsELEDGERSetup(t *testing.T) {
	dir := t.TempDir()
	bin := writeExecutable(t, dir, "jiv-stub", stubBinary)
	fxDir := filepath.Join(dir, "fixtures")
	if err := os.MkdirAll(fxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	seededFixture(t, fxDir, "fake-seeded-refused", []string{"G-7"}, `{"ok": true}`)
	reqs := writeRequirements(t, dir)

	rep, err := Run(Options{Bin: bin, FixturesDir: fxDir, RequirementsPath: reqs})
	if err != nil {
		t.Fatalf("harness error: %v", err)
	}
	if rep.Summary.Fail != 1 || rep.Summary.Pass != 0 || rep.Summary.Excluded != 0 {
		t.Fatalf("want 1 fail / 0 pass / 0 excluded, got %+v", rep.Summary)
	}
	seen := 0
	for _, row := range rep.Requirements {
		for _, fx := range row.Fixtures {
			seen++
			if !strings.Contains(fx.Reason, "E_LEDGER_SETUP") {
				t.Errorf("seed rejection reason does not name E_LEDGER_SETUP: %s", fx.Reason)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("want 1 fixture row, got %d", seen)
	}
}

// TestExpectedFailureClass: a failing fixture whose requirement declares an
// expected_failure reports expected_failure, not fail, and does not fail the
// run.
func TestExpectedFailureClass(t *testing.T) {
	dir := t.TempDir()
	// The fake binary succeeds on valid input; a fixture expecting rejection
	// therefore fails — and its requirement declares that failure expected.
	bin := writeExecutable(t, dir, "jiv-fake", fakeBinary)
	fxDir := filepath.Join(dir, "fixtures")
	if err := os.MkdirAll(fxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	genesisFixture(t, fxDir, "fake-genesis-rebased",
		[]string{"FR-504"}, `{"ok": false, "error": "E_STALE"}`, `{"goal":"g","footprint":["src/**"],"external":[],"principal":"user:fixture@jiv.dev","created":"2026-09-03T10:00:00Z","prev":null}`)
	reqs := writeRequirements(t, dir)

	rep, err := Run(Options{Bin: bin, FixturesDir: fxDir, RequirementsPath: reqs})
	if err != nil {
		t.Fatalf("harness error: %v", err)
	}
	if rep.Summary.ExpectedFailure != 1 || rep.Summary.Fail != 0 {
		t.Fatalf("want 1 expected_failure / 0 fail, got %+v", rep.Summary)
	}
	if rep.ExitCode() != 0 {
		t.Errorf("expected failures must not fail the run; ExitCode() = %d", rep.ExitCode())
	}
}

// TestJudgeRules covers the verdict table for exit codes and stdout JSON.
func TestJudgeRules(t *testing.T) {
	cases := []struct {
		name   string
		expect Expect
		flow   FlowResult
		want   bool
	}{
		{"ok accepted", Expect{OK: true}, FlowResult{ExitCode: 0, Stdout: []byte(`{"intent":"sha256:x"}`)}, true},
		{"ok but error exit", Expect{OK: true}, FlowResult{ExitCode: 1, Stdout: []byte(`{"code":"E_SCHEMA"}`)}, false},
		{"ok but stdout not json", Expect{OK: true}, FlowResult{ExitCode: 0, Stdout: []byte(`garbage`)}, false},
		{"expected code matches", Expect{OK: false, Error: "E_SCHEMA"}, FlowResult{ExitCode: 1, Stdout: []byte(`{"code":"E_SCHEMA"}`)}, true},
		{"expected code mismatch", Expect{OK: false, Error: "E_SCHEMA"}, FlowResult{ExitCode: 1, Stdout: []byte(`{"code":"E_FOO"}`)}, false},
		{"expected error but accepted", Expect{OK: false, Error: "E_SCHEMA"}, FlowResult{ExitCode: 0, Stdout: []byte(`{"intent":"sha256:x"}`)}, false},
		{"deny exit with matching code", Expect{OK: false, Error: "E_ROUTE"}, FlowResult{ExitCode: 3, Stdout: []byte(`{"code":"E_ROUTE"}`)}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verdict, _ := judge(&Fixture{Expect: tc.expect}, tc.flow)
			got := verdict == VerdictPass
			if got != tc.want {
				t.Errorf("judge = %s, want pass=%v", verdict, tc.want)
			}
		})
	}
}

// TestTranslateIntentStripsRunnerFields: the translated verb input must not
// carry principal/created/prev (the binary owns those), and must keep
// everything else — including fields a conforming binary must reject.
func TestTranslateIntentStripsRunnerFields(t *testing.T) {
	predicate := map[string]any{
		"goal":      "g",
		"footprint": []string{"src/**"},
		"external":  []string{},
		"principal": "user:fixture@jiv.dev",
		"created":   "2026-09-03T10:00:00Z",
		"prev":      nil,
		"bog":       1, // unknown field: the verb must see it to reject it
	}
	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"predicateType": "https://jiv.dev/intent/v0",
		"predicate":     predicate,
	}
	payload, err := json.Marshal(stmt)
	if err != nil {
		t.Fatal(err)
	}
	f := &Fixture{Now: "2026-09-03T12:00:00Z", Input: json.RawMessage(fmtEnvelope(payload))}

	verb, stdin, principal, err := translateIntent(f)
	if err != nil {
		t.Fatal(err)
	}
	if verb != "intend" {
		t.Errorf("verb = %s, want intend", verb)
	}
	if principal != "user:fixture@jiv.dev" {
		t.Errorf("principal = %s", principal)
	}
	var in map[string]any
	if err := json.Unmarshal(stdin, &in); err != nil {
		t.Fatalf("translated input is not JSON: %v", err)
	}
	for _, banned := range []string{"principal", "created", "prev"} {
		if _, ok := in[banned]; ok {
			t.Errorf("translated input carries runner-owned field %q", banned)
		}
	}
	if _, ok := in["bog"]; !ok {
		t.Errorf("unknown payload field was dropped; the verb must see it to reject it")
	}
	if _, ok := in["goal"]; !ok {
		t.Errorf("goal lost in translation")
	}
}

// TestUnmappedRequirementIdIsHarnessError: a fixture mapping an id that does
// not exist in requirements.yaml is a data error (exit 2), never a verdict.
func TestUnmappedRequirementIdIsHarnessError(t *testing.T) {
	dir := t.TempDir()
	bin := writeExecutable(t, dir, "jiv-fake", fakeBinary)
	fxDir := filepath.Join(dir, "fixtures")
	if err := os.MkdirAll(fxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	genesisFixture(t, fxDir, "fake-genesis-typo",
		[]string{"FR-999"}, `{"ok": true}`, `{"goal":"g","footprint":["src/**"],"external":[],"principal":"user:fixture@jiv.dev","created":"2026-09-03T10:00:00Z","prev":null}`)
	reqs := writeRequirements(t, dir)

	_, err := Run(Options{Bin: bin, FixturesDir: fxDir, RequirementsPath: reqs})
	if err == nil {
		t.Fatal("unknown requirement id must be a harness error")
	}
	if !strings.Contains(err.Error(), "FR-999") {
		t.Errorf("error should name the unmapped id: %v", err)
	}
}

// TestByInvariantAggregatesVerdicts (WS10.3): the driver's per-invariant
// aggregation reuses the fixture-declared invariant ids (the same G-n set
// the in-process runner judges) and counts each fixture's verdict under
// every invariant it declares, each fixture counted once regardless of how
// many requirements it maps to. Rows are sorted by invariant id.
func TestByInvariantAggregatesVerdicts(t *testing.T) {
	fixtures := []*Fixture{
		{Name: "a.json", Invariants: []string{"G-7"}},
		{Name: "b.json", Invariants: []string{"G-7", "G-3"}},
		{Name: "c.json", Invariants: []string{"G-3"}},
	}
	verdicts := map[string]Verdict{
		"a.json": VerdictPass,
		"b.json": VerdictPass,
		"c.json": VerdictFail,
	}
	got := ByInvariant(fixtures, verdicts)
	if len(got) != 2 {
		t.Fatalf("want 2 invariant rows (G-3, G-7), got %d: %+v", len(got), got)
	}
	if got[0].ID != "G-3" || got[1].ID != "G-7" {
		t.Fatalf("rows not sorted by invariant id: %+v", got)
	}
	if got[0].Pass != 1 || got[0].Fail != 1 {
		t.Errorf("G-3 = %+v, want 1 pass / 1 fail", got[0])
	}
	if got[1].Pass != 2 || got[1].Fail != 0 {
		t.Errorf("G-7 = %+v, want 2 pass / 0 fail", got[1])
	}
}

// TestByInvariantRowsCountsExcluded: an excluded fixture was not judged —
// its invariants show the excluded count so coverage that the binary channel
// cannot reach stays visible, never silently dropped (the driver's excluded
// contract). An expected_failure verdict counts as expected_failure.
func TestByInvariantRowsCountsExcluded(t *testing.T) {
	fixtures := []*Fixture{
		{Name: "a.json", Invariants: []string{"G-7"}},
		{Name: "b.json", Invariants: []string{"G-7"}},
	}
	verdicts := map[string]Verdict{"a.json": VerdictExcluded, "b.json": VerdictExpectedFailure}
	got := ByInvariant(fixtures, verdicts)
	if got[0].Excluded != 1 || got[0].ExpectedFailure != 1 || got[0].Pass != 0 || got[0].Fail != 0 {
		t.Fatalf("excluded/expected_failure verdicts not counted: %+v", got[0])
	}
}

// TestRenderHumanListsInvariants (WS10.3): the human report carries a
// per-invariant section (AC-3, "per-invariant reporting retained in jivconf
// output") — one line per invariant with its verdict counts, before the
// per-requirement detail.
func TestRenderHumanListsInvariants(t *testing.T) {
	rep := &Report{
		Binary: "jiv-fake",
		Summary: Summary{Pass: 3, Fail: 1},
		Invariants: []InvariantRow{
			{ID: "G-3", Pass: 1, Fail: 1},
			{ID: "G-7", Pass: 2},
		},
		Requirements: []RequirementRow{
			{ID: "FR-101", Class: "must", Kind: "fixture", Fixtures: []FixtureRow{
				{Name: "a", Invariants: []string{"G-7"}, Verdict: VerdictPass},
				{Name: "b", Invariants: []string{"G-7", "G-3"}, Verdict: VerdictPass},
			}},
			{ID: "FR-102", Class: "must", Kind: "fixture", Fixtures: []FixtureRow{
				{Name: "c", Invariants: []string{"G-3"}, Verdict: VerdictFail, Reason: "expected E_SCHEMA, got accept"},
			}},
		},
	}
	out := RenderHuman(rep)
	if !strings.Contains(out, "invariants:") {
		t.Fatalf("human report missing the invariants summary header:\n%s", out)
	}
	if !strings.Contains(out, "G-7: 2 pass, 0 fail") {
		t.Errorf("human report missing the G-7 line:\n%s", out)
	}
	if !strings.Contains(out, "G-3: 1 pass, 1 fail") {
		t.Errorf("human report missing the G-3 line:\n%s", out)
	}
}
