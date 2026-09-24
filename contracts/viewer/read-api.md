# Contract: viewer read-API — read-only query mapping for the web ledger viewer

> **Version:** `contracts-v0.3` · **Owner:** WS7 (web ledger viewer) · **Consumers:** WS6
> **Spec basis:** Draft 0.2 (`docs/SPEC.html` at `977b34a`, byte-identical at `725dc49` and `6768e31`) — US-3, US-4; Articles I, III, VI, X, XII; FR-701..704, FR-408, FR-508; C-4.
> **Frozen surfaces mapped onto:** [`contracts/http/openapi.yaml`](../http/openapi.yaml) (the registry API), [`contracts/cli/commands.yaml`](../cli/commands.yaml); frozen schemas [`claim`](../schemas/claim.schema.json), [`verdict`](../schemas/verdict.schema.json), [`trace`](../schemas/trace.schema.json), [`token`](../schemas/token.schema.json); token semantics per [`contracts/identity/tokens.md`](../identity/tokens.md).
>
> **Change log**
> - `contracts-v0.3` — initial freeze (WS7.1): the five viewer query families of BUILD-PLAN §4 mapped onto `/v0/why` and `/v0/compare`; the read-only rule; FR-703 authorization rendering (locked nodes); the honest read-surface gaps.

This file is added under the freeze procedure of [`contracts/README.md`](../README.md): a new
contract file landing with the `contracts-v0.3` tag — the next free version after WS3.1's
`contracts-v0.1`; `contracts-v0.2` was claimed by the admin-seed contract PR in the same
window — not a revision of a frozen file; this change touches no frozen file.
Breaking changes to it mean a new `contracts-vX.Y` tag plus sign-off from every named consumer.

## 1. Purpose and scope

The web ledger viewer (BUILD-PLAN WS7) is the auditor actor's read-only surface (US-3) and the
reviewer's evidence surface for choosing between sibling attempts (US-4). Draft 0.2 deliberately
leaves out "a graphical interface" (What it deliberately leaves out; Out of scope (v0)); the
BUILD-PLAN §0.3 resolution makes a viewer legal by constraining it to read-only browsing over the
same JSON surfaces the CLI exposes, with no capability the CLI lacks (Article VI — a violation is
a logged defect).

This contract is that resolution made checkable. It maps every viewer query onto the frozen
registry endpoints and their exact output shapes. It defines **no new endpoint, no new shape, and
no datum the registry does not return**. Where a page needs something no read shape carries, §9
records the gap instead of inventing a surface.

## 2. The read-only rule

1. The viewer calls exactly two registry endpoints: `/v0/why` and `/v0/compare` (the Article X
   verbs `why` and `compare`). It never calls a mutating verb: `intend`, `adopt`, `claim`,
   `verify`, `admit` and `revoke` create ledger nodes or move refs. Article VI parity holds by
   construction — `jiv why` and `jiv compare` are the CLI's only read surfaces too.
2. Every viewer page is a projection of registry responses in their frozen component shapes
   (`WhyOut`, `CompareOut`, and the schemas they reference). Rendering may subset, arrange and
   label; it may not add fields, merge records into new records, or recompute provenance the
   ledger did not state.
3. State shown on any page is ledger state as returned by these shapes — never derived from git
   metadata (Article I: the ledger is the graph; git is a projection).

## 3. Query map (machine-readable)

The authoritative mapping, one entry per viewer query family (BUILD-PLAN §4 row
`contracts/viewer/read-api.md`). `TestViewerReadAPIContractParity` in `contracts/` parses this
block and fails the build if a mapped endpoint does not exist in the frozen OpenAPI with the named
operationId, if an endpoint outside the read-only pair is referenced, if a referenced shape is not
a frozen component schema, or if a query family is missing.

Read-only allowlist enforced by the same test: every mapped `endpoint` must be one of
`/v0/why`, `/v0/compare`.

