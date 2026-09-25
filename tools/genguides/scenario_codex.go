package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"jiv.dev/jiv/contracts-provisional/codexfake"
)

// codexScenario executes the Codex Cloud adapter guide: the vendor double
// serving a recorded synthetic run, adoption with vendor-supplied trees,
// the vendor's own sequence-gap accounting, and the fail-closed refusals
// (unset endpoint, malformed event ordering).
func codexScenario(opts GenerateOpts, jivBin string) guide {
	r := &runner{baseEnv: baseEnv()}
	work := filepath.Join(opts.Work, "codex")
	must(os.RemoveAll(work))
	repo := filepath.Join(work, "repo")
	must(os.MkdirAll(repo, 0o755))

	// The vendor double serves the embedded synthetic run over real HTTP;
	// the jiv subprocess talks to it exactly as it would talk to the vendor.
	fs, err := codexfake.LoadEmbedded()
	if err != nil {
		panic(err)
	}
	var gap *codexfake.Fixture
	for _, f := range fs {
		if f.Name == "sdk-run-event-gap.json" {
			gap = f
		}
	}
	if gap == nil {
		panic("embedded fixture sdk-run-event-gap.json not found")
	}
	srv, err := codexfake.New(gap)
	if err != nil {
		panic(err)
	}
	defer srv.Close()

	b := newBuilder(r, work)
	b.g = guide{
		title: "Codex Cloud adapter",
		path:  "adapters/codex-cloud.html",
		mapsTo: `<div class="maps-to"><span class="label">Maps to</span>
<code>docs/SPEC.html</code> &ldquo;host adapters&rdquo; &middot; FR-201..FR-203, FR-205, FR-502 &middot;
Article XII &middot; decisions C-1, C-4, D-30 (network discipline)</div>`,
		footer: `Part of the <a href="index.html">adapter guides</a> · Summarizes
<a href="../../SPEC.html">docs/SPEC.html</a> (draft 0.2).`,
	}
	b.g.intro = []string{
		`<p>The <strong>Codex Cloud adapter</strong> adopts attempts produced as vendor cloud tasks.
Instead of capturing from inside a session, it reads the run from the vendor's task API: task
metadata, the base and candidate trees, and the run's event stream. It is the first network
code in the tree — stdlib <code>net/http</code>, adapter-local behind the
<code>TaskSource</code> boundary, reaching nothing else (D-30) — and the endpoint is
configured, never defaulted: <code>JIV_CODEX_ENDPOINT</code> unset fails closed.</p>`,
		`<p>The guide below adopts a recorded synthetic run served by the vendor double
(<code>contracts-provisional/codexfake</code> — provenance-marked, never a live vendor call),
claims it with the vendor's trees, and shows the two fail-closed paths: no endpoint configured,
and an event stream whose sequence numbering cannot order the run.</p>`,
	}

	// ---- setup ----
	b.heading("setup", "Point jiv at the task source")
	b.para(`<p>The double serves the run <code>codex://sdk/acme/widget-repo/run_4gT8</code>: task
metadata (model, status, the run's final message), base and candidate trees materialized as
real git objects, and the event stream. In production this URL is the vendor's API; here it is
a local fixture server. The endpoint address is normalized to a token — it changes every run,
and nothing in the ledger depends on it.</p>`)
	b.seed("codex-endpoint", srv.URL())
	b.stageSampleRepo(repo)
	runSilent(r, repo,
		"git init -q . && git add .",
		"git commit -qm 'seed the sample parser'",
	)
	b.jivJSON(repo, pinned("16:00", jivBin, "init --principal user:vj@example.com"))
	intent := b.jivJSON(repo, pinned("16:01", jivBin, `intend "harden the client retry path" --footprint 'src/**'`))
	intentID := jivID(intent["intent"])
	b.seed("intent-id", "sha256:"+intentID, intentID)

	// ---- adopt ----
	b.heading("adopt", "Adopt the cloud run")
	b.para(`<p>Adoption fetches the task, re-verifies every fetched object against the digest it was
fetched under (a byte off is <code>E_TREE_MISMATCH</code> before anything is trusted), and
binds the attempt to the vendor's base and candidate trees. The locator names the vendor
surface and task id; the intent is yours.</p>`)
	adopt := b.jivJSON(repo, pinnedS("16:02", jivBin, "adopt --host codex-cloud --locator codex://sdk/acme/widget-repo/run_4gT8 --intent sha256:"+intentID, srv.URL()))
	attemptID := jivID(adopt["attempt"])
	b.seed("attempt-id", "sha256:"+attemptID, attemptID)

	// ---- claim ----
	b.heading("claim", "Claim the run")
	b.para(`<p>The claim inherits the run's evidence: the candidate tree, per-path changes, and
coverage derived from the event stream. The vendor's sequence numbering is the record of what
it delivered — this run's events are seq 1, 2 and 5, so the vendor itself reports the loss of
3 and 4, and the adapter turns that into a declared gap interval, not a guess. Paths changed
inside the gap are attributed <code>unknown</code> (FR-502). The run's final message is the
surface's one producer statement, extracted verbatim and labelled
<code>adapter-extracted</code>; <code>--rationale</code> adds the producer's own note beside
it (C-4).</p>`)
	claim := b.jivJSON(repo, pinnedS("16:05", jivBin,
		`claim --attempt sha256:`+attemptID+` --fulfills --stamp --rationale "Vendor run adopted; gap between seq 2 and 5 is the vendor's own record."`,
		srv.URL()))
	claimID := jivID(claim["claim"])
	b.seed("claim-id", "sha256:"+claimID, claimID)
	b.jivJSON(repo, pinnedS("16:06", jivBin, "verify --claims sha256:"+claimID, srv.URL()))

	// ---- admission boundary ----
	b.heading("admission-boundary", "Admitting a vendor attempt in local mode")
	b.para(`<p>Rebased admission (FR-504) replays the attempt's committed work in its own
workspace, and in this build that replay goes through the attempt's local locator. A vendor
run's workspace lives on the vendor's side — the locator <code>codex://…</code> is not a
local checkout — so a local-mode admission of this claim fails closed rather than guessing:</p>`)
	b.runExpect(repo, pinnedS("16:07", jivBin, "admit --mode local --claim sha256:"+claimID, srv.URL()), 1)
	b.para(`<p>The refusal is the boundary of the current build, stated by the binary itself:
verification and receipts work anywhere (they run against the materialized candidate tree),
but the rebase-and-supersede step of admission needs a workspace it can rebind. The full
admission journey — including rebased admission on an attempt whose workspace is local — is
the <a href="../verifiers.html">verifier guide</a>. The forge-mode surface for hosted attempts
(check-run delivery, T-41, merged as a library surface; <code>admit --mode forge</code>
remains a stub) is where this boundary closes.</p>`)

	// ---- fail closed ----
	b.heading("fail-closed", "Fail-closed: no endpoint, and a stream that cannot be ordered")
	b.para(`<p>Two refusals bracket every honest read of a vendor stream. Without
<code>JIV_CODEX_ENDPOINT</code> the adapter reaches nowhere and says so — there is no default
vendor host (D-30). And an event stream whose sequence cannot order the run — here the double
serves seq 1, 5, 2 — is refused outright: coverage classification needs an order, and an
unordered stream cannot support one.</p>`)
	b.runExpect(repo, pinnedS("16:08", jivBin, "adopt --host codex-cloud --locator codex://sdk/acme/widget-repo/run_4gT8 --intent sha256:"+intentID, ""), 1)

	srvBad := mustStartBadServer(gap)
	defer srvBad.Close()
	b.seed("codex-endpoint-bad", srvBad.URL())
	b.runExpect(repo, pinnedS("16:09", jivBin, "adopt --host codex-cloud --locator codex://sdk/acme/widget-repo/run_4gT8 --intent sha256:"+intentID, srvBad.URL()), 1)

	// ---- honesty ----
	b.heading("honesty", "Whose word the gaps are on")
	b.para(`<p>Gap intervals come from the vendor's own sequence numbering (FR-502): a contiguous
stream yields no gaps, and the adapter never invents one. The corollary is stated plainly — a
silent loss the vendor does not record is invisible to jiv; the sequence numbering is declared
trust, bounded by the digest re-verification every fetched tree and blob must survive
(<code>E_TREE_MISMATCH</code>) and by the ordering check above. What the vendor could forge is
a consistent-looking stream, which is what the <a href="../verifiers.html">verifier tiers</a>
and second opinions are for.</p>`)
	b.para(`<p>What the stream cannot prove: tool arguments and outputs never leave the vendor —
only the allowlisted identity fields (seq, time, tool, action, exit state) and links. The run's
final message is the one piece of producer text the surface offers, stored verbatim and
labelled; jiv composes nothing.</p>`)

	b.produced([]string{
		`<p>The task source on this page is the vendor double from
<code>contracts-provisional/codexfake</code> serving the embedded synthetic fixture
<code>sdk-run-event-gap.json</code> (provenance: <code>synthetic-hand-authored</code>) over
real HTTP on localhost; the malformed-ordering refusal serves the same run with its event
sequence reordered. Endpoint addresses are normalized to tokens — they bind to ephemeral
ports and carry no meaning.</p>`,
	})
	return b.finish(jivBin)
}

