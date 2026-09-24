package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"jiv.dev/jiv/conformance/driver"
	"jiv.dev/jiv/conformance/requirements"
)

// Paths to the real spec and requirements file, relative to this package.
const (
	specHTML         = "../../docs/SPEC.html"
	requirementsPath = "../../requirements.yaml"
)

func readSpec(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(specHTML)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestAuditGreen: every keyword-bearing sentence in the spec maps to a
// requirement id or an explicit waiver, every quote is verbatim, and the
// schema holds. This is the AC-1 gate.
func TestAuditGreen(t *testing.T) {
	var out bytes.Buffer
	if code := Run(specHTML, requirementsPath, &out); code != 0 {
		t.Fatalf("audit exited %d:\n%s", code, out.String())
	}
}

// TestAuditCatchesQuoteDrift: a requirement quote that is not verbatim in the
// spec is a violation naming the id.
func TestAuditCatchesQuoteDrift(t *testing.T) {
	file, errs := requirements.Parse([]byte(minimalFile))
	if len(errs) > 0 {
		t.Fatalf("minimal file invalid: %v", errs)
	}
	file.Requirements[0].Quote += " with a mutated tail"
	spec := readSpec(t)
	vs := Audit(spec, file)
	found := false
	for _, v := range vs {
		if v.Kind == "quote-not-verbatim" && v.ID == "FR-101" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no quote-not-verbatim violation for FR-101; got %v", vs)
	}
}

// TestAuditCatchesUnmappedSentence: a keyword-bearing sentence with no
// requirement mapping and no waiver is named by the audit.
func TestAuditCatchesUnmappedSentence(t *testing.T) {
	file, errs := requirements.Parse([]byte(minimalFile))
	if len(errs) > 0 {
		t.Fatalf("minimal file invalid: %v", errs)
	}
	spec := readSpec(t) + "\n<p>The system shall frobnicate the widget manifold.</p>\n"
	vs := Audit(spec, file)
	found := false
	for _, v := range vs {
		if v.Kind == "unmapped-sentence" && strings.Contains(v.Detail, "frobnicate") {
			found = true
		}
	}
	if !found {
		t.Fatalf("unmapped sentence not named; got %v", vs)
	}
}

// TestWaiverSuppressesUnmapped: an explicit waiver with a reason covers the
// sentence; a waiver without a reason is itself a schema violation.
func TestWaiverSuppressesUnmapped(t *testing.T) {
	file, errs := requirements.Parse([]byte(minimalFile))
	if len(errs) > 0 {
		t.Fatalf("minimal file invalid: %v", errs)
	}
	spec := readSpec(t) + "\n<p>The system shall frobnicate the widget manifold.</p>\n"
	file.Waivers = append(file.Waivers, requirements.Waiver{Snippet: "shall frobnicate the widget", Reason: "synthetic sentence for the audit test"})
	for _, v := range Audit(spec, file) {
		if strings.Contains(v.Detail, "frobnicate") {
			t.Fatalf("waived sentence still reported: %v", v)
		}
	}
	file.Waivers[0].Reason = ""
	vs := Audit(spec, file)
	if len(vs) == 0 || vs[0].Kind != "waiver-without-reason" {
		t.Fatalf("empty waiver reason not flagged; got %v", vs)
	}
}

// TestSchemaViolations: enum and structural rules are enforced on the
// requirements file itself.
func TestSchemaViolations(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		kind string
	}{
		{"bad class", minimalFileWith("class", "mandatory"), "class-enum"},
		{"bad kind", minimalFileWith("kind", "poem"), "kind-enum"},
		{"bad keyword", minimalFileWith("keyword", "SHALL"), "keyword-enum"},
		{"informative chapter", minimalFileWith("chapter", "tasks"), "informative-chapter"},
		{"family mismatch", minimalFileWith("family", "invariant"), "id-family"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := requirements.Parse([]byte(tc.yaml))
			ok := false
			for _, v := range errs {
				if v.Kind == tc.kind {
					ok = true
				}
			}
			if !ok {
				t.Fatalf("want violation %s; got %v", tc.kind, errs)
			}
		})
	}
}

// TestNormalizeStripsTraceAndFootnotes: trace markers (US-x) and footnote
// superscripts must not leak into the normalized text quotes are matched
// against.
func TestNormalizeStripsTraceAndFootnotes(t *testing.T) {
	norm := NormalizeSpecHTML(`<div class="body">The system shall record it.<div class="trace">US-5, US-1</div></div><p>Signed<sup><a href="#s2">2</a></sup> everywhere.</p>`)
	if strings.Contains(norm, "US-5") || strings.Contains(norm, "US-1") {
		t.Errorf("trace markers leaked: %q", norm)
	}
	if strings.Contains(norm, "#s2") {
		t.Errorf("footnote markup leaked: %q", norm)
	}
	if !strings.Contains(norm, "The system shall record it.") {
		t.Errorf("normative sentence lost: %q", norm)
	}
}

// minimalFile is a one-requirements file with a quote that exists verbatim in
// the real spec.
const minimalFile = `requirements:
  - id: FR-101
    family: functional
    chapter: requirements
    locator: "Part II § requirements · FR-101"
    quote: "The system shall record an intent as a ledger node holding a goal (text, at most 2,000 characters), an optional structured constraints object, a footprint (a set of path globs and external-system identifiers), the principal, and a creation time."
    keyword: shall
    class: must
    kind: fixture
    fixtures: []
waivers: []
`

func minimalFileWith(field, value string) string {
	return strings.Replace(minimalFile, "    "+field+": ", "    "+field+": "+value+" # ", 1)
}

