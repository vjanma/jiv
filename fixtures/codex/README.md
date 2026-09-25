# fixtures/codex — synthetic Codex vendor fixtures

Hand-authored, synthetic recordings of the vendor surfaces the `codex-cloud`
adapter (T-61) will consume. **Every fixture carries `source:
"synthetic-hand-authored"`** — the loader refuses anything else, so no
live OpenAI or GitHub data can enter the test corpus by accident
(QUESTIONS.md O3). Re-record when real sessions can be captured.

| Fixture | Surface | Story |
|---|---|---|
| `agents-api-session.json` | agents-api | hosted Agents API session: metadata with final message and tree digests, plus an event stream → coverage `events`, rationale `adapter-extracted` |
| `sdk-run.json` | sdk | self-hosted SDK / `codex exec` run: same shape as agents-api — the one surface with full action evidence |
| `github-pr.json` | github | product task seen only through the PR projection: metadata only, **no event stream, no final message** → coverage `tree-only`, rationale unavailable (FR-204) |
| `github-pr-tampered-tree.json` | github | tampered-tree variant: the recorded candidate digest is the *pristine* word, the served objects hash to a different digest — the `E_TREE_MISMATCH` input (AC-3) |
| `sdk-run-nonallowlisted-fields.json` | sdk | raw events carry fields outside the Article XII allowlist (`argv`, `stdout_tail`, `reasoning`); the double serves them verbatim and the adapter must project them away — the AC-4 input |
| `sdk-run-event-gap.json` | sdk | the stream itself records events lost mid-attempt: the run's seq numbering skips 3–4, the window in which `src/tools/backoff.py` was edited → coverage `partial` with the gap interval, gap hunks unknown (FR-502/FR-304 edge case) |

Wire shapes are the recorded contract (QUESTIONS.md O2): where the real
Agents API event shape is unconfirmed in primary docs, these files define
what the adapter codes against until fixtures are re-recorded.

## Tree digests and objects

The `trees` block records, per side (base / candidate):

- `digest` — the vendor's reported word, `git-tree-sha1:<40 hex>`
- `files` — the file manifest the double materializes objects from

Digests were computed with real git (`git write-tree`) from the manifests;
the contract tests re-derive them from the manifests with the double's own
pure-Go tree builder and assert the two agree (and agree with git) for every
fixture except the tampered one, where they intentionally disagree.

The double serves git objects at `GET /objects/<hex>` as complete loose-object
streams — `<type> <size>\0` followed by the body — so `sha1(bytes) == <hex>`
is the whole verification story. Events are served as NDJSON at the
surface's events path; metadata is served verbatim from the fixture file.

These fixtures are *not* conformance fixtures: the golden conformance corpus
under `fixtures/conformance/` is generated from the schemas by
`tools/genfixtures` and never hand-edited; this directory is the opposite —
hand-authored vendor doubles, provenance-marked.
