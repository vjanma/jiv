// Command jivaudit enforces extraction completeness (AC-1): every
// keyword-bearing sentence in docs/SPEC.html must map to a requirement id or
// an explicit waiver, and every requirement quote must be verbatim in the
// normalized spec text. Exit 0 = audit clean; 1 = violations; 2 = harness
// error (unreadable inputs).
//
// The normalization here must agree byte for byte with the Python builder
// that generated requirements.yaml (tools/genrequirements workflow): strip
// trace divs and footnote superscripts, mark table cells with " | ", collapse
// whitespace per line, and map U+00A0 to a plain space.
package main

import (
	"flag"
	"fmt"
	"html"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"

	"jiv.dev/jiv/conformance/driver"
	"jiv.dev/jiv/conformance/requirements"
)

var (
	traceDivRe   = regexp.MustCompile(`(?s)<div class="trace">.*?</div>`)
	supRe        = regexp.MustCompile(`(?s)<sup.*?</sup>`)
	cellCloseRe  = regexp.MustCompile(`(?i)</t[dh]>`)
	blockCloseRe = regexp.MustCompile(`(?i)</(p|div|li|h[1-6]|tr|table|ul|ol|pre|blockquote)>`)
	anyTagRe     = regexp.MustCompile(`<[^>]+>`)
	wsRe         = regexp.MustCompile(`\s+`)
	nonAlnumRe   = regexp.MustCompile(`[^a-z0-9]+`)
	keywordRes   = mustKeywords([]string{"shall", "must", "should", "may", "required"})
)

func mustKeywords(kws []string) []*regexp.Regexp {
	res := make([]*regexp.Regexp, len(kws))
	for i, k := range kws {
		res[i] = regexp.MustCompile(`\b` + k + `\b`)
	}
	return res
}

