# Contract: identity tokens — per-run agent tokens, keyless signing, revocation

> **Version:** `contracts-v0.1` · **Owner:** WS3 (identity) · **Consumers:** WS1, WS2, WS4, WS6, WS8, WS9, WS10
> **Spec basis:** Draft 0.2 (`docs/SPEC.html` at `977b34a`) — Identity section, C-3; Article IV; FR-302, FR-404, FR-701..703; NFR-03, NFR-04; SC-04; threat model (forge-credential row, revoked-signer edge case).
> **Companion frozen artifact:** [`contracts/schemas/token.schema.json`](../schemas/token.schema.json) — the syntactic claim set.
>
> **Change log**
> - `contracts-v0.1` — initial freeze: claim set, intersection rule, mint/expiry semantics, revocation and list distribution, Sigstore/Fulcio binding, the replacement for `issuer: local-dev`, and the token-lifetime-vs-unattended-runs question with a recommended default (BUILD-PLAN WS3.1).

This file is added under the freeze procedure of [`contracts/README.md`](../README.md): a new contract file landing with the `contracts-v0.1` tag, not a revision of a frozen file. Breaking changes to it mean a new `contracts-vX.Y` tag plus sign-off from every named consumer.

---

## 1. Scope

This contract governs, and freezes at `contracts-v0.1`:

1. the claim set of a jiv-minted per-run agent token (§2);
2. the intersection rule for effective permission (§3);
3. mint and expiry semantics (§4);
4. revocation semantics and how the revocation list is distributed (§5);
5. the Sigstore/Fulcio binding for keyless signing (§6);
6. what replaces `issuer: local-dev`, and the transition rule (§7);
7. the token-lifetime-vs-unattended-runs question, with a recommended default (§8).

It does **not** govern: OIDC provider selection or browser flow mechanics (deployment choices), the SPIFFE enterprise path beyond naming it (C-3), the policy rule language (Article X, `policy-v0`), or the HTTP surface that carries tokens (frozen in `contracts/http/openapi.yaml`, which this contract completes). Verifier receipt signing uses the identity model defined here but the receipt content contract belongs to WS2's verifier contract.

## 2. The claim set

A per-run agent token carries **exactly four claims** — `principal`, `agent_id`, `scope`, `expiry` — and nothing else (`additionalProperties: false`; Identity section, C-3). The syntax is frozen in `contracts/schemas/token.schema.json` (`$id: https://jiv.dev/contracts/schemas/token.schema.json`); the schema is normative here by reference, and consumers build against it, not against prose.

