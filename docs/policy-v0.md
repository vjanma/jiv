# policy-v0 semantics

Normative companion to `schemas/policy-v0.json` (T-02, FR-501, FR-502, Article X). The schema says what a policy may contain; this page says what each rule means when the gate evaluates it. The example policy from the specification is frozen at `fixtures/policy/payments-example.yaml`; the built-in default is at `fixtures/policy/default-0.yaml`.

## Document

A policy is a YAML document at `.jiv/policy.yaml` with `name`, integer `version`, `signed_by` (the security-owner identity), an ordered list of `tiers`, and up to four document-level rules (`lease`, `retry`, `expiry`, `deny`). The gate records `name@version` in every receipt and admission. A policy file that is present but unsigned is rejected with `E_POLICY_UNSIGNED`; the gate never falls back to the default when a file exists (Article VII). When no file exists, the built-in `default@0` applies (decided C-2).

## Classification (rule 1, `classify`)

Tiers are evaluated in document order. A claim is assigned to the first tier whose `classify` rule matches; a tier without `classify` never matches by path and is only reached as the fallback. If no tier matches, the claim takes the last tier in the list, which is by convention the highest (Article VII). A `classify` rule matches when every parameter it names holds:

- `paths`: at least one changed path matches at least one glob. `**` matches across directory separators; `*` and `?` match within a segment.
- `max_lines`: the total number of added plus removed lines is at most this value.
- `manifest_edit: true`: at least one changed path is a dependency manifest (`go.mod`, `go.sum`, `package.json`, `package-lock.json`, `yarn.lock`, `pnpm-lock.yaml`, `requirements*.txt`, `Pipfile*`, `pyproject.toml`, `Cargo.toml`, `Cargo.lock`, `Gemfile*`, `pom.xml`, `build.gradle*`).
- `policy_edit: true`: at least one changed path is under `.jiv/`.

Two special cases from the edge-case table: a claim that edits `.jiv/policy.yaml` or anything under `.jiv/` classifies to the last tier regardless of other rules, and is governed by the policy version that was current before the claim, never by the policy it carries.

## Tier requirements (rules 2 to 6)

- `require_check` (rule 2): a receipt with `final_state: pass` for `check` must exist whose subject is the claim (or whose memo key matches the claim's inputs, FR-402). `version_min` is compared as a string prefix-free semantic version when both sides parse, otherwise as a string. `tier_cost` (0 to 4, default 2) orders execution: cheaper checks run first and the first permanent failure stops the run (FR-406). Skipped checks are recorded as not-run.
- `require_distinct_verifier` (rule 3): every receipt counted toward the tier must differ from the claim's producer on `dimension`. `identity` is always enforced by code (Article IV, `E_SELF_VERIFY`); `principal` and `model_family` raise it. A receipt failing the dimension is not counted, and the unmet rule is named.
- `require_second_opinion` (rule 4): a pass receipt for check `review` from a verifier of kind `agent` whose `model_family` is not the producer's asserted family and not in `families_excluded` (`producer` is a keyword for the producer's family). Not implemented in v0 stage 1; the gate reports it as unmet.
- `require_human` (rule 5): the decision is `route` with `role` until a human with that role records a resolution; if `timeout` passes, the decision is `deny`. Not implemented in v0 stage 1; the gate reports `route`.
- `require_regeneration` (rule 6): FR-409. Not implemented in v0 stage 1; reported as unmet.

## Document-level rules (rules 7 to 10)

- `lease` (rule 7): paths matching any glob are lease-protected. A claim touching a protected path must belong to an intent holding an active lease on it, else `E_LEASE_HELD` naming the holder and expiry. `ttl` bounds a lease; `breakable_by` names the role that may break it (recorded as a lease event).
- `retry` (rule 8): `max_inconclusive` bounds how many times a `timeout` or `infrastructure-error` execution may be retried for one memo key (default 2). `check-failure` and `policy-denial` are permanent; `cancelled` and `superseded` never become pass.
- `expiry` (rule 9): `claim_tree_ttl` (default 30d) is the life of `refs/jiv/claims/<id>`; `evidence_ttl` (default 90d) is the life of evidence blobs; `advice_lookback` (default 180d) bounds the history returned by `intend`.
- `deny` (rule 10): a claim touching any listed path is rejected at `claim` with `E_DENY_PATH` unless the claim's principal carries `unless_role`.

## Durations

`<n><unit>` with unit `s`, `m`, `h` or `d`. No other forms.

## Decision

`admit` when every requirement of the tier is met by receipts whose subject is the claim; `deny` with the unmet rules named otherwise; `route` when only a `require_human` rule remains unmet. Every decision text reads `admitted under policy <name>@<version>` or `denied under policy <name>@<version>` (FR-508).
