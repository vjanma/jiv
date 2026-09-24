package coverage

import (
	"strings"
	"testing"

	"jiv.dev/jiv/conformance/driver"
)

// syntheticReport is a small driver report with one row of every shape the
// matrix must distinguish: covered fixture-kind rows with each verdict, an
// uncovered must (hole), an uncovered should (hole), an uncovered may
// (informational, not a hole), and the three non-fixture kinds.
func syntheticReport() *driver.Report {
	return &driver.Report{
		Binary:        "/tmp/jiv-secret-path",
		BinaryVersion: map[string]any{"jiv": "v0", "build": "nondeterministic"},
		Requirements: []driver.RequirementRow{
			{
				ID: "FR-101", Class: "must", Kind: "fixture",
				Fixtures: []driver.FixtureRow{
					{Name: "valid-intent.json", Verdict: driver.VerdictPass, Invariants: []string{"G-7", "G-8"}},
				},
			},
			{ID: "FR-102", Class: "must", Kind: "fixture"},
			{ID: "FR-103", Class: "should", Kind: "fixture"},
			{ID: "FR-407", Class: "may", Kind: "fixture"},
			{
				ID: "FR-201", Class: "must", Kind: "fixture",
				Fixtures: []driver.FixtureRow{
					{Name: "valid-attempt.json", Verdict: driver.VerdictExcluded,
						Reason: "ledger seeding requires the admin surface (PR 2)"},
				},
			},
			{
				ID: "FR-504", Class: "must", Kind: "fixture",
				Fixtures: []driver.FixtureRow{
					{Name: "stale-base.json", Verdict: driver.VerdictExpectedFailure, Invariants: []string{"G-4"}},
				},
			},
			{ID: "NFR-01", Class: "must", Kind: "metric"},
			{ID: "SC-04", Class: "must", Kind: "process"},
			{ID: "EC-07", Class: "must", Kind: "deferred-surface"},
		},
		Summary: driver.Summary{Pass: 1, ExpectedFailure: 1, Excluded: 1},
	}
}

// TestHolesAreUncoveredFixtureKindMustAndShould: a hole is a fixture-kind
// requirement of class must or should with no fixture mapping. An uncovered
// may-class requirement and the non-fixture kinds are not holes.
func TestHolesAreUncoveredFixtureKindMustAndShould(t *testing.T) {
	m := Build(syntheticReport())
	got := m.HoleIDs()
	want := []string{"FR-102", "FR-103"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("holes = %v, want %v", got, want)
	}
}

// TestHoleMarkersInRender: rendered rows mark holes with the hole marker and
// uncovered may-class rows with the informational marker, and the holes index
// lists every hole id.
func TestHoleMarkersInRender(t *testing.T) {
	out := Build(syntheticReport()).Render()
	for _, id := range []string{"FR-102", "FR-103"} {
		if !rowMarked(out, id, holeMarker) {
			t.Errorf("%s is a hole but its row carries no %s marker", id, holeMarker)
		}
	}
	if !rowMarked(out, "FR-407", infoMarker) {
		t.Errorf("FR-407 (may, uncovered) row carries no %s informational marker", infoMarker)
	}
	for _, id := range []string{"FR-101", "FR-201", "FR-504"} {
		if rowMarked(out, id, holeMarker) || rowMarked(out, id, infoMarker) {
			t.Errorf("covered row %s carries an uncovered marker", id)
		}
	}
	idx := holeIndexSection(out)
	for _, id := range []string{"FR-102", "FR-103"} {
		if !strings.Contains(idx, id) {
			t.Errorf("holes index missing %s", id)
		}
	}
	if strings.Contains(idx, "FR-407") {
		t.Errorf("holes index lists non-hole FR-407")
	}
}

// TestNonFixtureKindsHaveOwnSections: process, metric, and deferred-surface
// requirements are rendered in their own sections (QUESTIONS.md Q11) — never
// silently missing, and never counted as fixture-kind coverage.
func TestNonFixtureKindsHaveOwnSections(t *testing.T) {
	out := Build(syntheticReport()).Render()
	for kind, id := range map[string]string{"process": "SC-04", "metric": "NFR-01", "deferred-surface": "EC-07"} {
		section := kindSection(out, kind)
		if section == "" {
			t.Fatalf("no %s section in render", kind)
		}
		if !strings.Contains(section, id) {
			t.Errorf("%s section does not list %s", kind, id)
		}
	}
	if strings.Count(renderTableSection(out, "Fixture-kind requirements"), "SC-04") != 0 {
		t.Errorf("process requirement SC-04 leaked into the fixture-kind table")
	}
	if strings.Count(renderTableSection(out, "Fixture-kind requirements"), "NFR-01") != 0 {
		t.Errorf("metric requirement NFR-01 leaked into the fixture-kind table")
	}
}

