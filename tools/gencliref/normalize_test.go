package main

import "testing"

// The macOS /private/tmp and Linux scratch-path normalizations moved to
// internal/docgen (shared with the WS11.3 guide generator); the normalizer's
// own tests live there. What stays here is the -check divergence report,
// which is this tool's contract with CI.

// -check must say WHERE the page diverges; a bare "stale" fatal sent
// debugging to the CI logs for the platform that failed.
func TestFirstDiffReportsDivergingLine(t *testing.T) {
	committed := []byte("a\nb\nc\n")
	generated := []byte("a\nX\nc\n")
	line, want, got, ok := firstDiff(committed, generated)
	if !ok {
		t.Fatal("firstDiff() = not ok, want a divergence at line 2")
	}
	if line != 2 || want != "b" || got != "X" {
		t.Fatalf("firstDiff() = (%d, %q, %q), want (2, \"b\", \"X\")", line, want, got)
	}
	if _, _, _, ok := firstDiff(committed, committed); ok {
		t.Fatal("firstDiff() = ok on identical input, want not ok")
	}
}
