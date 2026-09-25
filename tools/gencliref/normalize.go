package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	reSHA256 = regexp.MustCompile(`sha256:[0-9a-f]{64}`)
	reHex64  = regexp.MustCompile(`\b[0-9a-f]{64}\b`)
	reSHA1   = regexp.MustCompile(`\b[0-9a-f]{40}\b`)
	// Abbreviated git hashes as jiv prints them (7-12 hex). Applied after the
	// full-length rules so it only ever sees the leftover short forms.
	reHexShort = regexp.MustCompile(`\b[0-9a-f]{7,12}\b`)
	reStamp    = regexp.MustCompile(`20\d\d-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z`)
)

// normalizer rewrites the volatile parts of a real transcript — content-
// addressed ids, git digests, timestamps, the scratch layout and the binary
// path — into stable tokens, in first-appearance order. Real output,
// deterministic rendering: this is what lets CI regenerate the reference and
// diff it byte for byte.
type normalizer struct {
	named map[string]string // exact value → named placeholder (the contract example's own names)
	ids   map[string]string // sha256 ids and bare 64-hex digests
	gits  map[string]string // 40-hex git digests
	stamp map[string]string // ISO-8601 UTC timestamps
	bin   string            // absolute binary path → jiv
	work  string            // scratch directory → /tmp/jiv-cliref
}

// newNormalizer seeds the named map: each token maps to every form its value
// takes in transcripts (sha256-prefixed and bare hex).
func newNormalizer(named map[string][]string, bin, work string) *normalizer {
	n := &normalizer{
		named: map[string]string{},
		ids:   map[string]string{},
		gits:  map[string]string{},
		stamp: map[string]string{},
		bin:   bin,
		work:  work,
	}
	for token, forms := range named {
		for _, form := range forms {
			if form != "" {
				n.named[form] = token
			}
		}
	}
	return n
}

func (n *normalizer) token(m map[string]string, prefix, key string) string {
	if t, ok := m[key]; ok {
		return t
	}
	t := fmt.Sprintf("<%s-%d>", prefix, len(m)+1)
	m[key] = t
	return t
}

func (n *normalizer) apply(s string) string {
	// macOS resolves /tmp through /private/tmp, so git and jiv may print the
	// scratch paths with a /private prefix. The resolved forms must be
	// replaced FIRST — the bare form is a substring of them and would leave
	// a stray "/private" behind, making macOS generation diverge from the
	// committed Linux-generated page.
	if n.bin != "" {
		s = strings.ReplaceAll(s, "/private"+n.bin, "jiv")
		s = strings.ReplaceAll(s, n.bin, "jiv")
	}
	if n.work != "" {
		s = strings.ReplaceAll(s, "/private"+n.work, "/tmp/jiv-cliref")
		s = strings.ReplaceAll(s, n.work, "/tmp/jiv-cliref")
	}
	// Named values first, longest form first, so the prefixed sha256: form
	// wins over its own bare hex and map iteration order cannot leak into
	// the output.
	values := make([]string, 0, len(n.named))
	for v := range n.named {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool {
		if len(values[i]) != len(values[j]) {
			return len(values[i]) > len(values[j])
		}
		return values[i] < values[j]
	})
	for _, v := range values {
		s = strings.ReplaceAll(s, v, n.named[v])
	}
	s = reSHA256.ReplaceAllStringFunc(s, func(m string) string {
		return n.token(n.ids, "id", strings.TrimPrefix(m, "sha256:"))
	})
	s = reHex64.ReplaceAllStringFunc(s, func(m string) string { return n.token(n.ids, "id", m) })
	s = reSHA1.ReplaceAllStringFunc(s, func(m string) string { return n.token(n.gits, "git", m) })
	// Abbreviated git hashes (7-12 hex, e.g. "fast-forwarded to 86ee448d86f0"
	// in admit output, "commit 8950d552ea5a" in why). Word boundaries keep
	// this from matching inside the already-tokenized 64-hex digests.
	s = reHexShort.ReplaceAllStringFunc(s, func(m string) string { return n.token(n.gits, "git", m) })
	s = reStamp.ReplaceAllStringFunc(s, func(m string) string { return n.token(n.stamp, "ts", m) })
	return s
}