// mustStartBadServer starts a second double serving the same run with the
// event sequence reordered (seq 1, 5, 2) — a stream that cannot order the
// run. The adapter must refuse it.
func mustStartBadServer(gap *codexfake.Fixture) *codexfake.Server {
	raw, err := json.Marshal(gap)
	if err != nil {
		panic(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		panic(err)
	}
	events, _ := m["events"].([]any)
	if len(events) < 3 {
		panic("gap fixture has fewer than three events")
	}
	events[1], events[2] = events[2], events[1]
	m["events"] = events
	reordered, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	f, err := codexfake.Parse("malformed-ordering.json", reordered)
	if err != nil {
		panic(fmt.Sprintf("reordered fixture rejected by the double: %v", err))
	}
	s, err := codexfake.New(f)
	if err != nil {
		panic(err)
	}
	return s
}

// pinnedS is pinned() with the endpoint env appended, exactly as executed.
// An empty endpoint renders the command without it — the unset-endpoint case.
func pinnedS(clock, jivBin, args, endpoint string) string {
	if endpoint == "" {
		return pinned(clock, jivBin, args)
	}
	return fmt.Sprintf("JIV_NOW=2026-09-24T%s:00Z JIV_CODEX_ENDPOINT=%s %s %s", clock, endpoint, jivBin, args)
}
