# BUILD_LOG (append-only)

- 2026-09-03T09:18:46Z start. Read SPEC.html (constitution, FR/NFR/SC, graph model, data model, policy-v0, contracts, tasks, clarifications) and DESIGN-RATIONALE 'The design'. go mod init jiv.dev/jiv; deps fetched (network ok). Go toolchain 1.27.1; go.mod pinned to the minimum the deps require (1.25).
- 2026-09-03T09:24:06Z T-01, T-02 done (98e01c2). Schemas compile under jsonschema v6 draft 2020-12; unknown fields rejected at every level. Policy example and default@0 frozen as fixtures. Starting T-03 generator and T-05 runner.
