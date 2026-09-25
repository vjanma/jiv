package docgen

import "testing"

// macOS resolves /tmp through /private/tmp: git and the jiv binary may print
// the scratch repo as /private/tmp/<tool>/... while the generator's work
// path stays /tmp/<tool>. The normalizer must strip the resolved form
// (longest first) or a stray "/private" prefix survives and the committed
// Linux-generated page never matches macOS regeneration.
func TestNormalizeMacOSTmpSymlink(t *testing.T) {
	n := NewNormalizer(map[string][]string{}, "/tmp/jiv-cliref/jiv", "/tmp/jiv-cliref", "/tmp/jiv-cliref")
	got := n.Apply("repo at /private/tmp/jiv-cliref/repo; ran /private/tmp/jiv-cliref/jiv init")
	want := "repo at /tmp/jiv-cliref/repo; ran jiv init"
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}

// The Linux form must keep normalizing exactly as before.
func TestNormalizeLinuxScratchPath(t *testing.T) {
	n := NewNormalizer(map[string][]string{}, "/tmp/jiv-cliref/jiv", "/tmp/jiv-cliref", "/tmp/jiv-cliref")
	got := n.Apply("repo at /tmp/jiv-cliref/repo; ran /tmp/jiv-cliref/jiv init")
	want := "repo at /tmp/jiv-cliref/repo; ran jiv init"
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}

// Each generator renders its own scratch token: the same input under a
// different work token must never leak the other tool's token.
func TestNormalizePerToolWorkToken(t *testing.T) {
	n := NewNormalizer(map[string][]string{}, "/tmp/jiv-guides/jiv", "/tmp/jiv-guides", "/tmp/jiv-guides")
	got := n.Apply("adopted ../cc-session from /tmp/jiv-guides/repo")
	want := "adopted ../cc-session from /tmp/jiv-guides/repo"
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}

// Pinned-clock scenarios (JIV_NOW) keep timestamps verbatim — the gap
// intervals and TTL dates in the guides teach real semantics — while ids
// still normalize.
func TestPinnedNormalizerKeepsStamps(t *testing.T) {
	n := NewPinnedNormalizer(map[string][]string{}, "/tmp/jiv-guides/jiv", "/tmp/jiv-guides", "/tmp/jiv-guides")
	in := "2026-09-24T14:06:30Z .. 2026-09-24T14:09:00Z claim sha256:8950d552ea5a0f369d67d9475c9d5430ff8d573c008a4d0eeca705ef62e42b8e"
	got := n.Apply(in)
	want := "2026-09-24T14:06:30Z .. 2026-09-24T14:09:00Z claim <id-1>"
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}
