# STATUS

(summary written at end of run; see bottom of BUILD_LOG.md for progress)

| Task | Title | Status | Commit |
|------|-------|--------|--------|
| T-01 | Freeze schemas (claim, receipt, admission, revocation, intent, event, lease) as JSON Schema | done | 98e01c2 |
| T-02 | policy-v0 JSON Schema, prose semantics, example policy fixture | done | 98e01c2 |
| T-03 | Golden fixtures from an independent generator (valid, invalid, tampered, expired, stale, cyclic) | done | 18cb488 |
| T-04 | Agent-trace corpus (200 sessions, two hosts) | blocked | out of scope tonight (needs recorded sessions and consent) |
| T-05 | Conformance runner; fails against an empty stub | done | 18cb488 |
| T-10 | Canonicalization (JCS) and digests; node id | done | 9d3629f |
| T-11 | SQLite ledger: append, read, chain verification, corruption detection | done | bcc1279 |
| T-12 | Graph layer: node/edge types, invariants G-1..G-8, indexes | done | 3083085 |
| T-13 | Signing: DSSE, in-toto, local Ed25519 signer; SigstoreSigner stub | done | 1a3393c |
| T-14 | Action registry, eight verbs as typed functions, error shape, budget | done | 16f5051 |
| T-15 | Git content store: refs/jiv/claims/<id>, TTL sweeper | done | eed790b |
| T-20 | Intent registration, registry index, advice, parent intents | todo | |
| T-21 | Leases: grant, renew, release, expire, break; enforcement at claim | todo | |
| T-22 | Host adapter contract and git-worktree adapter | todo | |
| T-23 | Claude Code adapter | todo | out of tonight's scope |
| T-24 | claim: claim-v0 from attempt, authorship, siblings, supersedes, stamp, empty/deny rejection | todo | |
| T-25 | Single-writer enforcement and child attempts | todo | |
| T-30 | Policy loader, built-in default@0, classifier | done | 2dad17d |
| T-31 | Verification engine: required checks, memo keys, tier order, retry rule; shell verifier adapter | todo | |
| T-32 | CI wrapper verifier | todo | out of tonight's scope (shell verifier stands in) |
| T-33 | Second-opinion verifier | todo | out of tonight's scope |
| T-34 | admit --mode local: evaluation, decision, staleness, FR-508 lint | todo | |
| T-35 | Evidence store with encryption and tombstones | todo | out of tonight's scope |
| T-40 | HTTP API, Postgres backend | todo | out of tonight's scope |
| T-41 | Forge status check, GitHub App | todo | out of tonight's scope |
| T-42 | Generic webhook adapter | todo | out of tonight's scope |
| T-43 | Admission recording, sibling loss, intent fulfillment | todo | partly needed by admit --mode local |
| T-50 | why | todo | minimal path:line and claim-id resolution needed by the quickstart |
| T-51 | compare | todo | stub E_NOT_IMPLEMENTED |
| T-52 | revoke | todo | stub E_NOT_IMPLEMENTED |
| T-53 | adopt --from-claim | todo | out of tonight's scope |
| T-60 | MCP server | todo | out of tonight's scope |
| T-61 | Codex cloud adapter | todo | out of tonight's scope |
| T-62 | Regeneration verifier | todo | out of tonight's scope |
| T-63 | Adversarial fixtures, benchmarks | todo | out of tonight's scope |
| T-64 | Design-partner deployment | todo | out of tonight's scope |