// ---- WS10.1 coverage gate ----
//
// The gate (RunCoverage/CoverageGate) enforces the coverage policy on top of
// the extraction audit: a fixture-kind requirement of class must or should
// that is not grandfathered in the coverage baseline must carry at least one
// fixture reference; baseline entries that gained coverage or outlived their
// requirement are stale and must be removed (the baseline only shrinks).

func gateFile(t *testing.T) *requirements.File {
	t.Helper()
	y := `requirements:
  - id: FR-101
    family: functional
    chapter: requirements
    locator: "Part II § requirements · FR-101"
    quote: "The system shall record an intent as a ledger node holding a goal (text, at most 2,000 characters), an optional structured constraints object, a footprint (a set of path globs and external-system identifiers), the principal, and a creation time."
    keyword: shall
    class: must
    kind: fixture
    fixtures: []
  - id: FR-102
    family: functional
    chapter: requirements
    locator: "Part II § requirements · FR-102"
    quote: "When an intent is registered, the system shall respond with advice containing: every open intent whose footprint overlaps (with producer, host, and age), every revoked or lost claim on the overlapping paths within the policy's lookback window (with id and reason), the risk tier the footprint would face under the current policy, and any leases the footprint requires."
    keyword: shall
    class: must
    kind: fixture
    fixtures: []
  - id: FR-407
    family: functional
    chapter: requirements
    locator: "Part II § requirements · FR-407"
    quote: "Where policy requires a second-opinion check, the system shall require that the second-opinion verifier's declared model family differs from the producer's asserted model family, and shall record both families in the receipt."
    keyword: shall
    class: may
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
  - id: NFR-01
    family: nfr
    chapter: nfr
    locator: "Part II § nfr · NFR-01"
    quote: "Admission latency is at most 300 ms p95 on the reference hardware for a ledger of 100,000 claims."
    keyword: imperative
    class: must
    kind: metric
    fixtures: []
waivers: []
`
	file, errs := requirements.Parse([]byte(y))
	if len(errs) > 0 {
		t.Fatalf("gate fixture file invalid: %v", errs)
	}
	return file
}

func gateFixtures() []*driver.Fixture {
	return []*driver.Fixture{
		{Name: "a.json", Requirements: []string{"FR-101"}},
		{Name: "b.json", Requirements: []string{"FR-504"}},
	}
}

func hasViolation(vs []requirements.Violation, kind, id string) bool {
	for _, v := range vs {
		if v.Kind == kind && (id == "" || v.ID == id) {
			return true
		}
	}
	return false
}

// TestGateFlagsNewRequirementWithoutFixture: a fixture-kind must requirement
// with no fixture reference and no baseline entry is a violation naming the
// id. Covered, may-class, and non-fixture-kind requirements are not flagged.
func TestGateFlagsNewRequirementWithoutFixture(t *testing.T) {
	vs := CoverageGate(gateFile(t), gateFixtures(), map[string]bool{})
	if !hasViolation(vs, "uncovered-new-requirement", "FR-102") {
		t.Fatalf("no uncovered-new-requirement violation for FR-102; got %v", vs)
	}
	for _, id := range []string{"FR-101", "FR-504", "FR-407", "NFR-01"} {
		if hasViolation(vs, "uncovered-new-requirement", id) {
			t.Errorf("%s wrongly flagged as uncovered-new-requirement", id)
		}
	}
}

// TestGateAllowsBaselineRequirement: an uncovered requirement grandfathered
// in the baseline produces no violation.
func TestGateAllowsBaselineRequirement(t *testing.T) {
	vs := CoverageGate(gateFile(t), gateFixtures(), map[string]bool{"FR-102": true})
	if len(vs) != 0 {
		t.Fatalf("baseline grandfathering failed; got %v", vs)
	}
}

// TestGateFlagsStaleBaselineCovered: a baseline id that now has a fixture
// reference must be removed from the baseline — the baseline only shrinks.
func TestGateFlagsStaleBaselineCovered(t *testing.T) {
	vs := CoverageGate(gateFile(t), gateFixtures(), map[string]bool{"FR-101": true, "FR-102": true})
	if !hasViolation(vs, "stale-baseline-entry", "FR-101") {
		t.Fatalf("covered baseline id FR-101 not flagged stale; got %v", vs)
	}
	if hasViolation(vs, "stale-baseline-entry", "FR-102") {
		t.Errorf("still-uncovered baseline id FR-102 wrongly flagged stale")
	}
}

// TestGateFlagsStaleBaselineGhost: a baseline id naming no requirement is
// stale — the requirement was removed and the entry must go with it.
func TestGateFlagsStaleBaselineGhost(t *testing.T) {
	vs := CoverageGate(gateFile(t), gateFixtures(), map[string]bool{"FR-999": true, "FR-102": true})
	if !hasViolation(vs, "stale-baseline-entry", "FR-999") {
		t.Fatalf("ghost baseline id FR-999 not flagged; got %v", vs)
	}
}

// TestRunCoverageGreenOnCommittedInputs: the committed baseline is exactly
// the set of uncovered fixture-kind must/should requirements — no new
// requirement lacks a fixture reference, no stale entries. This pins the
// baseline on every go test run.
func TestRunCoverageGreenOnCommittedInputs(t *testing.T) {
	var out bytes.Buffer
	code := RunCoverage(requirementsPath, "../../fixtures/conformance", "../../conformance/coverage-baseline.txt", &out)
	if code != 0 {
		t.Fatalf("coverage gate exited %d:\n%s", code, out.String())
	}
}
