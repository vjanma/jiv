# DECISIONS

Every decision the spec did not make, with the requirement id it affects. Numbered D-01.. in the order they were taken.

- D-01 (all): Go module path is `jiv.dev/jiv`. Single binary at `cmd/jiv`. Core library under `internal/`.
- D-02 (Article IX, G-8): JSON Schema validation uses `github.com/santhosh-tekuri/jsonschema/v6` (draft 2020-12, pure Go, maintained). Added beyond the prompt's list because writing a schema validator is out of scope tonight and unknown-field rejection (G-8) must be schema-driven, not hand-coded.
- D-03 (graph model, NFR-03): a node's id is `sha256:<hex>` over the JCS canonical bytes of its in-toto statement (the DSSE payload). The id is derived and never stored inside the payload; the sketches' `id` fields are therefore not schema fields. `prev` is the previous node id in the local ledger, or null for the genesis node.
- D-04 (data model): every node, including intent, attempt, event, lease, policy and audit entries, is an in-toto v1 statement with a `https://jiv.dev/<kind>/v0` predicateType, so one signing and canonicalization path serves all kinds. Subject digests use the in-toto DigestSet map (`{"sha256": "<hex>"}`) as the spec's claim sketch shows; predicate-level references use `{kind, value}` pairs (Article VIII).
- D-05 (T-01): the spec's node table lists Attempt but the T-01 list does not name a schema for it; `attempt-v0.json` is added. Likewise `audit-v0.json` for the AuditEntry that `why` writes and `policy-node-v0.json` for the Policy node that wraps a policy-v0 document.
- D-06 (event-v0, state machines): the state machines say lease release, lease expiry and intent close are events, and event-v0 is the only event schema, so event-v0 carries `of: {kind: attempt|intent|lease, id}` instead of a bare `attempt` field. Host action-evidence events use `kind: attempt`. The allowlist (tool, action, exit, links, timing) is unchanged (Article XII).
- D-07 (FR-503, admission-v0): the CLI table says `mode: forge|local`, the admission-v0 sketch says `forge|hosted`. The schema enum is `forge|local|hosted`; tonight only `local` is produced.
- D-08 (claim-v0): `fulfills: boolean` is a claim field (the CLI accepts `fulfills?` and the admission protocol reads "the claim's fulfills flag").
