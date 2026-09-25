package main

import (
	"jiv.dev/jiv/internal/docgen"
)

// firstDiff delegates to the shared divergence locator (see internal/docgen).
func firstDiff(committed, generated []byte) (line int, want, got string, ok bool) {
	return docgen.FirstDiff(committed, generated)
}

// The guide sample repository — the same shape the CLI reference uses: a
// small Python package and one CI check script. reader.py's content matters
// to the git-worktree guide (its edit is the attempt's payload) and to the
// Codex guide (the vendor edits it, the attempt adopts the result).
const (
	sampleReaderPy = "def read(path):\n    return open(path).read().splitlines()\n"

	streamingReaderPy = "def read(path):\n    with open(path) as f:\n        for line in f:\n            yield line.rstrip(\"\\n\")\n"

	sampleCheckSh = `#!/bin/sh
# The repository's existing CI, wrapped as a check (FR-401): the verifier
# exports the candidate tree, then runs this script inside it with
# JIV_CHECK, JIV_CLAIM, JIV_TREE (the tree digest), JIV_REPO and JIV_EXEC set.
set -e
grep -q 'def read' src/parser/reader.py
echo "ci: checks pass"
`
)

// stageSampleRepo writes the sample repository files under root and queues
// the staged comment lines that describe the git setup the transcripts
// assume. The generator writes the files itself; the commands that follow in
// the transcript are executed (Article IX: executed examples, staged files
// shown from the same bytes).
func (b *builder) stageSampleRepo(root string) {
	b.file(root+"/src/parser/reader.py", "src/parser/reader.py", sampleReaderPy)
	b.file(root+"/.jiv/checks/ci.sh", ".jiv/checks/ci.sh", sampleCheckSh)
	b.stage("git init -q " + root + " && git -C " + root + " add .")
	b.stage("git -C " + root + " commit -qm 'seed the sample parser'")
}

// produced is the standard closing section: how the page's examples were
// produced and how to reproduce them. extra carries page-specific notes
// (the vendor double for Codex, the pinned sidecar payloads, ...).
func (b *builder) produced(extra []string) {
	b.heading("produced", "How these examples were produced")
	b.para(`<p>Every transcript on this page is real output: the generator built <code>jiv</code>
from this repository, executed each command in a scratch checkout at
<code>/tmp/jiv-guides</code> with the clock pinned (<code>JIV_NOW</code>), and embedded the bytes it
captured, with volatile values (claim ids, digests, the scratch layout)
replaced by the tokens you see. The committed page is regenerated in CI and
fails on divergence, so these examples cannot drift from the binary.</p>`)
	for _, p := range extra {
		b.para(p)
	}
	b.para(`<p>Reproduce the pages: <code>go run ./tools/genguides</code> regenerates them;
<code>go run ./tools/genguides -check</code> is the CI staleness guard. The executed
scenarios live in <code>tools/genguides</code> next to the reference generator
(<code>tools/gencliref</code>, the CLI reference), and both share the FR-508 wording
lint and normalizer in <code>internal/docgen</code>.</p>`)
}
