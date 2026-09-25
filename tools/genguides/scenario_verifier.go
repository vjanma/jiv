package main

import (
	"os"
	"path/filepath"
)

// The verifier scenario's staged content: the repository's own policy (two
// matching tiers plus the fallback), and the three check scripts the tiers
// require. The check scripts are the same shape the CI wrapper uses: the
// verifier exports the candidate tree and runs the script inside it.
const (
	guideLintSh = `#!/bin/sh
# lint check: no TODOs left in the sources
set -e
if grep -rn 'TODO' src/parser/; then
  echo "lint: TODO left in sources"
  exit 1
fi
echo "lint: no TODOs"
`

	guideFormatSh = `#!/bin/sh
# format check (tier_cost 0: runs first)
set -e
grep -q 'def ' src/parser/reader.py
echo "format: ok"
`

	guideSecuritySh = `#!/bin/sh
# security-scan check: the fallback tier's marker scan
set -e
! grep -rn 'BEGIN PRIVATE KEY' . || { echo "embedded key material found"; exit 1; }
echo "security-scan: no findings"
`

	guidePolicyYAML = `# The repository's own policy (name@version is recorded on every receipt
# and admission). Tiers are evaluated in document order; the last tier is
# the fallback and is by convention the highest.
name: guide
version: 3
signed_by: role:security-owner
tiers:
  - name: mechanical
    classify: { paths: ["docs/**", "**/*.md"], max_lines: 50 }
    require_check: [{ check: format, tier_cost: 0 }]
  - name: review
    classify: { paths: ["src/**"], max_lines: 400 }
    require_check: [{ check: lint, tier_cost: 1 }, { check: ci, tier_cost: 2 }]
    require_distinct_verifier: { dimension: identity }
  - name: elevated
    require_check: [{ check: ci }, { check: lint }, { check: security-scan }]
retry: { max_inconclusive: 2 }
expiry: { claim_tree_ttl: 30d, evidence_ttl: 90d, advice_lookback: 180d }
deny: { paths: ["secrets/**"] }
`
)

