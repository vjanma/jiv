# QUESTIONS.md — open questions and discrepancies, T-61

Recorded per the T-61 dispatch: ambiguity resolved toward the locked defaults,
never reopened; anything the working repo cannot settle from here lands in this
file with a working reading and a resolution condition.

## O1 — Spec Draft 0.2 vs. cited Draft 0.3

- **What the dispatch cites:** spec Draft 0.3 at `docs/jiv-spec-v0-2026-09.html`
  in the core repo; the core-repo URL arrived as an unfilled
  `<CORE_REPO_URL>` placeholder.
- **What the working repo has:** `docs/SPEC.html`, Draft 0.2.
- **Working reading:** Draft 0.2 is operative. Its C-1..C-7 decisions match the
  dispatch's locked defaults one for one, so nothing in the plan changes on this
  reading.
- **Resolves when:** the core-repo URL or a Draft 0.3 copy is provided. Any
  delta between 0.2 and 0.3 gets reviewed against the locked defaults at that
  point, not before.

## O2 — Agents API per-session event-stream shape unconfirmed

- **What is known:** the Agents API (public beta since Sep 10, 2026) exposes
  hosted Codex-harness sessions, but whether a per-session event stream carries
  tool identity, timing, and exit state is not established in primary docs as
  of 2026-09-24.
- **Working reading:** the recorded fixtures define the event contract for this
  task — see `fixtures/codex/` — and a surface that supplies no stream degrades
  coverage to `tree-only` (FR-204), never an error. Drift between a live stream
  and the fixtures is a fixture re-record plus a GAPS.md row, not a code path.
- **Resolves when:** live API docs are checked (a follow-up task, not a
  blocker — every test here is fixture-keyed and needs no live calls).

## O3 — No recorded Codex sessions exist in the repo

- **What is known:** every fixture is hand-authored and synthetic; real
  session recording (T-04) is blocked on consent per STATUS.md.
- **Working reading:** synthetic, provenance-marked fixtures (each carries
  `provenance: {source: "synthetic", note: ...}`) are the contract for now;
  they are re-recordable from live sessions whenever that unblocks, with no
  change to the doubles or the adapter.
- **Resolves when:** real recorded sessions can be added under
  `fixtures/codex/` alongside the synthetic ones.

## O4 — Surfacing trace-capture evidence: which frozen surface, if any

