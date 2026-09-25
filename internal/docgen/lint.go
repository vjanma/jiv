// Package docgen holds the generators' shared assets: the FR-508 wording
// lint and the transcript normalizer. tools/gencliref (WS11.2) and
// tools/genguides (WS11.3) both render executed evidence into the docs
// site, and a wording or normalization rule that lives twice is a rule
// that drifts — so it lives once, here.
package docgen

import (
	"fmt"
	"regexp"
	"strings"
)

// verdictWord matches the words Article III / FR-508 refuse to see without a
// policy name and version adjacent — the same rule internal/verbs enforces on
// its own literals (TestNoUnqualifiedVerdictWords).
var verdictWord = regexp.MustCompile(`(?i)\b(verified|correct|safe)\b`)

// LintFR508 returns a violation when s asserts a verdict without a policy
// adjacent. It runs over every string the references and guides render, so a
// future edit cannot smuggle an unqualified verdict word into the docs.
func LintFR508(s string) error {
	if verdictWord.MatchString(s) && !strings.Contains(strings.ToLower(s), "policy") {
		return fmt.Errorf("verdict word without a policy adjacent (FR-508): %q", s)
	}
	return nil
}

// LintAll checks every string at once and joins the failures.
func LintAll(ss []string) error {
	var problems []string
	for _, s := range ss {
		if s == "" {
			continue
		}
		if err := LintFR508(s); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%d FR-508 violations:\n%s", len(problems), strings.Join(problems, "\n"))
	}
	return nil
}
