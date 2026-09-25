package main

import (
	"strings"
	"fmt"
	"os"
	"path/filepath"
)

// gitWorktreeScenario executes the git-worktree adapter guide: a sample
// repository, an attempt in a linked worktree, the claim/verify/admit
// journey, and the cross-object-store fail-closed case.
func gitWorktreeScenario(opts GenerateOpts, jivBin string) guide {
	r := &runner{baseEnv: baseEnv()}
	work := filepath.Join(opts.Work, "gitworktree")
	must(os.RemoveAll(work))
	repo := filepath.Join(work, "repo")
	wt := filepath.Join(work, "wt-a")
	other := filepath.Join(work, "other")
	for _, d := range []string{repo, wt, other} {
		must(os.MkdirAll(d, 0o755))
	}

	b := newBuilder(r, work)
	b.g = guide{
		title: "git-worktree adapter",
		path:  "adapters/git-worktree.html",
		mapsTo: `<div class="maps-to"><span class="label">Maps to</span>
<code>docs/SPEC.html</code> &ldquo;host adapters&rdquo; &middot; FR-201, FR-202, FR-204 &middot;
Article XII &middot; decisions C-1, C-4</div>`,
		footer: `Part of the <a href="index.html">adapter guides</a> · Summarizes
<a href="../../SPEC.html">docs/SPEC.html</a> (draft 0.2).`,
	}
	b.g.intro = []string{
		`<p>The <strong>git-worktree adapter</strong> is the no-host host: it binds an attempt to a
plain <code>git worktree</code> inside the repository's own object store and never talks to a
vendor. It is the default path for local, terminal-only sessions — any environment where
jiv can run <code>git</code>, it can adopt an attempt.</p>`,
		`<p>That reach has a price the claim states out loud: a worktree records <em>which files
changed</em> (tree-only coverage, FR-204) and nothing about <em>who</em> made each change.
There is no event stream to capture, so per-path authorship is <code>unknown</code> for every
path, and the only rationale is what the producer supplies on the command line. The guide
below runs the full journey on the sample repository, then shows the adapter refusing a
worktree it cannot honestly bind.</p>`,
	}

	// ---- setup ----
	b.heading("setup", "Set up the repository")
	b.para(`<p>The sample repository is a small Python package with one CI check script — the same
shape the <a href="../cli.html">CLI reference</a> uses, so the commands below compose with it.
Everything happens inside one scratch checkout.</p>`)
	b.stageSampleRepo(repo)
	runSilent(r, repo,
		"git init -q . && git add .",
		"git commit -qm 'seed the sample parser'",
	)

	b.heading("intent", "Create the intent")
	b.para(`<p>An intent is the unit of work the attempt will serve: a goal plus the footprint of
paths it may touch (FR-201). The scratch clock is pinned so every timestamp the transcripts
show is reproducible.</p>`)
	b.jivJSON(repo, pinned("14:00", jivBin, "init --principal user:vj@example.com"))
	intent := b.jivJSON(repo, pinned("14:01", jivBin, `intend "make the CSV reader stream lines" --footprint 'src/parser/**'`))
	intentID := jivID(intent["intent"])
	b.seed("intent-id", "sha256:"+intentID, intentID)

	// ---- adopt ----
	b.heading("adopt", "Adopt a worktree as the attempt")
	b.para(`<p>Create the worktree the way any terminal session would, then hand it to the adapter:
<code>jiv adopt --host git-worktree --locator ../wt-a</code> binds the attempt to that checkout —
the locator must be a linked worktree sharing the repository's object store (the refusals
section shows what happens when it is not). The attempt node records the host, the locator,
the base, and — because this adapter has no event stream — <code>coverage: tree-only</code>
(FR-204).</p>`)
	b.run(repo, "git worktree add ../wt-a -b wt-attempt")
	adopt := b.jivJSON(repo, pinned("14:02", jivBin, "adopt --host git-worktree --locator ../wt-a --intent sha256:"+intentID))
	attemptID := jivID(adopt["attempt"])
	b.seed("attempt-id", "sha256:"+attemptID, attemptID)

	// ---- edit ----
	b.heading("edit", "Make the change in the worktree")
	b.para(`<p>The producer works in the worktree like any git workspace: edit, add, commit. The
commit below is the attempt's candidate tree — the thing a claim will attest to.</p>`)
	b.file(wt+"/src/parser/reader.py", "wt-a/src/parser/reader.py", streamingReaderPy)
	runSilent(r, wt, "git add -A", "git commit -qm 'stream the reader'")
	b.run(repo, "git -C ../wt-a show --stat --oneline HEAD | head -4")

	// ---- claim ----
	b.heading("claim", "Claim the attempt")
	b.para(`<p><code>jiv claim</code> snapshots the candidate tree into the ledger: a signed,
content-addressed claim whose coverage, authorship and rationale come from the adapter.
With no event stream, authorship is <code>unknown</code> for every changed path — the claim
says so rather than guessing (FR-204, Article XII). <code>--stamp</code> lands the
<code>Jiv-Claim</code> trailer on a durable-line commit, and <code>--rationale</code> is the
producer's own note, stored verbatim and labelled <code>producer</code> (C-4).</p>`)
	claim := b.jivJSON(repo, pinned("14:05", jivBin,
		`claim --attempt sha256:`+attemptID+` --fulfills --stamp --rationale "Reader now streams line by line; the note is the producer's own words (C-4)."`,
	))
	claimID := jivID(claim["claim"])
	b.seed("claim-id", "sha256:"+claimID, claimID)

	// ---- verify + admit ----
	b.heading("decide", "The policy decision")
	b.para(`<p>Verification runs the repository's checks against the candidate tree and records
signed receipts; admission applies the policy. Both verdicts name the policy version —
FR-508's wording rule, enforced in the binary and in every page on this site.</p>`)
	b.jivJSON(repo, pinned("14:06", jivBin, "verify --claims sha256:"+claimID))
	b.jivJSON(repo, pinned("14:07", jivBin, "admit --mode local --claim sha256:"+claimID))

	// ---- fail closed ----
	b.heading("fail-closed", "Fail-closed: another repository's worktree")
	b.para(`<p>A worktree is only bindable when it shares the repository's object store. The adapter
refuses anything else with <code>E_HOST_UNREACHABLE</code> — an attempt must be attachable,
and a tree jiv cannot verify is not an attempt.</p>`)
	b.stage("git init -q ../other && git -C ../other commit -q --allow-empty -m 'a different repository'")
	runSilent(r, other, "git commit -q --allow-empty -m 'a different repository'")
	b.runExpect(repo, pinned("14:08", jivBin, "adopt --host git-worktree --locator ../other --intent sha256:"+intentID), 1)

	// ---- honesty ----
	b.heading("honesty", "What tree-only coverage means — and when to use this adapter")
	b.para(`<p>Tree-only coverage is the honest floor: the claim attests the exact candidate tree and
every changed path, and it marks every path's authorship <code>unknown</code>, because a
worktree cannot distinguish a human keystroke from an agent's. Nothing is inferred,
including rationale: the only labelled text on the claim is the producer's own
<code>--rationale</code> string.</p>`)
	b.para(`<p>Use this adapter when the attempt happened in an ordinary terminal session with no host
integration available, or when you specifically want the smallest capture surface (Article
XII: nothing beyond the tree is even observable to jiv). When the session runs inside
<a href="claude-code.html">Claude Code</a> or a <a href="codex-cloud.html">Codex cloud task</a>,
those adapters capture per-path authorship and event coverage the worktree cannot.</p>`)

	b.produced([]string{
		`<p>The sample repository, its check script and the second repository in the fail-closed
section are staged by the generator from the same bytes the page shows; the pinned clock
(<code>JIV_NOW</code>) keeps the intent's expiry and the receipt timestamps readable across
runs.</p>`,
	})
	return b.finish(jivBin)
}

// pinned prefixes a jiv command with the pinned clock, exactly as it executes.
func pinned(clock, jivBin, args string) string {
	return fmt.Sprintf("JIV_NOW=2026-09-24T%s:00Z %s %s", clock, jivBin, args)
}

// runSilent executes setup commands without recording them (the staged
// comment lines already describe them — the gencliref convention).
func runSilent(r *runner, dir string, cmds ...string) {
	for _, c := range cmds {
		if _, _, _, err := r.run(dir, c, nil); err != nil {
			panic(fmt.Sprintf("%s (in %s): %v", c, dir, err))
		}
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// jivID extracts the bare hex id from a JSON id field. jiv prints ids as
// "sha256:<hex>"; scenarios re-prefix explicitly so every command line reads
// uniformly.
func jivID(v any) string {
	s, _ := v.(string)
	return strings.TrimPrefix(s, "sha256:")
}
