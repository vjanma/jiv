package main

import "testing"

// macOS resolves /tmp through /private/tmp: git and the jiv binary may print
// the scratch repo as /private/tmp/jiv-cliref/... while the generator's work
// path stays /tmp/jiv-cliref. The normalizer must strip the resolved form
// (longest first) or a stray "/private" prefix survives and the committed
// Linux-generated page never matches macOS regeneration.
func TestNormalizeMacOSTmpSymlink(t *testing.T) {
	n := newNormalizer(map[string][]string{}, "/tmp/jiv-cliref/jiv", "/tmp/jiv-cliref")
	got := n.apply("repo at /private/tmp/jiv-cliref/repo; ran /private/tmp/jiv-cliref/jiv init")
	want := "repo at /tmp/jiv-cliref/repo; ran jiv init"
	if got != want {
		t.Fatalf("apply() = %q, want %q", got, want)
	}
}

// The Linux form must keep normalizing exactly as before.
func TestNormalizeLinuxScratchPath(t *testing.T) {
	n := newNormalizer(map[string][]string{}, "/tmp/jiv-cliref/jiv", "/tmp/jiv-cliref")
	got := n.apply("repo at /tmp/jiv-cliref/repo; ran /tmp/jiv-cliref/jiv init")
	want := "repo at /tmp/jiv-cliref/repo; ran jiv init"
	if got != want {
		t.Fatalf("apply() = %q, want %q", got, want)
	}
}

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