| Claim | Kind | Meaning |
|---|---|---|
| `principal` | kind-prefixed identity (`user:…`) | The human whose OIDC session minted the token (C-3). The verifier resolves this principal's rights at verification time (§3). |
| `agent_id` | kind-prefixed identity (`agent:…`) | The workload identity this run acts as; its registration carries the **agent ceiling** — the maximal scope any run of this agent may hold. |
| `scope` | array of `{verb, path}` | The **task scope**: what this run may do. `verb` is from the closed eight-verb set (Article X); `init` is bootstrap and can never be granted (the schema's enum enforces this). `path` is a glob matched with the policy glob rules (`internal/policy`); `**` covers the whole repository tree. |
| `expiry` | RFC 3339 UTC (`…Z`), ledger common time form | When the token stops being valid. Syntax here; the clock comparison is verifier semantics (§4). |

Enforcement split, frozen by `TestTokenExpiryIsASemanticVerifierCheck` and documented in the schema: **the schema freezes syntax; the ledger enforces semantics.** JSON Schema 2020-12 has no clock keyword and the schema must stay portable to public tooling (SC-04), so an expiry in the past is schema-valid and rejected by the verifier. The pinned contract tests (`TestTokenSchemaAcceptReject`) show the split working both ways: unknown fields, out-of-registry verbs, unprefixed identities, and malformed times are rejected by the schema; expiry is the verifier's check.

Wire form: the token is the bearer credential presented to jiv (HTTP `Authorization: Bearer`, per `openapi.yaml` `bearerAuth`). Its payload is the claim set above; the envelope mechanics that carry it are WS3.2 implementation detail — but the payload must decode to exactly the frozen claim set, and a bearer credential that does not is not a jiv token.

## 3. The intersection rule

**Effective permission = principal rights ∩ agent ceiling ∩ task scope — never the union** (Identity section; C-3). Three factors, three resolution points, all at verification time:

- **Principal rights** resolve from the principal registry (WS3.2): what the human is allowed to delegate at all.
- **Agent ceiling** resolves from the `agent_id` registration: the maximal scope any run of this agent may hold, regardless of who ran it.
- **Task scope** is the token's own `scope` array: what this particular run was granted.

A grant present in `scope` that the agent ceiling does not include is refused even though the schema accepts it syntactically (schema description; the contract test documents the split). An empty intersection is a denial, never resolved in the token's favor — fail closed (Article VII).

The frozen error codes for these refusals:

| Code | When |
|---|---|
| `E_TOKEN_EXPIRED` | The token's `expiry` is not after the verifier's clock. |
| `E_TOKEN_REVOKED` | The token is on the revocation list (§5) and the write is after the revocation time. |
| `E_SCOPE_EXCEEDED` | The attempted grant is outside principal rights ∩ agent ceiling ∩ task scope. |
| `E_ISSUER_UNTRUSTED` | The credential's issuer is not trusted by this ledger's deployment mode (§7). |

These four are the only token-specific error codes frozen by this contract; no existing `E_*` code covers token semantics (`E_TREE_EXPIRED` is claim-tree TTL, FR-303 — a different expiry; `E_UNKNOWN_SIGNER` is key resolution, not authorization).

Two rules sit **on top of** the intersection and are not scoped by it:

- **Article IV is code, not policy** (FR-404): a receipt whose verifier identity equals the claim's producer identity is rejected with `E_SELF_VERIFY` regardless of what any token's scope says. The `require_distinct_verifier` rule kind raises this per rule across the `identity | principal | model_family` dimensions; the baseline equality check cannot be removed.
- **The token is jiv-scoped only** (threat model, forge-credential row): agents never hold forge credentials; they hold a token that reaches jiv, and jiv reaches the forge. A token cannot express, and must never be interpreted to grant, anything outside the eight verbs.

## 4. Mint and expiry semantics

**Mint.** In v0, agent tokens are minted by jiv, per run, from the human's OIDC session (C-3; WS3.2 exchanges the session for the scoped token). One run = one token; `agent_id` is run-scoped (the spec's own example is `agent:claude-code/run-42`), which aligns with FR-206's rule that exactly one producer identity may write to an attempt. Every mint is an `AuditEntry` (WS3.5): caller, principal, `agent_id`, scope granted, time. The token grants verbs only; it carries no forge credentials (§3).

**Expiry.** Syntax is frozen in the schema (§2). Semantics: the verifier's clock governs, on **every** write — a token that was valid at mint time is refused the moment its `expiry` passes, with `E_TOKEN_EXPIRED` and nothing recorded (Article VII). Expiry is an absolute instant, not session-relative or use-extended: a token's validity never grows by activity.

**Token validity ≠ signature validity.** A token governs what may be *written* while it is live. Signatures already recorded keep their cryptographic validity independently of any token (§5) — the ledger is append-only and Article V forbids retroactive invalidation; what changes with revocation is the *displayed* status (`signer revoked after admission`, FR-701), not the chain.

## 5. Revocation semantics and list distribution

**Semantics.** A revocation is a decision about a token: by the principal who minted it, or by the ledger's operator for shared deployments. Its effects, frozen:

- Writes attempted with a revoked token after the revocation time are rejected with `E_TOKEN_REVOKED`, a teaching error per FR-802.
- **A signature made before revocation stays valid.** An admission stands; `why` displays `signer revoked after admission` with the revocation time (spec edge-case table, anchored to FR-302 and FR-701). This is required behavior, not a concession: admission is a recorded decision, and the graph is append-only (Article V).
- Revocation is visible where it matters: `why` returns any revocation on a claim's chain (FR-701), and `intend` advice names revoked claims on overlapping paths with id and reason (FR-102).

