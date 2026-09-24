# clients/ — Generated HTTP clients (WS9.2)

Both clients are **generated from the frozen contract**
`contracts/http/openapi.yaml` (contracts-v0.4). Hand-editing generated code is
forbidden and detected: CI regenerates both clients on every PR and fails on
any drift.

## Layout

| Path | Contents | Hand-written? |
|---|---|---|
| `typescript/` | TS client: generated engine (`src/generated/`), facade (`src/index.ts`, `src/errors.ts`), tests (`test/`) | facade + tests only |
| `python/` | Python client: generated engine (`jiv_client/`), facade (`jiv/`), tests (`tests/`), packaging | facade + tests only |
| `fixtures/` | Recorded contract bodies shared by both test suites | yes — test oracles |

## Regeneration

```sh
bash clients/typescript/regen.sh
bash clients/python/regen.sh
```

Each script reads the frozen contract **read-only**, regenerates the engine
directory wholesale (delete first, so no stale file survives), and stamps
every generated file with a DO-NOT-EDIT header naming the source contract,
generator and regen script.

Generator choices (and the alternatives rejected):

- **TypeScript — `@hey-api/openapi-ts@0.99.0`.** Parses the contract's OpenAPI
  3.1 + `$ref`-heavy shapes directly and emits typed operation functions with
  data/error unions. Rejected `openapi-typescript` (types only, no client) and
  `openapi-generator`'s typescript-fetch (templated output, heavier runtime).
- **Python — `openapi-python-client@0.29.1`.** Attrs models with `py.typed`,
  sync + async clients. Rejected `openapi-generator`'s python client
  (templated, weaker typing story).

One generator-fidelity wrinkle, documented here because the **contract does
not block correct clients** (no `contract-change` issue needed): the
registry's `Error.details` is a boolean schema (`details: true`, valid OpenAPI
3.1). `openapi-python-client`'s parser rejects boolean schemas outright, so
`clients/python/regen.sh` runs `normalize_contract.py` first, which rewrites
schema-level booleans to the equivalent `{}` in a **temp copy** — `contracts/`
is never modified. hey-api accepts the boolean schema but cannot type it, so
the generated TS `Error` type omits `details`; the facade's error parsing
(`src/errors.ts`) still passes the wire value through untouched, and the
Python model keeps it typed (`Any`).

## Testing

No live WS6 ledger server exists yet (BUILD-PLAN WS6), so both suites run
against the recorded bodies in `clients/fixtures/` — shapes pinned by the
frozen schemas — served by an identical stdlib/node fixture server embedded in
each suite (`clients/typescript/test/server.ts`,
`clients/python/tests/fixture_server.py`; routing rules in
`fixtures/README.md`).

```sh
cd clients/typescript && npm ci && npm test
cd clients/python && pip install -r requirements-dev.txt && pip install -e . && python -m pytest tests/
```

CI (`.github/workflows/ci.yml`, jobs `clients-typescript` / `clients-python`)
runs both suites plus the regeneration drift check on every PR.

## Auth

Verb calls take a jiv-minted per-run token (`contracts/identity/tokens.md`),
sent as `Authorization: Bearer` per the contract's `bearerAuth`. `init` is
unauthenticated (`security: []`).
