# GAPS.md — capability gaps vs the spec (T-61)

What the Codex cloud surfaces cannot (yet) supply against the adapter spec
(Draft 0.2, art_FRfrtqJ5). One row per gap, each naming the evidence that
would close it. Degradations are explicit, never silent: where a row below
applies, the adapter degrades the way the spec already provides for
(FR-204 tree-only coverage), and the shortfall is recorded rather than
papered over.

| # | Gap | What the spec wants | What is true today | Evidence that closes it |
|---|-----|---------------------|--------------------|--------------------------|
| G-1 | Product path has no events and no traces | Allowlisted action-evidence stream and session traces captured by default (C-4) | `codex://github/` tasks are observable only through the PR projection: base/head trees, no tool identity, timing, or exit state. The adapter supplies no synthetic events, ever; adopt and claim record coverage `tree-only` (FR-204) | ChatGPT-product docs (or observation) exposing an event stream for cloud tasks → add a `github`-source event projection and a fixture re-record |
| G-2 | ~~`partial` coverage has no producer~~ — closed by T-23, extended by WS4.3 | The coverage enum is `events \| partial \| tree-only` | `host.ClassifyCoverage` (PR #16, T-23) emits `partial` when events link only some changed paths or a capture gap exists; the codex-cloud adapter feeds it honestly — allowlisted events with content links, and `Gaps` (host.GapReporter, WS4.3) reports only the loss intervals the vendor's own seq numbering records (FR-502): a contiguous stream and the silent product path report none, and a stream whose seq cannot order the run fails closed (E_HOST_UNREACHABLE) | — |
| G-3 | OIDC derivation is a local-dev stand-in | Per-run agent tokens minted from the human's live OIDC session (C-3) | The token primitive (`internal/token`) carries the frozen WS3.1 claim set, but the principal comes from repo config / `JIV_PRINCIPAL` — the same stand-in D-16 uses for Sigstore | Live OIDC identity wiring (session → principal) → mint from the session and retire the stand-in |
| G-4 | Agents API event surface unconfirmed | Hosted sessions stream tool identity, timing, exit state | Whether the Agents API (public beta, Sep 10, 2026) exposes a per-session event stream is not established in primary docs as of 2026-09-24 (QUESTIONS.md O2). Fixtures define the shape; an absent stream degrades to tree-only | A live API docs check (follow-up task) → confirm the shape, re-record fixtures, or keep the sdk surface as the only full-stream path |
| G-5 | Materialize is a stub | `adopt --from-claim` materializes a claim's candidate tree into a new workspace | `Materialize` returns `E_NOT_IMPLEMENTED` naming T-53; only `adopt --from-claim` would call it, and that path is itself unimplemented | T-53 implements `adopt --from-claim` → the adapter's Materialize localizes the claim's tree the same way Attach does |
