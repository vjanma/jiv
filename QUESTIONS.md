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

## Dispatch discrepancies (recorded, not reopened)

1. **Draft 0.3 vs Draft 0.2** — same as O1 above; the dispatch's citation could
   not be dereferenced because the core-repo URL arrived unfilled.
2. **"Mirror the Claude Code adapter"** — T-23 (Claude Code adapter) was never
   built; it is blocked in STATUS.md. The in-repo reference implementation is
   therefore the T-22 git-worktree adapter, and the dispatch's own
   parenthetical — token, trace capture, claim assembly, Jiv-Claim trailer,
   ledger submit — is taken as the responsibilities list for PR 2.
