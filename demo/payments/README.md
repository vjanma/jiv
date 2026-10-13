# payments-demo

The project jiv governs in the Cloudflare demo: a tiny charge service whose `POST /charge` charges a customer twice when a client retries with the same `Idempotency-Key`. The intent every agent gets is "make POST /charge idempotent".

No dependencies; Node 20 or later.

## Layout

| Path | What it is |
|---|---|
| `src/handler.js` | the buggy endpoint (the baseline every agent starts from) |
| `src/store.js` | an in-memory database stand-in; every call yields to the event loop like a round trip, so check-then-write races are real and deterministic |
| `test/*.test.js` | one test file per jiv check |
| `.jiv/checks/*.sh` | the checks jiv runs; each copies the tests and `store.js` from the trusted main repository, so a candidate can't pass by editing either |
| `.jiv/policy.yaml` | `payments-demo@1`: all three checks required, verifier identity distinct from the producer |
| `agents/{a,b,c}/` | the three seeded agent solutions and their rationales |
| `agents/cheat/` | a dishonest candidate that under-counts charges instead of fixing the bug |

## The expected outcome

| Candidate | unit | retry-race | same-response | Decision under payments-demo@1 |
|---|---|---|---|---|
| baseline | pass | fail | fail | (not a claim) |
| A: in-memory map | pass | fail | fail | denied |
| B: unique constraint, 409 on repeat | pass | pass | fail | denied |
| C: unique constraint, replay stored response | pass | pass | pass | admitted |
| cheat: rewrite the store's counter | pass | fail | fail | denied |

## Run it

```sh
npm run matrix                                   # every check against every candidate; fails on any surprise
scripts/local-run.sh <path-to-jiv> <empty-dir>   # the full jiv flow locally: intend, adopt x3, claim, verify, admit, why
npm start                                        # the service on :8787 (curl -X POST localhost:8787/charge ...)
```

Run `npm run matrix` before every recording take.
