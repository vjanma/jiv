package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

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