```yaml
x-jiv-query-map:
  - query: why-chain
    endpoint: /v0/why
    operation: why
    composed: false
    spec: "FR-701..703, US-3"
    shapes: [WhyOut, ResolvedOut, AdmissionOut, ClaimSummary, IntentSummary, ReceiptOut, SiblingOut, RevocationOut, Error]
  - query: claim-packet
    endpoint: /v0/why
    operation: why
    composed: false
    spec: "FR-701 (claim-id form); C-4 rationale via trace contract"
    shapes: [WhyOut, ResolvedOut, AdmissionOut, ClaimSummary, IntentSummary, ReceiptOut, SiblingOut, RevocationOut, Error]
  - query: verdict-list
    endpoint: /v0/why
    operation: why
    composed: true
    spec: "US-3 sibling outcomes; no list endpoint exists — see §9.1"
    shapes: [WhyOut, SiblingOut, AdmissionOut, Error]
  - query: dag-page
    endpoint: /v0/why
    operation: why
    composed: true
    spec: "US-3 chain; Article VI parity"
    shapes: [WhyOut, IntentSummary, ClaimSummary, SiblingOut, AdmissionOut, Error]
  - query: admit-reject-diff
    endpoint: /v0/compare
    operation: compare
    composed: false
    spec: "FR-704, US-4 (T-51 stub until M3)"
    shapes: [CompareOut, Error]
```

## 4. Why chains (US-3, FR-701..703)

Query `why-chain` — `POST /v0/why`, `target` = `path:line`, commit digest, or claim id.

- The chain renders **in US-3's order**: the admission (`admission`), the claim (`claim`), the
  intent (`intent`), each receipt with its policy version and current status (`receipts[]`,
  `ReceiptOut.policy`, `ReceiptOut.status`), the sibling claims with their outcomes
  (`siblings[]`, `SiblingOut.state`), and any revocation (`revocation`).
