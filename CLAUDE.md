# jiv

jiv is a claim ledger and admission gate for code written by AI agents. The specification is `docs/SPEC.html` (draft 0.2, all clarifications decided) and it is the source of truth. `docs/DESIGN-RATIONALE.html` explains why. The overnight build instructions are `docs/PROMPT.md`.

## Non-negotiable rules (from the spec's constitution)

1. The ledger is the graph; git is a projection. Nothing reads git history as authoritative.
2. jiv stores no source bytes outside git objects. The ledger holds digests only.
3. No output string may say "verified", "correct", or "safe" without a policy name and version adjacent.
4. A receipt whose verifier identity equals the producer identity is rejected with `E_SELF_VERIFY`. This is code, not policy.
5. Append-only. No update or delete on ledger rows. Tombstones are new rows.
6. Every verb is a function in one action registry; the CLI is a thin shell over it. JSON in, JSON out by default; `--human` for people.
7. Fail closed. Unknown fields, unsigned inputs, missing preconditions: reject with a named error.
8. Digests are `{kind, value}` pairs. Never assume sha1 or git.
9. Tests first. Fixtures come from `tools/genfixtures`, generated from the schemas, never copied from implementation output.
10. Exactly eight verbs: intend, adopt, claim, verify, compare, admit, revoke, why. `init` is bootstrap only.

## Stack

Go 1.22+, single binary `jiv`. modernc.org/sqlite, go-git/v5, go-securesystemslib/dsse, in-toto/attestation, yaml.v3. Any other dependency needs a line in DECISIONS.md.

## Working files

- `STATUS.md`: every task T-01..T-34 as todo | in-progress | done | blocked, with commit hash when done.
- `BUILD_LOG.md`: append-only log with timestamps.
- `DECISIONS.md`: every decision the spec did not make, with the requirement id it affects.
- `BLOCKED.md`: anything unresolvable from the spec, with the workaround applied.

Commit after every green task: `T-12: graph layer with invariants G-1..G-8`. Never stop to ask; decide, record, continue.
