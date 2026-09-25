package verbs

import (
	"testing"

	"jiv.dev/jiv/conformance"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/verbfx"
)

// verbChecker judges the whole conformance corpus: verb-level fixtures
// (type "verb") through the action registry, ledger-envelope fixtures by
// delegation to the graph checker.
type verbChecker struct{}

// Run implements conformance.Checker.
func (verbChecker) Run(f *conformance.Fixture) conformance.Result {
	if f.Type == conformance.TypeVerb {
		return runVerbFixture(f)
	}
	return graph.FixtureChecker{}.Run(f)
}

// runVerbFixture drives the fixture through the in-process boundary (the
// action registry over an opened repository). The scaffolding and judgment
// live in internal/verbfx, shared with WS6.4's HTTP-boundary conformance
// checker — the same fixtures, the same assertions, two transports.
func runVerbFixture(f *conformance.Fixture) conformance.Result {
	return verbfx.Run(Registry(), func(p *verbfx.Prepared) any { return &Env{Repo: p.Repo} }, f)
}

// TestConformanceFixtures runs the whole corpus through the verb checker:
// verb-level fixtures against the action registry, ledger-envelope fixtures
// against the graph.
func TestConformanceFixtures(t *testing.T) {
	conformance.RunAll(t, verbChecker{})
}