- `resolved` (FR-701's resolution step) is rendered as the target's provenance: the commit, the
  `Jiv-Claim` trailer, the claim id — or nothing, per FR-702 (§7.1).
- `chain[]` (the prev-chain node ids back from the audit entry) MAY render as the chain's
  integrity strip; `audit` is the AuditEntry node this query appended (FR-703), rendered as the
  query's own audit line.
- `warnings[]` render verbatim.

## 5. Claim packets

Query `claim-packet` — `POST /v0/why` with `target` = claim id. The packet is the same `WhyOut`
centered on the claim: `ClaimSummary` (producer, principal, host, base/candidate trees,
`changed_paths`, `coverage`, `rationale`, `fulfills`, `supersedes`, `created`), plus the admission,
intent, receipts, siblings and revocation sections of §4.

- `rationale` entries are C-4 assertions — producer-supplied text or adapter-extracted final
  assistant messages, each provenance-labelled at capture time (`contracts/schemas/trace.schema.json`).
  The viewer renders them **labelled as assertions**, never as verified fact and never jiv-composed.
- Receipts render with their policy versions (`ReceiptOut.policy`) and the FR-408 overlay (§6.2).

## 6. Verdict rendering (the wording the ledger owns)

1. **FR-508 text is rendered verbatim.** A verdict is shown as the `text` field the ledger
   returned (`admitted under policy <name>@<version> ...`) — never re-worded, never summarized
   into the viewer's own prose. The viewer's chrome must itself obey Article III (via FR-508): no
   viewer string says "verified", "correct" or "safe" without a policy name and version adjacent.
   The policy reference adjacent to every verdict comes from the response's `policy` field
   (`PolicyRef`), never from viewer-side memory.
2. **FR-408 overlay is rendered verbatim.** A receipt whose evidence expired or was tombstoned
   shows the ledger's `status` — `pass; evidence expired` (D-23) — with the receipt metadata
   retained (`ReceiptOut.receipt`, `check`, `verifier`, `issued`, `expires`), exactly as the CLI
   must show it ("on every surface").
3. Decisions render from the closed enums the shapes carry (`AdmissionOut.decision`
   admit|deny|route; `SiblingOut.state`), never from viewer-side remapping.

## 7. Edge cases the viewer must render honestly

1. **No record (FR-702).** `record: "none"` renders as "no jiv record" with the response's `why`
   reason. The viewer does not infer provenance from commit metadata — no "authored by" panel from
   git log, no guessing from blame. US-3's second scenario verbatim.
2. **Force-push.** `admission.commit_reachable_from_durable_line: false` renders the admission
   commit as not reachable from the durable line (spec edge case), alongside any `warnings[]`.
3. **Signer revoked after admission.** Where the ledger reports it (spec edge case; WS3.3), the
   viewer displays `signer revoked after admission` on the affected signature — the signature
   itself stays valid; the viewer does not retro-mark admitted records as invalid.
4. **Coverage honesty (FR-204).** `coverage` renders as carried — `events`, `partial`, or
   `tree-only` — including on sibling rows; a tree-only attempt is never styled as event-verified.
5. **Stubs are shown as stubs.** `compare` is `E_NOT_IMPLEMENTED` (T-51) in this build; the
   admit-reject-diff page renders the named teaching error (§10) rather than an empty diff or a
   viewer-side reconstruction.

## 8. Authorization and redaction (FR-703)

1. **The caller is the viewer's user, not the viewer.** Every call carries a bearer token whose
   claim set is frozen in `contracts/schemas/token.schema.json` with semantics in
   `contracts/identity/tokens.md` (principal, agent_id, scope, expiry; the
   intersection rule of C-3 — effective permission is principal ∩ agent ceiling ∩ task scope,
   never the union). The token's `scope` must carry grants for the verbs the viewer calls
   (`why`, `compare`). Authorization is the ledger's per-node check against that caller identity
   (FR-703) — the viewer performs no authorization of its own and never widens a token.
2. **Redacted stubs render as locked nodes.** When the ledger returns a node as
   `{id, redacted: true}` (FR-703's redaction; T-50 remainder), the viewer renders a locked node:
   its position in the chain and its edges stay visible — the shape of the chain is preserved —
   and the content is a locked placeholder carrying the node's `id` and the `redacted: true` mark.
   The viewer must not style a redacted node as absent, must not guess its kind from position,
   and must not attempt to reconstruct its content from other responses or surfaces: per-node
   authorization is the ledger's decision, and walking around it would defeat the threat-model row
   "Unauthorized provenance traversal".
3. **Audit trail (FR-703).** Every `why` call appends an AuditEntry (`WhyOut.audit`). Browsing
   therefore writes audit nodes; the viewer renders each query's audit line in the page it served,
   so an auditor's own session is itself provenance-visible.

## 9. What the read surface does not provide (honest gaps)

Recorded so nobody "fixes" them viewer-side:

1. **No bulk enumeration.** The frozen registry has no list verb (Article X: exactly eight; none
   lists a graph neighborhood). Verdict lists and DAG pages are therefore **compositions of `why`
   calls**: claim ids come from `siblings[]` and `chain[]` of prior answers, and the intent's
   `parent` edge from `IntentSummary`. If v0 later needs server-side graph enumeration, that is a
   WS6 registry addition — a new capability that must land in `contracts/http/openapi.yaml` first
   (new contract version per `contracts/README.md`), never a viewer-only endpoint.
2. **No per-hunk authorship in read shapes.** `ClaimSummary` carries `coverage` and
   `changed_paths`; the per-hunk authorship summary exists only in `claim`'s write-path output
   (`ClaimOut`), which the viewer cannot call. Parity holds (the CLI's `why` does not emit it
   either); the packet renders what the shape carries.
3. **No raw event stream in read shapes.** Allowlisted action evidence is captured under Article
   XII and `contracts/schemas/trace.schema.json` (§0.2 resolution: allowlist + C-4 rationale only,
   no session or reasoning traces, no capture policy in M1). No frozen read shape returns the
   event list, so the viewer has no trace-timeline surface beyond what `WhyOut` carries
   (`coverage`, `rationale`, receipt `executions`/`reused`). Closing this is a WS6 registry
   change, subject to the same contract procedure as §9.1.

## 10. Errors, pagination and budget

- **Errors (FR-802).** Every non-200 is the registry's named teaching error
  (`{code, message, what_failed?, why?, example?, details?}`). The viewer renders it with its
  fields — never a generic error page — so `E_STALE`, `E_NOT_IMPLEMENTED` (T-51) and friends teach.
- **Budget (FR-803).** The viewer sends the `budget` query parameter on every call; a steering
  message (fields dropped largest-first) renders verbatim where the truncated response indicates it.
- **Pagination.** `page`/`per_page` apply, per the frozen OpenAPI, to list-shaped endpoints; of
  the viewer's two, only `compare` (its `per_claim` array). Pages composed of `why` calls page
  client-side over the composed call list; the viewer does not re-page ledger data itself.
