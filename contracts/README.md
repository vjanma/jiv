# Contracts — frozen at M0 (`contracts-v0.0`)

Cross-workstream contracts for jiv v0, per BUILD-PLAN §4. Baseline spec: **Draft 0.2**
(`docs/SPEC.html` at `977b34a`) — the newest spec that exists; every contract file cites
Draft 0.2 ids (FR / Article / D / G / NFR).

## The freeze rule

These files are **frozen at M0**: no revision during M1–M2 without an orchestrator
decision. A breaking change means a new tag plus sign-off from every named consumer —
never an in-place edit of a frozen contract while consumers build against it.

Each file carries its version (`contracts-v0.0`), owner workstream, consumers, and a
change log. When a contract must change: open an orchestrator decision, land the change
with a version bump and a change-log entry, and re-tag.

## Every workstream runs these tests

```sh
go test ./contracts/...
```

The contract tests are the freeze gate. They read `internal/` and `fixtures/` (parity is
checked against live code, not snapshots) and fail on drift in either direction:

| Test | What it enforces |
|---|---|
| `TestContractSchemasCompile` | All four contract schemas are valid Draft 2020-12 (`github.com/santhosh-tekuri/jsonschema/v6`). |
| `TestConformanceClaimFixturesValidateAgainstContractSchema` | Claim-shaped statements from `fixtures/conformance/` validate against the contract claim schema (expect-ok fixtures must validate; expect-fail fixtures may be rejected by invariants instead). |
| `TestClaimContractSchemaAgreesWithNodeSchema` | The contract claim schema and `schemas/claim-v0.json` reach the same accept/reject verdict on every statement in the conformance corpus — the contract is a projection of the node schema, not a fork. |
| `TestTokenSchemaAcceptReject` / `TestTokenExpiryIsASemanticVerifierCheck` | WS3.1 token claim set: valid tokens accepted; unknown fields, out-of-registry verbs, unprefixed identities, malformed times rejected; expiry comparison documented as the verifier's semantic check (JSON Schema 2020-12 has no clock keyword). |
| `TestOpenAPIParityWithRegistry` | `http/openapi.yaml` covers the live action registry one-to-one: path set, operation ids, request/response schema refs, default teaching-error response, `init`'s explicit no-auth override, bearer scheme, and the closed wire enums (D-07 mode, D-20 digest kinds, FR-204 coverage). Every In/Out component schema mirrors the Go struct's json fields exactly — names, kinds, and required-ness from `omitempty`. Falsifiable by construction: dropping an endpoint or renaming a field goes red. |
| `TestCLIContractParity` | `cli/commands.yaml` matches the hand-written `verbFlags` mapping field-for-field (parsed from `cmd/jiv/main.go`), `runInit`'s flag switch, `run()`'s global flags, and the registry's `Describe` output for every summary and example. |
| `TestWireLedgerContractParity` | `wire/ledger.md` is a projection of live code: the closed node-kind and edge-relation sets are extracted from `internal/graph/invariants.go`'s single write path and compared set-for-set; D-19's settled decision names mechanisms that must still exist (the pg advisory lock before the `prev==head` recheck, SQLite's write lock, invariant reads before `store.Append`, the `-race` proof test); every G-1..G-8 row quotes `requirements.yaml` verbatim and anchors to source containing the named enforcement points; tenant-scoping and push rules name real guards (`Provision`, `search_path`, `validIdent`, `E_CHAIN_BROKEN`, `E_DUPLICATE_NODE`), with a bidirectional drift trap on the push section's NOT IMPLEMENTED status (WS6.6). |

## Files

| File | Owner | Consumers | Draft 0.2 anchors |
|---|---|---|---|
| `schemas/claim.schema.json` | WS1 | WS2, WS4, WS5, WS6, WS7, WS9, WS10 | Article II (claims), FR-101..104, G-8 |
| `schemas/verdict.schema.json` | WS2 | WS5, WS6, WS7, WS8, WS9, WS10 | Article VII, FR-501..508, C-2 |
| `schemas/trace.schema.json` | WS4 | WS2, WS6, WS7 | Article XII, FR-301 (C-4), FR-204 |
| `schemas/token.schema.json` | WS3 | WS1, WS4, WS6, WS8, WS9 | Identity section (C-3), intersection rule |
| `http/openapi.yaml` | WS6 | WS7, WS8, WS9 | Article VI, Article X, FR-801..803 |
| `cli/commands.yaml` | WS5 | WS9, WS10, WS11 | Article VI, Article X, FR-801..804 |
| `wire/ledger.md` | WS1 | WS6, WS7, WS9, WS10 | Part III § Design (G-1..G-8), Article V, Article VIII, Storage section, NFR-02, NFR-03, NFR-05, D-19 |

## Divergence notes (documented, not silently forked)

1. **`verdict.schema.json` — `PolicyRef.tier`.** The Go policy type carries `tier`
   alongside `name`/`version`; `schemas/common-v0.json`'s `policyRef` definition does
   not. The contract verdict schema follows the Go shape, because the verdict wire is
   the `evaluate()` result (decision, unmet, satisfied, route, policy, state, mode) and
   the policy version is load-bearing for FR-508 wording. WS2.7 (FR-402 vs G-3) should
   reconcile the two definitions in a spec-draft recommendation.
2. **`trace.schema.json` — §0.2 resolved for M1 as C-4 rationale only.** The brief asked
   for session/reasoning traces by default; that contradicts Article XII (allowlist of
   action evidence "and nothing else by default"). The contract therefore carries
   allowlisted action-evidence fields plus tagged rationale (producer text and
   adapter-extracted final assistant message, each provenance-labelled) and **no raw
   transcript, prompt, stdin/stdout, environment, or fetched-content fields** —
   `additionalProperties: false` enforces the allowlist. A capture policy store stays
   out of the ledger (BUILD-PLAN §0.2 option (c)).
3. **Contract claim schema is self-contained.** `schemas/claim-v0.json` cross-references
   `common-v0.json` by absolute `$id`; the contract claim schema inlines its common
   definitions so any workstream can compile it alone. Equivalence with the node schema
   is enforced by `TestClaimContractSchemaAgreesWithNodeSchema`, not assumed.
4. **Token expiry is a verifier check, not a schema check.** The schema constrains
   syntax (RFC 3339); comparison against the verifier's clock is WS3.2 semantics. The
   test pins that split so no one "fixes" it into the schema.
5. **`compare` and `revoke` are frozen as endpoints despite being stubs.** The registry
   surface is the frozen surface; the verbs return `E_NOT_IMPLEMENTED` (T-51, T-52)
   until M3. The OpenAPI marks them.
6. **No registry↔schema mismatch surfaced during parity testing.** The parity tests
   pass against live code at `977b34a`; the only finding was transcription drift in the
   CLI table itself (truncated help strings), fixed by making the table the mirror and
   the test the enforcer.
7. **G-4's per-intent half is not enforced in code.** `wire/ledger.md` quotes G-4
   verbatim; the enforced half is the per-claim one (`E_DUPLICATE_ADMISSION` at append
   and again in admit's pre-check). The per-intent limit — "at most one non-revoked
   Admission per Intent unless the policy allows multiple (stacked claims)" — has no
   enforcement point anywhere in `internal/` at `51ae128`. Prose follows code; a
   stacked-claims implementation is a contract revision under the freeze procedure,
   not silence.

## Not in this freeze

The `contracts-v0.0` git tag is cut at merge, and the CI job that fails on untagged
contract diffs (BUILD-PLAN M0 exit) is added once the tag exists to diff against.
