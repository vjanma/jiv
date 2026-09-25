# Contract: ledger wire — node kinds, the edge set, chain semantics, D-19, tenancy, push

> **Version:** `contracts-v0.5` · **Owner:** WS1 (core ledger) · **Consumers:** WS6, WS7, WS9, WS10
> **Spec basis:** Draft 0.2 (`docs/SPEC.html` at `977b34a`) — Part III § Design (G-1..G-8), Article V (append-only ledger), Article VIII (admission protocol), the Storage section, NFR-02, NFR-03, NFR-05; `DECISIONS.md` D-11, D-12, D-13, D-19.
>
> **Change log**
> - `contracts-v0.5` — file added (WS1.4): the ledger wire contract the M0 freeze skipped. D-19 is settled as what merged code does; the wire set, G-1..G-8, tenant scoping and local→shared push are stated as projections of `internal/graph` and `internal/ledger`. Parity is enforced by `TestWireLedgerContractParity` in this directory.

This file is added under the freeze procedure of [`contracts/README.md`](../README.md): a new contract file landing with the `contracts-v0.5` tag, not a revision of a frozen file. **Additive and non-breaking:** no consumer exists yet — nothing built against this file ships in the current tree (BUILD-PLAN §5 WS1.4: WS6 consumes it for the server, WS7 for the viewer read API, WS9 for the SDKs, WS10 for conformance). A breaking change to it means a new `contracts-vX.Y` tag plus sign-off from every named consumer.

---

## Scope

The ledger wire: what a node is, how nodes chain, the closed node-kind and edge-relation sets, how graph invariants serialize against appends under concurrent writers (D-19), how a shared ledger scopes tenants, and the rules under which a local ledger may be pushed into a shared one. Anything not stated here (receipt shaping, forge check runs, viewer queries, token claims) belongs to the other contract files, not this one.

This contract is a **projection of live code** — `internal/graph/invariants.go`, `internal/graph/graph.go`'s single append path, and the `internal/ledger` backends. `TestWireLedgerContractParity` fails when prose and code drift apart in either direction: prose naming something the code no longer does, or code changing the wire without a contract revision. Where this file and the code disagree, the code wins and the mismatch becomes a named divergence note in [`contracts/README.md`](../README.md).

## The wire set

A node is a DSSE envelope whose payload is an in-toto statement (`payloadType: application/vnd.in-toto+json`); the statement's `predicateType` names one node kind, as a URL (`https://jiv.dev/<kind>/v0`). A node's id is the SHA-256 digest of the JCS-canonical statement bytes (RFC 8785) — the id is content, so a node cannot be edited in place without changing its id (Article V; D-11).

```yaml
# Closed sets — a node kind or edge relation outside these lists cannot be
# appended (fail closed, Article VII). Extracted and checked from
# internal/graph/invariants.go by TestWireLedgerContractParity.
node-kinds:
  - intent
  - attempt
  - event
  - claim
  - receipt
  - admission
  - revocation
  - lease
  - policy-node
  - audit
edge-relations:
  - child_of      # intent→intent, attempt→attempt (parent)
  - serves        # attempt→intent, claim→intent
  - resumes       # attempt→claim
  - of            # event→{intent, attempt, lease} target
  - from          # claim→attempt
  - sibling_of    # claim↔claim (symmetric, D-12)
  - supersedes    # claim→claim, policy-node→policy-node
  - reverts       # claim→claim
  - attests       # receipt→claim
  - under         # receipt→policy-node, admission→policy-node
  - satisfied_by  # admission→receipt
  - admits        # admission→claim
  - revokes       # revocation→admission
  - via           # revocation→claim (the revert claim)
  - held_by       # lease→intent
  - renews        # lease→lease
  - queried       # audit→node (one per queried node)
```

Both sets are closed. The graph layer rejects a statement whose kind or relations fall outside these lists (fail closed, Article VII) — there is no extensibility point at the wire level in v0. Consumers (WS6 HTTP shapes, WS7 viewer pages, WS9 SDK types, WS10 fixtures) treat both lists as closed and never widen them locally.

