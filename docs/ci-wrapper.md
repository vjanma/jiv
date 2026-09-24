# CI wrapper verifier (T-32)

By default, `jiv verify` runs each policy-required check locally with the
shell verifier: `.jiv/checks/<id>.sh` executes against an exported candidate
tree. A repository can instead route a check through its **existing CI** —
the CI system the project already runs on every push — by declaring a
wrapper:

```
.jiv/ci/<check>.json
{"invoke": "<shell command>"}
```

When the file exists, `jiv verify` runs the CI wrapper verifier for that
check instead of the shell verifier. When it does not exist (or names a
different check), nothing changes. A broken declaration is an error
(`E_CI_CONFIG`), never a silent fallback.

## The invoke command

The command runs once per verification attempt via `sh -c` from the
repository root, with:

| Variable | Meaning |
|---|---|
| `JIV_TREE` | candidate tree digest (git tree sha) |
| `JIV_CLAIM` | claim id under verification |
| `JIV_CHECK` | check id |
| `JIV_REPO` | repository root |
| `JIV_EXEC` | fresh execution id for this invocation |

It must trigger the repository's CI for that tree, wait for the run, and
print the machine-readable result document on stdout. For GitHub Actions,
the stock CLI does this:

```
gh run watch "$RUN_ID" --exit-status && gh run view "$RUN_ID" --json conclusion
```

The wrapper reads the last JSON object printed and its `conclusion` field;
progress lines before the document are ignored.

## Result mapping

| CI conclusion | Receipt execution state |
|---|---|
| `success` | `pass` |
| `failure` | `check-failure` |
| `timed_out` | `timeout` |
| `cancelled` | `cancelled` |
| anything else (`skipped`, `startup_failure`, unknown), unparseable output, or a failed invocation | `infrastructure-error` |

Fail closed (Article VII): anything the wrapper cannot understand is
inconclusive, never `pass`. A parsed result document wins over the command's
exit status — forge CLIs commonly exit non-zero for a failed run, which is a
check failure, not an invocation failure.

## Receipts, evidence, and retries

- The receipt is signed by the verifier identity `verifier:ci/<check>`
  (Article IV: a verifier is never the producer, and the core never signs
  for a verifier).
- The raw command output — including the invoke line and the execution id —
  is stored as a plaintext evidence blob under `.jiv/evidence/<sha256>`
  (mode 0600, D-27 until T-35).
- The verifier version is the digest of the wrapper config: re-wiring a
  check's CI invocation changes its memo key and re-runs it (FR-402).
- Inconclusive executions (`timeout`, `cancelled`, `infrastructure-error`)
  are recorded, never silently replaced; `jiv verify` reruns them with a
  fresh execution id within the policy's retry budget, and only a complete
  pass replaces them (FR-405). Once the budget is spent, verify refuses to
  invoke CI again for that input digest set.
- A CI-reported `failure` is permanent for the input digest set (FR-406):
  later checks are not run until the inputs change.