// NormalizeSpecHTML turns the spec HTML into the canonical text the builder
// quoted from: one normalized line per block or table row, cells separated
// by " | ".
func NormalizeSpecHTML(specHTML string) string {
	s := traceDivRe.ReplaceAllString(specHTML, "")
	s = supRe.ReplaceAllString(s, "")
	s = cellCloseRe.ReplaceAllString(s, "\x00")
	s = blockCloseRe.ReplaceAllString(s, "\n")
	s = anyTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\x00", " | ")
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(wsRe.ReplaceAllString(line, " "))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// collapseWS collapses all whitespace runs to single spaces and trims.
func collapseWS(s string) string {
	return strings.TrimSpace(wsRe.ReplaceAllString(s, " "))
}

// splitSentences splits a normalized line at [.!?] followed by a space,
// keeping the punctuation with the preceding fragment.
func splitSentences(line string) []string {
	var out []string
	start := 0
	for i := 0; i < len(line); i++ {
		if (line[i] == '.' || line[i] == '!' || line[i] == '?') && i+1 < len(line) && line[i+1] == ' ' {
			out = append(out, line[start:i+1])
			start = i + 1
		}
	}
	return append(out, line[start:])
}

// extractUnits yields every text unit of the normalized document: table cells
// for cell lines, sentences otherwise.
func extractUnits(doc string) []string {
	var units []string
	for _, line := range strings.Split(doc, "\n") {
		if strings.Contains(line, " | ") {
			for _, cell := range strings.Split(line, " | ") {
				if cell = strings.TrimSpace(cell); cell != "" {
					units = append(units, cell)
				}
			}
			continue
		}
		units = append(units, splitSentences(line)...)
	}
	return units
}

// keywordOf reports which RFC-2119-style keyword (case-insensitive,
// whole-word) the text carries, or "imperative" when none does.
func keywordOf(text string) string {
	low := " " + nonAlnumRe.ReplaceAllString(strings.ToLower(text), " ") + " "
	for _, re := range keywordRes {
		if re.MatchString(low) {
			return re.String()[2 : len(re.String())-2]
		}
	}
	return "imperative"
}

// mapped reports whether the unit text is carried by a requirement quote:
// either direction of containment on collapsed text.
func mapped(unit string, quotes []string) bool {
	cu, uq := collapseWS(unit), strings.Fields(unit)
	for _, q := range quotes {
		cq := collapseWS(q)
		if len(uq) >= 4 && strings.Contains(cq, cu) {
			return true
		}
		if strings.Contains(cu, cq) {
			return true
		}
	}
	return false
}

// Audit checks the requirements file against the spec: waiver hygiene,
// quote verbatimness, and sweep completeness. Waiver checks come first so
// report ordering is stable.
func Audit(specHTML string, file *requirements.File) []requirements.Violation {
	var vs []requirements.Violation
	for _, w := range file.Waivers {
		if w.Reason == "" {
			vs = append(vs, requirements.Violation{Kind: "waiver-without-reason",
				Detail: "waiver snippet " + trunc(w.Snippet, 60) + " carries no reason"})
		}
	}
	doc := NormalizeSpecHTML(specHTML)
	for _, r := range file.Requirements {
		if !strings.Contains(doc, collapseWS(r.Quote)) {
			vs = append(vs, requirements.Violation{Kind: "quote-not-verbatim", ID: r.ID,
				Detail: "quote not verbatim in normalized spec: " + trunc(r.Quote, 80)})
		}
	}
	quotes := make([]string, len(file.Requirements))
	for i, r := range file.Requirements {
		quotes[i] = r.Quote
	}
	// notMapped: keyword units carried by no requirement, before waivers are
	// applied — the population the stale-waiver check searches.
	var notMapped []string
	for _, u := range extractUnits(doc) {
		if keywordOf(u) == "imperative" {
			continue
		}
		if mapped(u, quotes) {
			continue
		}
		notMapped = append(notMapped, u)
	}
	for _, u := range notMapped {
		waived := false
		for _, w := range file.Waivers {
			if w.Reason != "" && strings.Contains(collapseWS(u), collapseWS(w.Snippet)) {
				waived = true
				break
			}
		}
		if !waived {
			vs = append(vs, requirements.Violation{Kind: "unmapped-sentence",
				Detail: "keyword-bearing sentence maps to no requirement: " + trunc(u, 120)})
		}
	}
	for _, w := range file.Waivers {
		if w.Reason == "" {
			continue
		}
		hits := false
		for _, u := range notMapped {
			if strings.Contains(collapseWS(u), collapseWS(w.Snippet)) {
				hits = true
				break
			}
		}
		if !hits {
			vs = append(vs, requirements.Violation{Kind: "stale-waiver",
				Detail: "waiver matches no unmapped unit: " + trunc(w.Snippet, 60)})
		}
	}
	return vs
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Run executes the audit and returns the process exit code.
func Run(specPath, requirementsPath string, out io.Writer) int {
	specHTML, err := os.ReadFile(specPath)
	if err != nil {
		fmt.Fprintf(out, "jivaudit: %v\n", err)
		return 2
	}
	file, errs := requirements.Load(requirementsPath)
	if len(errs) > 0 {
		fmt.Fprintf(out, "jivaudit: requirements schema violations:\n")
		for _, v := range errs {
			fmt.Fprintf(out, "  %s\n", v.String())
		}
		return 1
	}
	vs := Audit(string(specHTML), file)
	if len(vs) > 0 {
		for _, v := range vs {
			fmt.Fprintf(out, "%s\n", v.String())
		}
		return 1
	}
	byFamily := map[string]int{}
	for _, r := range file.Requirements {
		byFamily[r.Family]++
	}
	fmt.Fprintf(out, "jivaudit: clean — %d requirements, %d waivers; ", len(file.Requirements), len(file.Waivers))
	first := true
	for _, fam := range []string{"functional", "nfr", "success", "invariant", "constitution", "policy-kind", "verb-contract", "edge-case", "threat", "clarification"} {
		if byFamily[fam] == 0 {
			continue
		}
		if !first {
			fmt.Fprint(out, ", ")
		}
		fmt.Fprintf(out, "%s %d", fam, byFamily[fam])
		first = false
	}
	fmt.Fprintf(out, "\n")
	return 0
}

// ---- WS10.1 coverage gate ----

// CoverageGate enforces the coverage policy: a fixture-kind requirement of
// class must or must-carrying should that is not grandfathered in the
// coverage baseline must carry at least one fixture reference (some fixture
// in the corpus maps to it). Baseline entries are not permanent: one that
// gained a fixture or outlived its requirement is stale, because the
// baseline only shrinks as coverage lands.
func CoverageGate(file *requirements.File, fixtures []*driver.Fixture, baseline map[string]bool) []requirements.Violation {
	covered := map[string][]string{}
	for _, f := range fixtures {
		for _, id := range f.Requirements {
			covered[id] = append(covered[id], f.Name)
		}
	}
	var vs []requirements.Violation
	for i := range file.Requirements {
		r := &file.Requirements[i]
		if r.Kind != "fixture" || (r.Class != "must" && r.Class != "should") {
			continue
		}
		if len(covered[r.ID]) == 0 && !baseline[r.ID] {
			vs = append(vs, requirements.Violation{Kind: "uncovered-new-requirement", ID: r.ID,
				Detail: fmt.Sprintf("fixture-kind %s requirement has no fixture reference (map a fixture to it in fixtures/conformance, or grandfather it in conformance/coverage-baseline.txt)", r.Class)})
		}
	}
	known := map[string]bool{}
	for _, r := range file.Requirements {
		known[r.ID] = true
	}
	ids := make([]string, 0, len(baseline))
	for id := range baseline {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		switch {
		case !known[id]:
			vs = append(vs, requirements.Violation{Kind: "stale-baseline-entry", ID: id,
				Detail: "baseline id names no requirement (remove it; the baseline only shrinks)"})
		case len(covered[id]) > 0:
			vs = append(vs, requirements.Violation{Kind: "stale-baseline-entry", ID: id,
				Detail: fmt.Sprintf("baseline id is now covered by %s (remove it; the baseline only shrinks)", strings.Join(covered[id], ", "))})
		}
	}
	return vs
}

// RunCoverage executes the coverage gate against the requirements file, the
// fixture corpus, and the baseline file. Exit 0 = gate clean; 1 = violations
// or schema errors; 2 = harness error (unreadable inputs).
func RunCoverage(reqsPath, fixturesDir, baselinePath string, out io.Writer) int {
	file, errs := requirements.Load(reqsPath)
	if len(errs) > 0 {
		fmt.Fprintf(out, "jivaudit: requirements schema violations:\n")
		for _, v := range errs {
			fmt.Fprintf(out, "  %s\n", v.String())
		}
		return 1
	}
	fixtures, err := driver.LoadFixtures(fixturesDir)
	if err != nil {
		fmt.Fprintf(out, "jivaudit: %v\n", err)
		return 2
	}
	baseline, err := loadBaseline(baselinePath)
	if err != nil {
		fmt.Fprintf(out, "jivaudit: %v\n", err)
		return 2
	}
	vs := CoverageGate(file, fixtures, baseline)
	if len(vs) > 0 {
		for _, v := range vs {
			fmt.Fprintf(out, "%s\n", v.String())
		}
		return 1
	}
	fixtureKind := 0
	holeCount := 0
	for i := range file.Requirements {
		r := &file.Requirements[i]
		if r.Kind != "fixture" {
			continue
		}
		fixtureKind++
		if len(coveredIDs(fixtures, r.ID)) == 0 && !baseline[r.ID] && (r.Class == "must" || r.Class == "should") {
			holeCount++
		}
	}
	fmt.Fprintf(out, "jivaudit: coverage gate clean — %d fixture-kind requirements, %d holes grandfathered, baseline %d ids\n",
		fixtureKind, holeCount, len(baseline))
	return 0
}

// coveredIDs returns the fixtures that map to the requirement id.
func coveredIDs(fixtures []*driver.Fixture, id string) []string {
	var names []string
	for _, f := range fixtures {
		for _, fid := range f.Requirements {
			if fid == id {
				names = append(names, f.Name)
			}
		}
	}
	return names
}

// loadBaseline reads the baseline file: one requirement id per line, blank
// lines and #-comment lines skipped.
func loadBaseline(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out[line] = true
	}
	return out, nil
}

// ---- WS10.3 baseline regeneration ----
//
// baselineHeader is the emitted file's banner. The baseline (a generated
// file since WS10.3) changes only through this emitter, never by hand: CI
// regenerates it and diffs, so a hand edit fails the build like any other
// stale artifact.
const baselineHeader = `# WS10.1 coverage baseline — grandfathered uncovered requirement ids.
#
# GENERATED by ` + "`jivaudit -emit <path>`" + ` (WS10.3) from requirements.yaml and
# fixtures/conformance/ — do not edit by hand; regenerate instead. CI
# regenerates and diffs this file, so a hand edit fails the build.
#
# The coverage gate (cmd/jivaudit RunCoverage) requires every fixture-kind
# requirement of class must or should to map to at least one fixture in
# fixtures/conformance/. Ids listed here are exempt — they were uncovered
# when the gate landed (WS10.1, 2026-09-24) and are grandfathered instead of
# blocking. The baseline ONLY SHRINKS: an id that gains a fixture (or whose
# requirement disappears) must be removed from this file, and the gate
# flags it until that happens. New requirements are never added here — the
# emitter refuses to add an id the committed file does not carry.
#
# One id per line; blank lines and #-comments ignored. Derivation: the ids
# in {fixture-kind must/should}  \ {ids referenced by any fixture}, in
# requirements.yaml order.
#
`

// baselineDocument renders the emitter's canonical form: the generated-file
// banner, then the ids one per line in requirements.yaml order.
func baselineDocument(ids []string) string {
	var b strings.Builder
	b.WriteString(baselineHeader)
	for _, id := range ids {
		b.WriteString(id + "\n")
	}
	return b.String()
}

// EmitBaseline writes the coverage baseline (WS10.3): the ids of
// fixture-kind must/should requirements with no fixture reference, in
// requirements.yaml order — exactly the set the coverage gate requires the
// committed baseline to equal. The baseline only shrinks: when the
// committed baseline (baselinePath) exists, a computed hole it does not
// carry is refused with exit 1 naming the ids — grandfathering a new hole
// is an obligation the emitter will not paper over. A missing committed
// baseline bootstraps. Exit 0 = written; 1 = refused or invalid
// requirements; 2 = unreadable inputs.
func EmitBaseline(reqsPath, fixturesDir, baselinePath, emitPath string, out io.Writer) int {
	file, errs := requirements.Load(reqsPath)
	if len(errs) > 0 {
		fmt.Fprintf(out, "jivaudit: requirements schema violations:\n")
		for _, v := range errs {
			fmt.Fprintf(out, "  %s\n", v.String())
		}
		return 1
	}
	fixtures, err := driver.LoadFixtures(fixturesDir)
	if err != nil {
		fmt.Fprintf(out, "jivaudit: %v\n", err)
		return 2
	}

	covered := map[string]bool{}
	for _, f := range fixtures {
		for _, id := range f.Requirements {
			covered[id] = true
		}
	}
	var holes []string
	for i := range file.Requirements {
		r := &file.Requirements[i]
		if r.Kind == "fixture" && (r.Class == "must" || r.Class == "should") && !covered[r.ID] {
			holes = append(holes, r.ID)
		}
	}

	existing, err := loadBaseline(baselinePath)
	switch {
	case err == nil:
		var fresh []string
		for _, id := range holes {
			if !existing[id] {
				fresh = append(fresh, id)
			}
		}
		if len(fresh) > 0 {
			fmt.Fprintf(out, "jivaudit: refusing to emit a baseline that adds %s — map a fixture to it in fixtures/conformance/ (the baseline only shrinks; a new hole is an obligation, not an exception)\n", strings.Join(fresh, ", "))
			return 1
		}
	case os.IsNotExist(err):
		// Bootstrap: no committed baseline yet; the emitter is its source.
	default:
		fmt.Fprintf(out, "jivaudit: %v\n", err)
		return 2
	}

	if err := os.WriteFile(emitPath, []byte(baselineDocument(holes)), 0o644); err != nil {
		fmt.Fprintf(out, "jivaudit: %v\n", err)
		return 2
	}
	fmt.Fprintf(out, "jivaudit: emitted %d baseline ids to %s\n", len(holes), emitPath)
	return 0
}

func main() {
	spec := flag.String("spec", "docs/SPEC.html", "path to the spec HTML")
	reqsPath := flag.String("requirements", "requirements.yaml", "path to requirements.yaml")
	fixturesDir := flag.String("fixtures", "fixtures/conformance", "fixture corpus directory for the coverage gate")
	baselinePath := flag.String("baseline", "conformance/coverage-baseline.txt", "grandfathered uncovered requirement ids (WS10.1)")
	emit := flag.String("emit", "", "write the computed coverage baseline to this path (WS10.3); the shrink-only check reads -baseline")
	flag.Parse()
	if *emit != "" {
		os.Exit(EmitBaseline(*reqsPath, *fixturesDir, *baselinePath, *emit, os.Stdout))
	}
	code := Run(*spec, *reqsPath, os.Stdout)
	if gate := RunCoverage(*reqsPath, *fixturesDir, *baselinePath, os.Stdout); gate > code {
		code = gate
	}
	os.Exit(code)
}
