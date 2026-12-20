# STATUS

**Read this first (2026-12-19):** the summary and table below are the record of the first overnight build on 2026-09-03 and are kept as written. Main has moved on since: `compare`, the Claude Code and Codex cloud adapters, the Postgres backend, OIDC token minting, the MCP server, forge tooling, the viewer and the generated clients have all landed. The current picture is the "What works today" table in [README.md](README.md).

**Summary (end of the overnight run, 2026-09-03T10:08Z):**

1. **Works:** the spec's quickstart end to end (`init`, `intend`, `adopt`, `claim --stamp`, `verify`, `admit --mode local`, `why path:line`), the conformance suite (36 of 36 fixtures against the graph layer, 0 of 36 against the stub), `go test ./...` green from a clean clone, README with the real transcript.
2. **Also works:** advice (overlaps, lost or revoked history, tier, leases), leases granted at intend and enforced at claim with holder and expiry named, child attempts for a second producer, deny paths, memoized receipts with the retry rule and stop-on-permanent-failure, staleness rejection at admit, sibling loss and intent fulfillment, TTL sweep of claim refs, budget truncation with steering, `--human`.
3. **Does not work or is stubbed:** `revoke`, `adopt --from-claim`, forge mode, HTTP API, MCP, Postgres, Claude Code and Codex adapters, Sigstore keyless signing (local-dev Ed25519 keys stand in), evidence encryption and tombstones, second-opinion and regeneration verifiers, per-node authorization and redaction in `why`. Each returns a named error citing its spec task.
4. **Look at first:** `DECISIONS.md` D-22 (receipt reuse vs G-3) and `BLOCKED.md` (three spec tensions), then `internal/verbs/admit.go` (record-then-fast-forward ordering) and `internal/graph/invariants.go` (every invariant in one place).
5. **Next tasks in order:** T-50 authorization and redaction, T-52 revoke, T-35 evidence encryption, then Phase 4.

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
| T-50 | why | in-progress | 2e1fe09: path:line, commit and claim-id resolution with audit entry; no per-node authorization or redaction yet |
| T-51 | compare | done | 75dcb10: per-claim paths/entities, receipts by check id, cost, rationale; E_TREE_EXPIRED on missing trees |
| T-52 | revoke | done | 2e1fe09 (stub: E_NOT_IMPLEMENTED names T-52) |
| T-53 | adopt --from-claim | blocked | out of scope tonight; adopt --from-claim returns E_NOT_IMPLEMENTED |
| T-60 | MCP server | done | stdio JSON-RPC 2.0 transport (MCP 2025-06-18/2025-03-26/2024-11-05), exactly eight registry-projected tools with derived descriptions and input schemas, FR-802 error mapping (protocol error for unknown tool, isError result for verb refusals), generated golden tool list (#41) |
| T-61 | Codex cloud adapter | done | fixture corpus, vendor double, real-ledger mock (#2); adapter, per-run token, verb seams, GAPS/DECISIONS/QUESTIONS (#14); three-source E2E through admit, durable-line workspace fix, reconciliation (#24) |
| T-62 | Regeneration verifier | todo | out of tonight's scope |
| T-63 | Adversarial fixtures, benchmarks | todo | out of tonight's scope |
| T-64 | Design-partner deployment | todo | out of tonight's scope |
