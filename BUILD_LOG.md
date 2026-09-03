# BUILD_LOG (append-only)

- 2026-09-03T09:18:46Z start. Read SPEC.html (constitution, FR/NFR/SC, graph model, data model, policy-v0, contracts, tasks, clarifications) and DESIGN-RATIONALE 'The design'. go mod init jiv.dev/jiv; deps fetched (network ok). Go toolchain 1.27.1; go.mod pinned to the minimum the deps require (1.25).
- 2026-09-03T09:24:06Z T-01, T-02 done (98e01c2). Schemas compile under jsonschema v6 draft 2020-12; unknown fields rejected at every level. Policy example and default@0 frozen as fixtures. Starting T-03 generator and T-05 runner.
- 2026-09-03T09:27:06Z T-03, T-05 done (18cb488). 36 fixtures across G-1..G-8 plus signature, chain, stale, expired, single-writer and closed-intent cases. Stub fails all 36. Starting T-10 canonicalization.
- 2026-09-03T09:30:13Z T-10 done (9d3629f). RFC 8785 vector passes; 500-case random idempotence property holds. Note: blake3 is a schema kind but no blake3 computation is linked (no need tonight; recorded D-15).
- 2026-09-03T09:30:49Z lesson: never gate a commit on a piped go test; use 'go test ... > log; tail log' or set -o pipefail. Amended T-10 to 9d3629f after fixing a broken property-test generator.
- 2026-09-03T09:33:14Z T-11 done (bcc1279). Tests: append/read/verify, reopen, chain broken, digest mismatch, duplicate id, raw-SQL update and delete refused by triggers, interior corruption (first_bad_seq), tail truncation, interior deletion, fault injection in the index callback rolls back. errs package added (FR-802 shape).
- 2026-09-03T09:36:30Z T-13 done (1a3393c). Local-dev Ed25519 keystore under .jiv/keys/, envelopes verify against fixture keys (independent generator agrees on PAE and canonical bytes). Starting T-12 graph layer.
