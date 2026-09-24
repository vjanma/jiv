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
	"strings"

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

func main() {
	spec := flag.String("spec", "docs/SPEC.html", "path to the spec HTML")
	reqsPath := flag.String("requirements", "requirements.yaml", "path to requirements.yaml")
	flag.Parse()
	os.Exit(Run(*spec, *reqsPath, os.Stdout))
}