- **What is known:** trace capture (C-4) persists the allowlisted event
  stream as an evidence blob when the source supplies one. The node schema
  cannot carry a reference — `schemas/claim-v0.json` is frozen with
  `additionalProperties: false` — so the blob is recorded, not yet
  referenced: discoverable only by scanning the evidence store. Surfacing
  it on the claim output is a revision to the frozen `contracts/http/
  openapi.yaml`, which moves only with a version bump and consumer
  sign-off (the contracts-v0.2 precedent, PR #6).
- **Working reading:** PR 2 persists the blob and nothing more; surfacing
  is deferred until the admin/why surface (T-50 territory) or a
  contracts-v0.3 entry names a home for it. A first attempt surfacing it
  as `events_evidence` on ClaimOut was withdrawn in this PR in favor of
  not revising a frozen contract inside an adapter task.
- **Resolves when:** the orchestrator (or a follow-up task) decides the
  surface — claim output field, `why` output, or receipt-side — and the
  corresponding contracts entry lands with its version bump.

## Dispatch discrepancies (recorded, not reopened)

1. **Draft 0.3 vs Draft 0.2** — same as O1 above; the dispatch's citation could
   not be dereferenced because the core-repo URL arrived unfilled.
2. **"Mirror the Claude Code adapter"** — T-23 (Claude Code adapter) was never
   built; it is blocked in STATUS.md. The in-repo reference implementation is
   therefore the T-22 git-worktree adapter, and the dispatch's own
   parenthetical — token, trace capture, claim assembly, Jiv-Claim trailer,
   ledger submit — is taken as the responsibilities list for PR 2.

---

# QUESTIONS.md — conformance-suite readings (skeleton)

Twelve ambiguities in the normative text that the conformance suite had to
settle before fixtures could encode expected verdicts. Each records the
chosen reading — always the locked-default-consistent one — and the condition
that reverses it. Four were already recorded in BLOCKED.md; they are
cross-referenced, not re-argued.

## Q1 — admission-v0 `mode` enum (cross-ref BLOCKED.md D-07)

- **What is known:** the data-model sketch enumerates `forge | hosted`; the
  CLI contract table enumerates `forge | local`; the built schema (D-07)
  enumerates all three.
- **Reading:** the schema enum `forge | local | hosted` is normative; fixtures
  assert against the schema, not the sketches.
- **Reverses when:** a draft states the sketches supersede the schema, or the
  schema itself narrows.

## Q2 — event-v0 sketch vs recorded schema (cross-ref BLOCKED.md D-06)

- **What is known:** the spec sketch shows `Event { attempt, seq, at, … }`;
  the recorded schema carries `of: {kind, id}` because state machines name
  lease and intent events too.
- **Reading:** the schema wins (the methodology note makes schemas normative);
  fixtures assert `of`, never `attempt`.
- **Reverses when:** a draft restates the sketch as the intended shape.

## Q3 — FR-402 receipt reuse vs G-3 (cross-ref BLOCKED.md D-22)

- **What is known:** FR-402 reuses a receipt across claims with identical
  memo-key inputs; G-3 requires every receipt in `satisfied_by` to attest that
  same claim; receipt-v0's subject is one claim digest.
- **Reading:** D-22 — a memo hit mints a fresh receipt for the new claim with
  memoized executions copied; reuse is of computation, not of the node.
  Fixtures assert the fresh-receipt shape.
- **Reverses when:** a draft allows a receipt subject to list several claims.

## Q4 — Article VIII digest kinds vs commit references (cross-ref BLOCKED.md D-20)

- **What is known:** the closed digest-kind list cannot name a git commit,
  yet claim-v0 and admission-v0 carry commit references.
- **Reading:** D-20 — `git-commit-sha1` / `git-commit-sha256` join the closed
  list; fixtures use them for commit references.
- **Reverses when:** a draft redefines commit references as tree references.

## Q5 — Stale base: three readings of one situation

- **What is known:** FR-504 (decided C-5) says staleness produces a rebased
  superseding claim with changed-input re-verification; the existing
  `stale-base` fixture and `internal/verbs/admit.go` reject with `E_STALE`.
- **Reading:** both are conformant at their layers: `E_STALE` is the graph
  guard's verdict, the rebased superseding claim is the verb flow's. The
  FR-504 verb-level fixtures are `expected_failure` against today's binary,
  naming the implementing task.
- **Reverses when:** the owner reads C-5 as graph-level behavior only, or
  defers rebase to a post-v0 task — then the FR-504 fixtures re-encode.

## Q6 — Route naming drift

- **What is known:** FR-503 says the decision is "route-to-human";
  admission-v0, the state machine, the CLI table, and the code all say
  `route`.
- **Reading:** the wire value `route` is normative (every machine-readable
  surface agrees); "route-to-human" is prose. Fixtures assert `route`.
- **Reverses when:** a draft makes the FR-503 wording a wire value.

## Q7 — US-2 vs FR-508 summary wordings

- **What is known:** US-2 expects a status string "policy payments@12
  satisfied (2 of 2)"; FR-508 mandates "admitted under policy <name>@<version>"
  on every admission/status response. The code emits the FR-508 shape.
- **Reading:** FR-508 is normative (requirements chapter beats a story's
  illustrative string); the US-2 shape is an example, possibly of the
  unbuilt forge surface. Fixtures assert the FR-508 wording.
- **Reverses when:** the forge surface lands with the US-2 string and a draft
  marks both surfaces normative.

## Q8 — Host kind list: is `jj` a v0 kind?

- **What is known:** the adapter contract names five kinds including `jj`;
  in-scope lists three adapters and says Cursor "follows when a design
  partner needs it".
- **Reading:** the contract's closed list is normative — a fixture may
  reference `jj` — but no v0 fixture requires it; host-kind fixtures target
  registered adapters and record unregistered kinds as expected failures
  naming the adapter task.
- **Reverses when:** a draft trims the contract list to shipped adapters.

## Q9 — Lease management has no CLI contract

- **What is known:** FR-103 says the holder may release/renew; the CLI
  contract table has no lease flags; the code puts `--lease/--renew/
  --release/--break` under `intend` (D-26).
- **Reading:** D-26's placement is the contract; the verb-contract table
  (VC-1) is the normative home once the table includes lease flags. Fixtures
  drive the flags as implemented.
- **Reverses when:** a draft moves lease management to a ninth verb — at
  which point Article X's registry changes and so do the fixtures.

## Q10 — NFR-02 corruption detection is destructive to test

- **What is known:** "detect and refuse to open on interior corruption,
  reporting the first bad sequence" requires mutating a stored ledger — an
  implementation-agnostic suite needs a defined injection convention.
- **Reading:** answered by the suite spec's admin surface: the seeding verb's
  `--raw` mode appends without node validation, constructing invalid stored
  states without file surgery. NFR-02 fixtures are `deferred-surface` until
  the admin surface lands (PR 2), then become fixture-testable.
- **Reverses when:** a draft names a different corruption-injection
  convention.

## Q11 — Process requirements in a fixture suite

- **What is known:** Article IX's test-first sentence, Article XI
  benchmarking, NFR-01/07/08, SC-01..06 cannot be fixture-tested against a
  binary; a keyword sweep pulls them in anyway.
- **Reading:** answered by the `kind` field: `process` / `metric` /
  `deferred-surface` entries are excluded honestly in the coverage report —
  visible in their own section, never silently missing, never counted as
  failures.
- **Reverses when:** a draft defines binary-testable forms for them (e.g. a
  benchmark verb), at which point they convert to `kind: fixture`.

## Q12 — Concurrent admission vs G-4

- **What is known:** the edge-case table says a second concurrent admission
  "is recorded as stale and flagged for human resolution"; G-4 says at most
  one non-revoked admission per intent unless policy allows stacking.
- **Reading:** a `stale`-marked admission is not a second *valid* admission —
  G-4 counts non-revoked, non-stale admissions — so recording the stale
  second admission does not violate G-4. Fixtures assert: the stale admission
  is recorded, flagged, and the intent remains resolvable by a human.
- **Reverses when:** a draft defines `stale` as a revocation state, in which
  case the edge-case row needs re-reading against G-4.

## Q13 — Article X vs the admin seed surface

- **What is known:** the constitution closes the verb registry at exactly
  eight verbs and treats `init` as the bootstrap command that creates no
  ledger nodes; the conformance suite's seed surface
  (`jiv admin append-envelope`) appends ledger nodes and is neither verb
  nor init.
- **Reading:** Article X governs the agent-facing action registry — the
  eight verbs agents use in workflows. `admin` is a development/test
  bootstrap family like `init`/`version`/`help`: it refuses to run outside
  a conformance-marked repository (the `.jiv/conformance` marker), every
  seeded node gains an `admin_seeds` audit row, and the normal verb path
  never touches it. The reading is the suite spec §3's; implemented as PR 2.
- **Reverses when:** the owner reads Article X as governing all
  subcommands — the suite then falls back to re-expressing valid-node
  preconditions through the eight verbs and loses the invalid-node fixture
  class (the suite spec §3 prices that tradeoff).