**Distribution — the ledger is the list.** A revocation is recorded as an append-only ledger record (Article V: tombstones and revocations are new rows, never edits). The revocation list is therefore **ledger state**, and it distributes the way the ledger distributes:

- a local ledger carries its own list;
- a shared ledger (WS6) serves it over the HTTP surface;
- a local→shared push carries revocations with everything else (WS6.6's push rules).

This is what makes the pre-revocation-signature-stays-valid rule verifiable offline (NFR-03): a verifier holding the ledger can observe both the signature and the revocation with no network call — the revocation-time-vs-signature-time comparison is a deterministic computation over ledger records, not a liveness check against an external service. v0 has no external CRL/OCSP dependency; the transparency log (§6) adds tamper evidence, not revocation liveness.

**Residual, named:** a verifier working from a ledger snapshot that predates a revocation will validate work whose token has since been revoked — by design, the same boundary the edge case draws for admissions. Shared deployments answer liveness questions from the server (WS6); offline verification answers integrity questions (NFR-03, SC-04). This contract does not promise a token revoked mid-run stops a run already in flight.

## 6. Keyless signing: the Fulcio binding (FR-302)

FR-302: every claim is a DSSE envelope over an in-toto v1 statement, signed with a **keyless certificate bound to the producer's OIDC identity**, recorded in a transparency log where one is configured. Frozen mechanics:

- A Fulcio-compatible CA issues a **short-lived certificate** bound to the token's `principal` (and to `agent_id` where the CA profile carries it). A signature whose certificate identity does not match the acting identity is rejected with a named error at verification — the certificate is the proof, not the token.
- Signatures are logged to a **Rekor-compatible transparency log where one is configured** — optional by deployment (FR-302 says "where one is configured"), bundled inclusion data when present.
- **jiv never holds long-lived keys for anyone** (Identity section). The per-run token authorizes jiv to request the certificate; the signing key is ephemeral, created within the run's host, discarded after the run. The token never *is* the signing key.
- **Offline verification with public tooling only** (NFR-03, SC-04): certificate chain, bundled Rekor inclusion proof and signed checkpoint, DSSE envelope, and in-toto statement all verify with public Sigstore and in-toto tooling. SC-04 — an unaffiliated engineer verifies a claim fixture in under a working day — is the instrument this contract must not compromise; no verification step may require jiv code or a jiv service.
- **Article IV applies to certificate identities** (FR-404): `E_SELF_VERIFY` compares the certificate identity to the claim's producer identity, exactly as it compares keyids today.

The threat model's residual is restated here so no consumer assumes more: a verifier adapter compromised on the same host as the producer can lie; v0 names the runtime TCB per host and claims no more.

Until WS3.4 lands, `SigstoreSigner` is a typed stub returning `E_NOT_IMPLEMENTED` naming FR-302 (T-13), and local-dev keys stand in (§7).

## 7. What replaces `issuer: local-dev`

**Current state** (code at `6768e31`): every signature made with a jiv-minted key carries `issuer: "local-dev"` — `IssuerLocalDev`, `internal/sign/sign.go`, the per-signature issuer marker of D-16 (`Signature{keyid, sig, issuer?}`). Keys are Ed25519 files under `.jiv/keys/`, minted on demand.

**What the issuer field means.** The `issuer` on a DSSE signature names the **authority that issued the signing credential** — not the token's issuer. It is how a verifier distinguishes "a key jiv generated on someone's laptop" from "a certificate a Fulcio instance bound to an OIDC identity".

**The replacement:** for keyless signatures (§6), the issuer is the **OIDC issuer URL** of the identity provider that authenticated the principal — GitHub, Google, or a corporate IdP (Identity section) — i.e. the `iss` of the session the Fulcio certificate is bound to; the Fulcio instance is named by the certificate chain itself. The stub's placeholder value `sigstore` (`SigstoreSigner.Issuer()`) is not a contract value and does not survive WS3.4.

**Transition rule, frozen:**

1. `issuer: local-dev` remains valid only where the ledger's key list trusts the corresponding local-dev key — today, single-user local ledgers and conformance fixtures (D-09: fixtures carry raw Ed25519 keys; `keyid` is the signer's identity string). This is the documented development stand-in until T-13's keyless path replaces it (FR-302).
2. Shared ledgers (WS6) and forge-mode verification (WS8) **reject `issuer: local-dev` with `E_ISSUER_UNTRUSTED`**: a deployment that answers to multiple principals must not accept keys minted anonymously on a client machine.
3. The `issuer` marker is the single field carrying this distinction; no deployment-mode boolean, no side channel. A ledger's verdict about a signature is computed from what the signature carries plus the ledger's own trust configuration — offline, with public tooling (NFR-03).

