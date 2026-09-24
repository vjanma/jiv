# fixtures/ — recorded contract bodies for the client test suites

These are hand-written recorded responses whose shapes are pinned by the
frozen schemas in `contracts/http/openapi.yaml` (contracts-v0.4). They are
**not** captured from a live ledger — no WS6 server exists yet. When one
does, the files can be replaced with genuine captures without touching either
test suite (same filenames, same routing).

## Routing (identical in both suites' fixture servers)

| Request | Response |
|---|---|
| `POST /v0/init` | `200` `init.success.json` — no bearer required |
| `POST /v0/compare` | `400` `error.not-implemented.json` (T-51 stub) |
| verb `POST` with missing / non-bearer credential | `401` `error.token-expired.json` |
| verb `POST` with token `expired-token` | `401` `error.token-expired.json` (tokens.md §3) |
| `POST /v0/intend` (valid bearer) | `200` `intend.success.json` |
| `POST /v0/verify` (valid bearer) | `200` `verify.success.json` |
| `POST /v0/admit` (valid bearer) | `200` `admit.success.json` |
| any other `/v0/*` | `500` `error.not-implemented.json` (fail closed) |

The `error.token-expired.json` body is the recorded E_TOKEN_EXPIRED error of
`contracts/identity/tokens.md` §3; `error.not-implemented.json` is the T-51
stub's teaching error (FR-802 fields: code/message/what_failed/why/example/details).

## sdk-go/ — the Go SDK-produced journey fixtures (WS9.3)

The five bodies under `sdk-go/` are the opposite of the recorded oracles
above: they are **produced** by the reference Go SDK walking one claim's whole
journey — intend, adopt, claim (stamped), verify, admit, and the T-52 revoke
stub's E_NOT_IMPLEMENTED refusal — through the real action registry in a
scratch copy of the quickstart's partner repository. Regeneration is the only
edit path (the files are never hand-edited):

    go run ./tools/gensdkfixtures -out clients/fixtures/sdk-go

Two normalizations make the capture reproducible, both applied by the
generator and documented in `tools/gensdkfixtures/journey/journey.go`:

- the scratch repository and worktree paths become `/repo` and `/wt`;
- every content digest — full `sha256:` node ids (they vary per run because
  signatures are part of the signed statement), bare 64-hex tree-ref ids, and
  abbreviated git shas, including when embedded in composite strings like the
  `Jiv-Claim` trailer — becomes a first-appearance ordinal sentinel.

Everything else is the SDK's real output, with the ledger clock (`JIV_NOW`)
and the scratch commits' git identity and dates pinned.

## Journey mode (both suites' fixture servers, `journey: true`)

In journey mode the servers route verb paths to the produced bodies, so the
cross-SDK battery runs the Go-produced claim fixtures through the TypeScript
and Python clients end to end:

| Request (journey mode) | Response |
|---|---|
| `POST /v0/intend`, `/v0/claim`, `/v0/verify`, `/v0/admit` (valid bearer) | `200` `sdk-go/<verb>.json` |
| `POST /v0/revoke` (valid bearer) | `500` `sdk-go/error.not-implemented.json` — the T-52 stub's refusal, exactly as the Go SDK produced it |
| everything else | as the recorded routing above |

## The conformance story (NFR-04, SC-04), honestly stated

NFR-04 ("a claim-v0 fixture produced by one implementation shall verify under
any other conforming implementation with no jiv-specific private context") is
exercised at two layers today, and neither is a live-server round trip — no
WS6 ledger server exists (BUILD-PLAN WS6):

- **Corpus layer:** `fixtures/conformance/valid-claim.json` is produced by
  `tools/genfixtures` — a second implementation with its own canonical JSON
  encoder and seeded keys, importing nothing from `internal/` — and accepted
  by the jiv graph checker in-process (`go test ./conformance/...`). The
  binary-driven half (`jivconf`) reports the fixture excluded until claim-node
  verb translation lands with the chapter PRs; the coverage matrix
  (`conformance/COVERAGE.md`) names the fixture for NFR-04 through the
  fixture's own `requirements[]` mapping.
- **SDK layer (this directory):** the Go-produced journey bodies decode
  losslessly into the TypeScript and Python clients' typed surfaces and
  re-encode to identical canonical JSON, and a request oracle serialized by
  each suite's typed models is byte-identical across all three. That is
  SC-04's mechanism at SDK level (NFR-04), not a substitute for it.

When a WS6 server exists, these bodies can be re-captured live and the
suites re-pointed at the server without changing their assertions.
