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
| T-20 | Intent registration, registry index, advice, parent intents | done | 2e1fe09 |
| T-21 | Leases: grant, renew, release, expire, break; enforcement at claim | done | 2e1fe09 |
| T-22 | Host adapter contract and git-worktree adapter | done | 2e1fe09 |
| T-23 | Claude Code adapter | blocked | out of scope tonight |
| T-24 | claim: claim-v0 from attempt, authorship, siblings, supersedes, stamp, empty/deny rejection | done | 2e1fe09 |
| T-25 | Single-writer enforcement and child attempts | done | 2e1fe09 |
| T-30 | Policy loader, built-in default@0, classifier | done | 2dad17d |
| T-31 | Verification engine: required checks, memo keys, tier order, retry rule; shell verifier adapter | done | 2e1fe09 |
| T-32 | CI wrapper verifier | blocked | out of scope tonight; shell verifier .jiv/checks/<id>.sh stands in |
| T-33 | Second-opinion verifier | blocked | out of scope tonight; admit reports require_second_opinion as unmet |
| T-34 | admit --mode local: evaluation, decision, staleness, FR-508 lint | done | 2e1fe09 |
| T-35 | Evidence store with encryption and tombstones | blocked | out of scope tonight; evidence stored plaintext under .jiv/evidence (D-27) |
| T-40 | HTTP API, Postgres backend | todo | out of tonight's scope |
| T-41 | Forge status check, GitHub App | todo | out of tonight's scope |
| T-42 | Generic webhook adapter | todo | out of tonight's scope |
| T-43 | Admission recording, sibling loss, intent fulfillment | in-progress | 2e1fe09 (local mode: sibling loss and intent fulfillment derived; no forge event) |
| T-50 | why | in-progress | 2e1fe09 (path:line, commit and claim-id resolution, audit entry; no per-node authorization or redaction yet) |
| T-51 | compare | done | 2e1fe09 (stub: E_NOT_IMPLEMENTED names T-51) |
| T-52 | revoke | done | 2e1fe09 (stub: E_NOT_IMPLEMENTED names T-52) |
| T-53 | adopt --from-claim | blocked | out of scope tonight; adopt --from-claim returns E_NOT_IMPLEMENTED |
| T-60 | MCP server | todo | out of tonight's scope |
| T-61 | Codex cloud adapter | todo | out of tonight's scope |
| T-62 | Regeneration verifier | todo | out of tonight's scope |
| T-63 | Adversarial fixtures, benchmarks | todo | out of tonight's scope |
| T-64 | Design-partner deployment | todo | out of tonight's scope |