## 8. Open question: token lifetime vs unattended runs — flagged, with a recommended default

**The question** (BUILD-PLAN WS3.1, flagged in plan §7): an unattended run — a long Codex cloud task, a scheduled CI wrapper verification (T-32) — can outlive the human OIDC session from which its token was minted. Session-bounded tokens (expiry ≤ session expiry) break unattended work; long-lived tokens reintroduce the standing credential the per-run model exists to avoid.

**Options:**

- **(a) Session-bounded** — token expiry ≤ the minting session's expiry. Safest; unattended runs die with the session.
- **(b) Fixed mint ceiling, independent of the session** — a token may outlive the session up to a ceiling; outliving mints are audited; revocation bounds abuse (§5).
- **(c) Renewable with proof of continuity** — a live token re-mints its successor. Requires delegation-depth semantics the frozen claim set cannot express (`additionalProperties: false`; adding a field is a breaking change needing a new tag and consumer sign-off). Rejected without a claim-set revision.

**Recommended default: (b), with a ceiling of 24 hours.** Concretely: token expiry is bounded by min(session expiry, mint time + 24h) **only when a session expiry is knowable to the mint path**; when it is not (headless minting), the ceiling alone bounds the token. Every mint that outlives its session is an `AuditEntry`. Two companion rules keep (b) honest:

1. **Unattended infrastructure that is not a delegation of a human run does not use a human-minted token at all.** A CI wrapper verifier or scheduled verifier authenticates as **its own verifier identity** — the spec is explicit that anything emitting a receipt "has its own identity" — bounded by the intersection rule through its agent ceiling. Long-lived *infrastructure* identity is a different class from a long-lived *delegated human* token, and v0 should not blur them.
2. **SPIFFE workload identity is the enterprise path for exactly this class** (C-3): deployments that need durable workload identity issue it from SPIFFE, not by stretching jiv-minted session tokens.

**What would reverse the recommendation:** a deployment profile where revocation is effectively unreachable (no shared ledger, no operator) — there (a) is the only defensible default; or a claim-set revision adding delegation depth, which would make (c) expressible and preferable for genuinely long unattended chains.

This item is **flagged, not decided**: WS3.2 implements the default above unless the orchestrator decides otherwise; a change re-freezes this contract with a version bump.

## 9. What each consumer may rely on

| Consumer | May rely on |
|---|---|
| **WS1** (ledger) | Every write is preceded by token verification (expiry §4, revocation §5, scope §3); the four named error codes of §3; audit entries on `why` (FR-703) and on mints. |
| **WS2** (gate) | Verifier receipts are signed by the verifier's own identity under this contract's model (§6) — never by the core, never by the producer (Article IV); `E_SELF_VERIFY` at the identity-equality baseline. |
| **WS4** (adapters) | Attempts carry the producer identity from the run's token; adapters never touch forge credentials (§3); `agent_id` is run-scoped. |
| **WS6** (server) | Bearer auth exactly per `openapi.yaml` `bearerAuth`; revocation distribution per §5; `E_ISSUER_UNTRUSTED` for local-dev on shared paths (§7). |
| **WS8** (GitHub App) | Merge events record the ref mover's identity (FR-506); check runs name the acting identity per the FR-508 wording rules. |
| **WS9** (SDKs) | Tokens attach per the frozen bearer scheme; typed errors preserve the four named codes and their teaching shape (`code/message/what_failed/why/example`, FR-802). |
| **WS10** (conformance) | Adversarial fixtures per threat-model row: expired-signer, revocation-after-admission, forge-credential bypass (detection side), unauthorized `why` (FR-703). |
