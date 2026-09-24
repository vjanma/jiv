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