// TestFixtureCellsCarryInvariantsAndVerdicts: each fixture cell names the
// fixture, the invariants it exercises, and the runner verdict; excluded
// fixtures carry their reason.
func TestFixtureCellsCarryInvariantsAndVerdicts(t *testing.T) {
	out := Build(syntheticReport()).Render()
	if !rowMarked(out, "FR-101", "valid-intent.json") ||
		!rowMarked(out, "FR-101", "G-7, G-8") ||
		!rowMarked(out, "FR-101", "pass") {
		t.Errorf("FR-101 cell lost fixture name, invariants, or verdict:\n%s", rowOf(out, "FR-101"))
	}
	if !rowMarked(out, "FR-504", "expected_failure") {
		t.Errorf("FR-504 cell lost expected_failure verdict")
	}
	if !rowMarked(out, "FR-201", "excluded") || !rowMarked(out, "FR-201", "ledger seeding requires the admin surface") {
		t.Errorf("FR-201 cell lost excluded verdict or reason:\n%s", rowOf(out, "FR-201"))
	}
}

// TestRenderIsDeterministicAndSanitized: rendering is byte-stable across
// calls and never leaks the binary path or version probe into the committed
// file.
func TestRenderIsDeterministicAndSanitized(t *testing.T) {
	m := Build(syntheticReport())
	a, b := m.Render(), m.Render()
	if a != b {
		t.Fatalf("render is not deterministic")
	}
	if strings.Contains(a, "/tmp/jiv-secret-path") || strings.Contains(a, "nondeterministic") {
		t.Errorf("render leaked binary path or version probe")
	}
}

// TestStatsLine: the coverage summary counts fixture-kind requirements,
// covered rows, holes by class, and runner verdicts.
func TestStatsLine(t *testing.T) {
	out := Build(syntheticReport()).Render()
	for _, want := range []string{
		"6 fixture-kind requirements",
		"3 covered",
		"2 holes (1 must, 1 should)",
		"1 pass", "1 expected_failure", "1 excluded",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stats missing %q", want)
		}
	}
}

// TestRowsFollowRequirementsOrder: rows render in requirements.yaml order,
// not sorted — the matrix mirrors the spec document's own sequence.
func TestRowsFollowRequirementsOrder(t *testing.T) {
	out := Build(syntheticReport()).Render()
	table := renderTableSection(out, "Fixture-kind requirements")
	i101, i201, i504 := strings.Index(table, "FR-101"), strings.Index(table, "FR-201"), strings.Index(table, "FR-504")
	if !(0 <= i101 && i101 < i201 && i201 < i504) {
		t.Errorf("fixture table not in requirements order: FR-101@%d FR-201@%d FR-504@%d", i101, i201, i504)
	}
}

// ---- render-inspection helpers ----
//
// The tests pin the render format: rows start "| <id> ", sections split on
// "## ", and the fixture table is the section titled "Fixture-kind
// requirements".

// rowOf returns the markdown table row whose first cell is id.
func rowOf(doc, id string) string {
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "| "+id+" |") {
			return line
		}
	}
	return ""
}

// rowMarked reports whether id's row contains marker.
func rowMarked(doc, id, marker string) bool {
	return strings.Contains(rowOf(doc, id), marker)
}

// section returns the body of the "## <title>" heading up to the next "## ".
func section(doc, title string) string {
	for _, p := range strings.Split(doc, "\n## ") {
		if rest, ok := strings.CutPrefix(p, title); ok {
			// The heading's own line carries the suffix (" (N)").
			if _, body, found := strings.Cut(rest, "\n"); found {
				return body
			}
		}
	}
	return ""
}

// holeIndexSection returns the holes index section.
func holeIndexSection(doc string) string { return section(doc, "Holes") }

// kindSection returns the requirements section for one non-fixture kind.
func kindSection(doc, kind string) string {
	titles := map[string]string{
		"process":          "Process requirements",
		"metric":           "Metric requirements",
		"deferred-surface": "Deferred-surface requirements",
	}
	return section(doc, titles[kind])
}

// renderTableSection returns the section with the given heading title.
func renderTableSection(doc, title string) string { return section(doc, title) }