Edges are directional; `sibling_of` is the one symmetric relation, stored once per naming claim and derived in both directions by the index layer (D-12). Every edge target must already exist in the ledger when the node referencing it is appended (D-11, G-6 below).

## D-19 — invariants and the append transaction (settled)

D-19 (`DECISIONS.md`) left the shared-ledger writer a choice: move the invariant checks inside the append transaction, or serialize writers. The merged code (WS6.2) serializes writers. This contract settles D-19 as what the merged code does — not as new semantics.

- decision: serialize-writers
  at most one append transaction runs per ledger at a time; correctness comes from serialization plus an in-transaction head check, not from moving invariant reads into the transaction.
- mechanism-pg: the shared-ledger backend (`internal/ledger/pg`) takes `pg_advisory_xact_lock(hashtext(schema))` — a transaction-scoped advisory lock keyed by the tenant schema — as the first statement of the append transaction.
- mechanism-sqlite: the local backend (`internal/ledger/sqlite.go`) is consistent by the same effect: SQLite's database-level write lock serializes concurrent appends, so the in-transaction chain check is exact there too.
- evaluation-point: graph-level invariant checks (G-1..G-6, G-8) run outside the append transaction — `graph.Append` evaluates them over committed ledger state before calling `store.Append`; edge, path, identity, memo and policy index writes happen inside the transaction.
- arbitration: the append transaction re-checks `prev == head` inside the lock. A stale invariant read cannot commit: any intervening append advances the head, so the stale writer's prev no longer matches and it fails with `E_CHAIN_BROKEN` — exactly one writer wins the head, per the `ledger.Store.Append` contract.
- proof: `TestConcurrentWritersChainIntegrity` (`internal/ledger/pg/pg_test.go`) — parallel writers over one shared ledger, exactly one winner, losers rejected with `E_CHAIN_BROKEN`, the surviving chain verifies clean. The pg suite runs under `-race` in CI; that battery is the proof reference for this decision.

The pg backend's own D-19 note (`internal/ledger/pg/pg.go`, above `store.Append`) explicitly deferred this choice to this file; this section is that resolution of record. If a future NFR-01 latency measurement shows the serialize-plus-recheck pattern costs too much, D-19 is revisited HERE (new tag, consumer sign-off) — never silently in code.

## Graph invariants (G-1..G-8)

Each row restates an invariant from the spec's Part III § Design as a testable statement. The quote column is verbatim from `requirements.yaml`; the anchor column names the enforcement point in live code. `TestWireLedgerContractParity` fails if a quote drifts from `requirements.yaml`, if an anchor file disappears, or if a named enforcement point vanishes from its anchor.