// verifierScenario executes the verifier guide: a signed repository policy,
// checks executed and memoized by the gate, admission under the policy,
// the deny rule at claim time, and the unsigned-policy refusal.
func verifierScenario(opts GenerateOpts, jivBin string) guide {
	r := &runner{baseEnv: baseEnv()}
	work := filepath.Join(opts.Work, "verifiers")
	must(os.RemoveAll(work))
	repo := filepath.Join(work, "repo")
	wt := filepath.Join(work, "wt-a")
	for _, d := range []string{repo, wt} {
		must(os.MkdirAll(d, 0o755))
	}

	b := newBuilder(r, work)
	b.g = guide{
		title: "Verifier guide",
		path:  "verifiers.html",
		mapsTo: `<div class="maps-to"><span class="label">Maps to</span>
<code>docs/SPEC.html</code> Article X (rule kinds) &middot; FR-401..FR-409, FR-501..FR-503 &middot;
decision D-25 (signed policy flow)</div>`,
		footer: `Part of the <a href="adapters/index.html">adapter guides</a> · Summarizes
<a href="../SPEC.html">docs/SPEC.html</a> (draft 0.2) and
<a href="../policy-v0.md">docs/policy-v0.md</a>.`,
	}
	b.g.intro = []string{
		`<p>The <strong>verifier</strong> is the honest decision-maker: it runs the checks a policy
requires against a claim's candidate tree, records signed receipts, and hands the policy a
decision it can defend. Policies are YAML documents owned by the repository — this guide is
for the person who writes one. It walks a signed two-tier policy end to end: checks executing
and being memoized, admission under the policy, the <code>deny</code> rule refusing a claim at
claim time, and the unsigned-policy refusal that keeps the document honest.</p>`,
	}

	// ---- setup ----
	b.heading("policy", "Write the policy and sign it")
	b.para(`<p>A policy lives at <code>.jiv/policy.yaml</code>. It has a name, an integer version,
a <code>signed_by</code> identity, an ordered tier list, and document-level rules. Tiers are
evaluated in order; the first whose <code>classify</code> matches takes the claim; the last
tier is the fallback and is by convention the highest. A present-but-unsigned policy is
rejected — the gate never falls back to the default when a file exists (Article VII).</p>`)
	b.stageSampleRepo(repo)
	b.file(repo+"/.jiv/checks/lint.sh", ".jiv/checks/lint.sh", guideLintSh)
	b.file(repo+"/.jiv/checks/format.sh", ".jiv/checks/format.sh", guideFormatSh)
	b.file(repo+"/.jiv/checks/security-scan.sh", ".jiv/checks/security-scan.sh", guideSecuritySh)
	b.file(repo+"/.jiv/policy.yaml", ".jiv/policy.yaml", guidePolicyYAML)
	runSilent(r, repo,
		"git init -q . && git add .",
		"git commit -qm 'seed the sample parser'",
	)
	b.jivJSON(repo, pinned("17:00", jivBin, "init --principal user:vj@example.com --sign-policy"))
	b.para(`<p><code>--sign-policy</code> signs the policy document with the local keystore at
bootstrap (D-25's local flow — <a href="#d25">below</a> for what is and is not in this
build). Every receipt and admission records <code>guide@3</code>, so a verdict is always
attached to the exact policy version that produced it (FR-501).</p>`)

	// ---- journey ----
	b.heading("journey", "A claim through the review tier")
	b.para(`<p>The attempt edits <code>src/parser/reader.py</code> — the <code>review</code> tier
matches on <code>paths</code>, and its checks run by <code>tier_cost</code>, cheaper first
(FR-406): <code>lint</code> (cost 1) before <code>ci</code> (cost 2). The first permanent
failure would stop the run; here both execute and record signed receipts with memo keys.</p>`)
	intent := b.jivJSON(repo, pinned("17:01", jivBin, `intend "stream the CSV reader" --footprint 'src/parser/**'`))
	intentID := jivID(intent["intent"])
	b.seed("intent-id", "sha256:"+intentID, intentID)
	runSilent(r, repo, "git worktree add -q ../wt-a -b verify-attempt")
	adopt := b.jivJSON(repo, pinned("17:02", jivBin, "adopt --host git-worktree --locator ../wt-a --intent sha256:"+intentID))
	attemptID := jivID(adopt["attempt"])
	b.seed("attempt-id", "sha256:"+attemptID, attemptID)
	b.file(wt+"/src/parser/reader.py", "wt-a/src/parser/reader.py", streamingReaderPy)
	runSilent(r, wt, "git add -A", "git commit -qm 'stream the reader'")
	claim := b.jivJSON(repo, pinned("17:03", jivBin,
		`claim --attempt sha256:`+attemptID+` --fulfills --stamp --rationale "Reader streams; review tier expected."`,
	))
	claimID := jivID(claim["claim"])
	b.seed("claim-id", "sha256:"+claimID, claimID)

	b.heading("verify", "Run the checks")
	b.para(`<p><code>jiv verify</code> executes the tier's checks against the candidate tree — the
verifier exports the tree and runs each <code>.jiv/checks/&lt;id&gt;.sh</code> inside it with the
claim, check id, tree digest and a fresh execution id in the environment. Receipts are signed
by the verifier, never by the claim's producer (Article IV).</p>`)
	b.jivJSON(repo, pinned("17:04", jivBin, "verify --claims sha256:"+claimID))
	b.heading("memo", "Reuse: the memo key")
	b.para(`<p>Running verify again does not re-execute anything: a receipt's memo key covers the
check id, the policy version and the check's declared inputs, and the second run counts
memo hits instead (FR-402's shape, reused per D-22 — <a href="#fr402">below</a> for the open
question). Re-verification after a rebase uses the same keys, so only checks whose inputs
actually changed re-run.</p>`)
	b.jivJSON(repo, pinned("17:05", jivBin, "verify --claims sha256:"+claimID))
	b.heading("admit", "The admission decision")
	b.para(`<p>Admission applies the policy: every tier requirement must be met by receipts whose
subject is the claim. The decision names the policy version — the wording is enforced by the
binary (FR-508), and the same lint guards every page on this site.</p>`)
	b.jivJSON(repo, pinned("17:06", jivBin, "admit --mode local --claim sha256:"+claimID))

	// ---- deny ----
	b.heading("deny", "The deny rule: refused at claim time")
	b.para(`<p>Document-level <code>deny</code> paths are refused when the claim is made —
<code>E_DENY_PATH</code>, before any verification is spent — unless the claim's principal
carries the <code>unless_role</code>. The second attempt below adds a file under
<code>secrets/</code>.</p>`)
	intent2 := b.jivJSON(repo, pinned("17:07", jivBin, `intend "rotate the local dev key" --footprint 'secrets/**'`))
	intent2ID := jivID(intent2["intent"])
	b.seed("intent-2-id", "sha256:"+intent2ID, intent2ID)
	adopt2 := b.jivJSON(repo, pinned("17:08", jivBin, "adopt --host git-worktree --locator ../wt-a --intent sha256:"+intent2ID))
	attempt2ID := jivID(adopt2["attempt"])
	b.seed("attempt-2-id", "sha256:"+attempt2ID, attempt2ID)
	writeFileSilent(wt+"/secrets/key.txt", "not-a-real-key\n")
	runSilent(r, wt, "git add -A", "git commit -qm 'rotate the dev key'")
	b.runExpect(repo, pinned("17:09", jivBin, "claim --attempt sha256:"+attempt2ID+" --fulfills --rationale \"key rotation\""), 1)

	// ---- unsigned ----
	b.heading("unsigned", "The unsigned-policy refusal")
	b.para(`<p>The policy's signature is checked on every write verb. Move the signature aside and
the gate refuses — never falls back to <code>default@0</code> (Article VII), because a policy
document whose bytes cannot be attributed to its signer is not a policy.</p>`)
	b.run(repo, "mv .jiv/policy.yaml.sig .jiv/policy.yaml.sig.bak")
	b.runExpect(repo, pinned("17:10", jivBin, "verify --claims sha256:"+claimID), 1)
	b.run(repo, "mv .jiv/policy.yaml.sig.bak .jiv/policy.yaml.sig")

	// ---- kinds ----
	b.heading("kinds", "The ten rule kinds")
	b.para(`<p>Article X fixes the vocabulary at ten rule kinds; a policy may use them and nothing
else. Status in this build is stated per kind — three of them are specified but not yet
enforced, and the gate says so when it evaluates them.</p>`)
	b.para(`<table class="table-wrap"><thead><tr><th>#</th><th>Rule kind</th><th>What it does</th><th>In this build</th></tr></thead><tbody>
<tr><td>1</td><td><code>classify</code></td><td>assigns the claim to the first matching tier: <code>paths</code> globs, <code>max_lines</code>, <code>manifest_edit</code>, <code>policy_edit</code></td><td>live</td></tr>
<tr><td>2</td><td><code>require_check</code></td><td>a pass receipt for the named check; <code>version_min</code>; <code>tier_cost</code> orders execution</td><td>live</td></tr>
<tr><td>3</td><td><code>require_distinct_verifier</code></td><td>receipts differ from the producer on <code>identity</code> (always enforced, <code>E_SELF_VERIFY</code>), <code>principal</code>, or <code>model_family</code></td><td>live</td></tr>
<tr><td>4</td><td><code>require_second_opinion</code></td><td>a pass receipt for <code>review</code> from an agent verifier of a different model family</td><td>spec-ahead — the gate reports it unmet (T-33)</td></tr>
<tr><td>5</td><td><code>require_human</code></td><td>decision routes to a named role; on timeout, denies</td><td>spec-ahead — the gate reports <code>route</code>; resolution and timeout handling not merged</td></tr>
<tr><td>6</td><td><code>require_regeneration</code></td><td>an independent re-attempt must pass the same checks (FR-409)</td><td>spec-ahead — reported unmet (T-62)</td></tr>
<tr><td>7</td><td><code>lease</code></td><td>lease-protected paths; a claim outside the lease is <code>E_LEASE_HELD</code></td><td>live</td></tr>
<tr><td>8</td><td><code>retry</code></td><td><code>max_inconclusive</code> bounds retries per memo key; check-failure and policy-denial are permanent</td><td>live</td></tr>
<tr><td>9</td><td><code>expiry</code></td><td><code>claim_tree_ttl</code>, <code>evidence_ttl</code>, <code>advice_lookback</code></td><td>live</td></tr>
<tr><td>10</td><td><code>deny</code></td><td>listed paths are refused at claim time (<code>E_DENY_PATH</code>) unless the principal carries <code>unless_role</code></td><td>live</td></tr>
</tbody></table>`)

	// ---- spec-ahead ----
	b.heading("d25", "The signed-policy flow (D-25) — what is and is not in this build")
	b.para(`<p>Live in this build: the local DSSE flow you executed above —
<code>jiv init --sign-policy</code> signs the document with the local keystore (local-dev
Ed25519, <code>issuer: local-dev</code>), every write verb refuses an unsigned or unattributable
policy with <code>E_POLICY_UNSIGNED</code>, and the gate never falls back to the default when a
file exists. A policy edit is itself a governed change: a claim touching <code>.jiv/</code>
classifies to the last tier, and is governed by the policy version current <em>before</em> the
claim, never by the policy it carries.</p>`)
	b.para(`<p>Spec-ahead, not live: keyless Sigstore signing of policies (FR-302 — the
<code>SigstoreSigner</code> stub returns <code>E_NOT_IMPLEMENTED</code>), and the human
resolution surface for <code>require_human</code> routes (a routed decision waits; nothing yet
records the human's resolution or runs the timeout clock to denial). Until those land, this
page's executed transcripts are the whole truth of what the gate enforces — the three
spec-ahead rule kinds above never pass silently.</p>`)

	b.heading("fr402", "An open question this guide works around: FR-402 and G-3")
	b.para(`<p>Whether a memo-key receipt may be <em>reused</em> as a tier's evidence (FR-402's
&ldquo;or whose memo key matches&rdquo;) or must be freshly re-executed (G-3's reading) is a
recorded open decision: the current behavior memoizes executions and reuses receipts by memo
key (D-22's &ldquo;computation, not node&rdquo; workaround), and the workaround stands until
the spec question closes. The <code>memo_hits</code> transcript above is the workaround
working, not a settled semantics — flagged here rather than glossed.</p>`)

	b.produced([]string{
		`<p>The policy, check scripts and sample repository are staged by the generator from the
bytes shown; every receipt and decision above is the real binary's output under the pinned
clock.</p>`,
	})
	return b.finish(jivBin)
}
