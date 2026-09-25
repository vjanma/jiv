package main

import "jiv.dev/jiv/internal/docgen"

// The FR-508 lint and the transcript normalizer live in internal/docgen so
// the WS11.3 guide generator (tools/genguides) shares them instead of
// drifting. These wrappers keep this tool's call sites and tests unchanged;
// the rendered tokens are identical to what the moved code produced.

func LintFR508(s string) error { return docgen.LintFR508(s) }

func lintAll(ss []string) error { return docgen.LintAll(ss) }

type normalizer = docgen.Normalizer

func newNormalizer(named map[string][]string, bin, work string) *normalizer {
	return docgen.NewNormalizer(named, bin, work, "/tmp/jiv-cliref")
}

func firstDiff(committed, generated []byte) (int, string, string, bool) {
	return docgen.FirstDiff(committed, generated)
}
