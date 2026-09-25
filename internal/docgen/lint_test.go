package docgen

import "testing"

// The FR-508 lint refuses an unqualified verdict word: a docs string that
// asserts verified/correct/safe without a policy adjacent is a bug the lint
// must catch before the page renders.
func TestLintFR508Violations(t *testing.T) {
	for _, s := range []string{
		"the claim is verified",
		"Safe to merge",
		"the tree hash is correct",
		"verified by the CI wrapper",
	} {
		if LintFR508(s) == nil {
			t.Errorf("LintFR508(%q) = nil, want a violation", s)
		}
	}
}

// A policy-adjacent makes the verdict word honest (the same wording rule the
// verbs enforce on their own literals).
func TestLintFR508AcceptsPolicyAdjacent(t *testing.T) {
	for _, s := range []string{
		"verified under policy default@0",
		"admitted under policy default@0",
		"the decision names the policy version",
	} {
		if err := LintFR508(s); err != nil {
			t.Errorf("LintFR508(%q) = %v, want nil", s, err)
		}
	}
}

// LintAll collects every violation, so one render pass reports them all.
func TestLintAllJoinsFailures(t *testing.T) {
	err := LintAll([]string{"", "verified", "safe"})
	if err == nil || len(err.Error()) == 0 {
		t.Fatal("LintAll() = nil, want two joined violations")
	}
	if got := len(err.Error()); got < 20 {
		t.Fatalf("LintAll() error too short to carry both violations: %q", err.Error())
	}
}