| Id | Spec quote (requirements.yaml) | Enforced in | Must contain | Notes |
|---|---|---|---|---|
| G-1 | Every Claim has exactly one `from`, one `serves`, one `base`, one `candidate`; `base` and `candidate` differ (FR-305). | `internal/graph/invariants.go` | `"claim"` `E_MISSING_EDGE` `E_EMPTY_CLAIM` `E_PRODUCER_MISMATCH` | `from` must target an attempt and `serves` that attempt's own intent; identical base and candidate trees are `E_EMPTY_CLAIM` (FR-305) |
| G-2 | Every Receipt's `attests` target exists and the receipt's verifier identity differs from the claim's producer identity (FR-404). | `internal/graph/invariants.go` | `"receipt"` `E_SELF_VERIFY` | Article IV enforced in code, not policy; a receipt's memo key is sha256(check.id || check.version || JCS(inputs)) |
| G-3 | Every Admission has one `admits` and cites a Policy that was current at admission time; every Receipt in `satisfied_by` attests that same claim (FR-503). | `internal/graph/invariants.go` | `"admission"` `E_MISSING_EDGE` `E_RECEIPT_MISMATCH` | "current at admission time" is enforced as: the cited policy node exists in the ledger (all nodes are append-only, so existence implies earlier); satisfying receipts must attest the admitted claim |
| G-4 | At most one Admission per Claim; at most one non-revoked Admission per Intent unless the policy allows multiple (stacked claims). | `internal/graph/invariants.go` | `"admission"` `E_DUPLICATE_ADMISSION` | the per-claim half is enforced at append (E_DUPLICATE_ADMISSION) and again in admit's pre-check; the per-intent half is NOT enforced in v0 code — divergence note 7 in contracts/README.md |
| G-5 | `sibling_of` is symmetric and only between claims with the same `serves` target. | `internal/graph/invariants.go` | `"claim"` `E_SIBLING_INTENT` | symmetry is derived, not stored twice: a later claim names its earlier siblings, the index records both directions (D-12) |
| G-6 | The graph is acyclic over `child_of`, `supersedes`, `resumes`, `reverts`. | `internal/graph/invariants.go` | `"claim"` `E_MISSING_EDGE` | unconstructible by design: ids are content digests (D-11), so a node cannot reference one that does not already exist, and every edge target must exist (E_MISSING_EDGE); fixtures cyclic-supersedes and cyclic-child-of pin the rejection |
| G-7 | The `prev` chain of each ledger is unbroken and each node's stored digest equals the digest of its canonical bytes (NFR-03). | `internal/ledger/ledger.go` | `E_DIGEST_MISMATCH` `E_CHAIN_BROKEN` `E_CORRUPT` | the Store contract: id must equal the digest of the canonical statement, prev must equal the head, chain hash is sha256(prevChain || id); Open refuses a corrupt interior and names the first bad sequence |
| G-8 | No node carries a field outside its schema; unknown fields are rejected, not preserved (Article XII). | `internal/graph/graph.go` | `ValidateStatement` `schema.Validate` | the closed-fields gate and schema validation run on every append, before the graph invariants; a predicateType outside the kind registry is rejected |

## Tenant scoping (NFR-05)

A shared ledger (WS6) serves many tenants from one Postgres instance; isolation is by schema, enforced in the backend, not by convention.

- ledger-scope: one ledger per repository, one schema per tenant (spec Storage table); the pg backend's `Provision` creates the tenant schema, its tables, the append-only guards, and a restricted application role.
- runtime-isolation: every connection pins `search_path` to its tenant schema at the driver boundary, so unqualified names resolve inside the tenant's schema and cross-tenant reads have no surface.
- schema-identifier: tenant schema and role names are plain lower-case identifiers, validated fail-closed (`validIdent`) — injection into DDL or `SET search_path` is refused, not escaped.
- evidence-addressing: NFR-05's encrypted evidence with per-reference wrapped keys and tenant-scoped digest equality is T-35 — NOT implemented in v0; until then tree digests stay public in git (the spec threat model's stated exception).
- proof: `TestSchemaPerTenantIsolation` (`internal/ledger/pg/pg_test.go`).

## Local → shared push (Storage section)

The spec's Storage section: "Local and shared ledgers use the same schema; a local ledger can be pushed into a shared one because nodes are content-addressed and chained per writer." The rules a push implementation must satisfy, stated now so WS6 builds against them:

- rule: nodes are pushed in chain order and every node re-verifies the same guards as any local append — digest equality, prev == head, closed-schema validation, the invariants. A pushed node is indistinguishable from a locally created one.
- conflicting-prev: a node whose prev is not the shared head is a conflict and fails with `E_CHAIN_BROKEN` — the same named error any append produces; a push loser and a concurrent-writer loser are the same event.
- idempotent-retry: node ids are content digests, so re-pushing an already-recorded node is a no-op — the store's unique guard names it `E_DUPLICATE_NODE` and a push implementation treats that node as already accepted and continues.
- status: NOT IMPLEMENTED — no push verb, HTTP surface or store API exists in v0 code; implementing one (WS6.6) is a revision of this section under the freeze procedure, not silence.

---

Consumers build only against this file: WS6 maps these verbs and guards onto HTTP (its OpenAPI cites this file), WS7 reads through the same shapes, WS9 generates clients over WS6's surface, WS10 holds fixtures to these semantics. Nothing in this file grants a new capability to any surface.
