package main

import (
	"os"
	"path/filepath"
)

// adaptersIndexScenario executes the adapters overview page: what a host
// adapter is, the three shipped adapters and their coverage ceilings, the
// Article XII capture posture, and the executed refusal for a host this
// build does not register.
func adaptersIndexScenario(opts GenerateOpts, jivBin string) guide {
	r := &runner{baseEnv: baseEnv()}
	work := filepath.Join(opts.Work, "index")
	must(os.RemoveAll(work))
	repo := filepath.Join(work, "repo")
	must(os.MkdirAll(repo, 0o755))

	b := newBuilder(r, work)
	b.g = guide{
		title: "Host adapters",
		path:  "adapters/index.html",
		mapsTo: `<div class="maps-to"><span class="label">Maps to</span>
<code>docs/SPEC.html</code> &ldquo;host adapters&rdquo; &middot; FR-201..FR-206, FR-301 &middot;
Article XII &middot; decisions C-1, C-4</div>`,
		footer: `Summarizes <a href="../../SPEC.html">docs/SPEC.html</a> (draft 0.2).`,
	}
	b.g.intro = []string{
		`<p>A <strong>host adapter</strong> binds an implementation attempt — a workspace, a session,
a cloud task — to a jiv intent. Every adapter implements the same contract
(<code>internal/host</code>: attach, base, snapshot, events, gaps, materialize, release), so
the ledger's claim shape does not depend on where the code was produced. What varies between
adapters is exactly what differs between the hosts: how much evidence capture can honestly
cover, and on whose word the gaps are declared.</p>`,
	}

	b.heading("adapters", "The adapters in this build")
	b.para(`<p>C-1 named three hosts for v0; all three are registered. Each guide walks one end to
end with executed examples:</p>`)
	b.para(`<table class="table-wrap"><thead><tr><th>Adapter</th><th>Evidence class</th><th>Coverage ceiling</th>
<th>Authorship</th><th>Rationale channel (C-4)</th></tr></thead><tbody>
<tr><td><a href="git-worktree.html">git-worktree</a></td><td>tree-only</td><td>the candidate tree, per-path changes</td>
<td><code>unknown</code> for every path (FR-204)</td><td>producer's <code>--rationale</code> flag only</td></tr>
<tr><td><a href="claude-code.html">claude-code</a></td><td>hook sidecar capture</td><td>events, with gaps when capture is lost (FR-304)</td>
<td>agent or unknown, per path</td><td>producer flag + the session's final assistant message, labelled <code>adapter-extracted</code> (C-4)</td></tr>
<tr><td><a href="codex-cloud.html">codex-cloud</a></td><td>vendor event stream</td><td>events, with the vendor's own sequence gaps (FR-502)</td>
<td>agent or unknown per the stream</td><td>producer text + adapter-extracted final message where the surface has one</td></tr>
</tbody></table>`)

	b.heading("coverage", "What coverage classes mean")
	b.para(`<p><code>events</code>: the adapter observed an event stream covering the attempt; every
changed path is attributed. <code>partial</code>: events exist but intervals are missing —
each gap is declared by the capture source (lost hooks, or the vendor's own sequence
numbering), and every changed path inside a gap is attributed <code>unknown</code>. A
gap is never invented: a contiguous stream yields no gaps, and the git-worktree adapter,
which has no stream at all, reports <code>tree-only</code> instead of partial (FR-204).
These classes flow from adopt through claim to admission, so a reader of the ledger knows
exactly how much the evidence covers.</p>`)

	b.heading("xii", "What adapters may record — Article XII")
	b.para(`<p>Every capture surface obeys the same allowlist (Article XII): tool identity, timing,
action and exit state, and links (tree digests, blob references). Tool arguments, tool
responses, and session transcripts are <strong>never</strong> persisted — each adapter drops
them at write time, and the Claude Code guide shows the allowlist doing exactly that on a
payload carrying a marker secret. When a capture log is corrupted or arrives malformed, the
adapters refuse rather than approximate (<code>E_PAYLOAD_INVALID</code>,
<code>E_CAPTURE_CORRUPT</code>, <code>E_HOST_UNREACHABLE</code>) — Article VII's
fail-closed rule.</p>`)

	b.heading("absent", "Not in this build: GitHub Actions")
	b.para(`<p>A GitHub Actions adapter is <strong>flagged as a scope addition, not built</strong>
(BUILD-PLAN §0.4); C-1's three hosts are the v0 set. This build registers exactly the three
adapters above, and adopting any other host kind fails closed. The executed refusal:</p>`)
	unknownHost(r, b, jivBin, work)
	b.para(`<p>If a GitHub Actions adapter lands later, it will satisfy the same host contract — the
refusal above is the registry being honest about what exists, not a keyword check: the
error names the adapters this build actually registers.</p>`)

	b.heading("where-next", "Where to go next")
	b.para(`<p>One guide per shipped adapter: <a href="git-worktree.html">git-worktree</a> (local
sessions), <a href="claude-code.html">Claude Code</a> (hook sidecar capture, per-path
authorship, capture gaps), and <a href="codex-cloud.html">Codex Cloud</a> (vendor event
streams, the first network code in the tree). The <a href="../verifiers.html">verifier
guide</a> covers what happens after adoption: checks, receipts and the policy tiers that
decide admission.</p>`)

	b.produced([]string{
		`<p>The index page's one executed transcript is produced the same way as the guides': real
binary, pinned clock, normalized ids.</p>`,
	})
	return b.finish(jivBin)
}

// unknownHost executes the unknown-host-kind refusal the index page shows.
func unknownHost(r *runner, b *builder, jivBin, work string) {
	repo := work + "/repo"
	runSilent(r, repo, "git init -q . && git commit -q --allow-empty -m seed")
	b.jivJSON(repo, pinned("13:00", jivBin, "init --principal user:vj@example.com"))
	intent := b.jivJSON(repo, pinned("14:01", jivBin, `intend "demo intent" --footprint 'src/**'`))
	intentID := jivID(intent["intent"])
	b.seed("intent-id", "sha256:"+intentID, intentID)
	b.runExpect(repo, pinned("14:02", jivBin, "adopt --host github-actions --locator ../run --intent sha256:"+intentID), 1)
}
