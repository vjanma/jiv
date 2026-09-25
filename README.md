# jiv

A claim ledger and admission gate for code written by agents. Every change an agent proposes becomes a claim: a signed, content-addressed record of what was attempted, for what goal, by whom, and what checked it. A policy the team writes once decides which claims are admitted into the real codebase. jiv sits in front of git and never replaces it; admissions materialize as ordinary git commits carrying one trailer, `Jiv-Claim: <digest>`.

The specification is [docs/SPEC.html](docs/SPEC.html) (v0, draft 0.2). This build covers Phase 0 through Phase 2 of its task list and enough of Phase 3 to run the quickstart locally. See [STATUS.md](STATUS.md) for what is done, what is stubbed, and what to look at first.

## Build

Go 1.22 or later and a `git` binary on the path. No cgo.

```bash
go build -o bin/jiv ./cmd/jiv
go test ./...
```

`go test ./...` runs the unit tests, the in-process quickstart, and the conformance suite (43 golden fixtures generated independently of the implementation by `tools/genfixtures`).

## The eight verbs

`intend`, `adopt`, `claim`, `verify`, `compare`, `admit`, `revoke`, `why`. Every verb takes JSON (flags, `--json '{...}'`, or `-` for stdin), emits JSON, and accepts `--human` and `--budget <tokens>`. `jiv init` is the bootstrap command: it creates `.jiv/` and no ledger nodes. `compare` and `revoke` return `E_NOT_IMPLEMENTED` naming their spec tasks (T-51, T-52). `jiv help` lists every flag.

Errors are JSON objects with `code`, `message`, `what_failed`, `why` and `example`. Exit codes: 0 ok or admitted, 1 error, 3 denied, 4 routed to a person.

## Conformance seeding and the admin surface

The conformance suite (a standalone runner, `cmd/jivconf`) drives any jiv binary by path and needs crafted ledger preconditions — forged claims, tampered chains, adversarial prefixes — that the eight verbs cannot construct: they build nodes from scratch, and the verb set is constitutionally closed (Article X).

The `admin` family is the answer, and it is **not a ninth agent-facing verb**. Article X governs the agent-facing action registry; `admin` is a development/test bootstrap family like `init`/`version`/`help`, and it refuses to run outside a repository created with `jiv init --conformance` (the `.jiv/conformance` marker). The reading is recorded in [QUESTIONS.md](QUESTIONS.md) Q13 and the conformance-suite spec §3, with a stated reversal condition.

```bash
jiv admin append-envelope [--raw] < envelope.json
```

- **Default mode** verifies schema, signature and chain continuity — the graph's normal node validation — then appends and prints the derived node id.
- **`--raw`** appends without node validation, constructing invalid stored states for NFR-02 corruption fixtures without file surgery.
- **Every seeded node gains an `admin_seeds` audit row** `{seeded, raw}` in the ledger; the normal verb path never touches the admin path.

The runner seeds fixture `ledger[]` prefixes through this surface; a rejected seed is the driver's `E_LEDGER_SETUP` setup failure, reported distinctly from a fixture verdict.

**Environment (documented contract, honored by every verb and the admin family):**

- `JIV_NOW=<RFC 3339>` pins the clock, making TTL and expiry runs reproducible.
- `JIV_PRINCIPAL=<identity>` overrides the acting principal for the invocation.

**Keystore install convention:** one JSON file per identity at `.jiv/keys/<identity>.json` (non-alphanumeric characters slugged to `_`) with fields `{identity, issuer, algorithm, public, private?}`. Public-only files are supported — the binary verifies with them and refuses to sign as them. The conformance runner installs deterministic fixture keys this way.

## Quickstart

This is the validation scenario from the specification's Contracts section, run by `scripts/quickstart.sh` against a fresh sample repository. The transcript below is the script's real output from the last run (`python3 scripts/update-readme.py` regenerates it).

The sample repository has one file, `src/parser/reader.py`, and one check script, `.jiv/checks/ci.sh`, which is what the built-in `default@0` policy requires: the repository's existing CI, plus a distinct-verifier rule on identity. No `.jiv/policy.yaml` exists, so the default applies.

<!-- quickstart-output-start -->
```text
$ # sample repository at /tmp/jiv-quickstart/repo, one commit on main

$ jiv init
{
  "created": [
    ".jiv/keys",
    ".jiv/evidence",
    ".jiv/config.json",
    ".jiv/.gitignore",
    ".jiv/checks/README.md",
    ".jiv/ledger.db"
  ],
  "durable_ref": "refs/heads/main",
  "ledger": "/private/tmp/jiv-quickstart/repo/.jiv/ledger.db",
  "policy": {
    "ref": "default@0",
    "source": "builtin"
  },
  "principal": "user:vj@example.com",
  "root": "/private/tmp/jiv-quickstart/repo"
}

$ jiv intend "make CSV parser streaming" --footprint "src/parser/**"
{
  "intent": "sha256:6a1237755ce2129d53abf9eaadb00557549c41e8cfab29eef2ed032b702bf024",
  "goal": "make CSV parser streaming",
  "footprint": [
    "src/parser/**"
  ],
  "external": [],
  "principal": "user:vj@example.com",
  "state": "open",
  "created": "2026-09-03T10:07:03Z",
  "advice": {
    "overlapping": [],
    "overlapping_empty_because": "no other open intent has a footprint overlapping src/parser/**",
    "history": [],
    "history_empty_because": "no lost or revoked claim touched these paths in the last 180d",
    "tier": "standard",
    "policy": {
      "name": "default",
      "version": 0,
      "tier": "standard"
    },
    "leases": [],
    "leases_empty_because": "policy default@0 declares no lease-protected path class overlapping this footprint"
  },
  "leases": []
}

$ jiv adopt --host git-worktree --locator ../wt-a --intent $I
{
  "attempt": "sha256:3aeee0067718eae883c404a7f0f20fcdef08d0479352bc0e58555ecc5bef7f7b",
  "intent": "sha256:6a1237755ce2129d53abf9eaadb00557549c41e8cfab29eef2ed032b702bf024",
  "producer": "agent:git-worktree/wt-a",
  "host": {
    "kind": "git-worktree",
    "locator": "../wt-a"
  },
  "base": {
    "tree": {
      "kind": "git-tree-sha1",
      "value": "852333f2211eaf8b7632fb111da6c4d26e8c1d00"
    },
    "commit": {
      "kind": "git-commit-sha1",
      "value": "3f240007f00e08b6c9f42edd241a9e824d09d84d"
    }
  },
  "coverage": "tree-only",
  "state": "adopted",
  "created": "2026-09-03T10:07:03Z"
}

$ # ... agent edits in ../wt-a ...

$ jiv claim --attempt $A --stamp --fulfills --rationale "stream lines instead of reading the whole file"
{
  "claim": "sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed",
  "intent": "sha256:6a1237755ce2129d53abf9eaadb00557549c41e8cfab29eef2ed032b702bf024",
  "attempt": "sha256:3aeee0067718eae883c404a7f0f20fcdef08d0479352bc0e58555ecc5bef7f7b",
  "producer": "agent:git-worktree/wt-a",
  "base": {
    "tree": {
      "kind": "git-tree-sha1",
      "value": "852333f2211eaf8b7632fb111da6c4d26e8c1d00"
    },
    "commit": {
      "kind": "git-commit-sha1",
      "value": "3f240007f00e08b6c9f42edd241a9e824d09d84d"
    }
  },
  "candidate": {
    "tree": {
      "kind": "git-tree-sha1",
      "value": "c56a4c9e53170b7d954fd3a38264da0badf703f6"
    },
    "commit": {
      "kind": "git-commit-sha1",
      "value": "f1aee66130ffb8574b2d6f5e4ab4c6579a438347"
    }
  },
  "changed_paths": [
    "src/parser/reader.py"
  ],
  "lines_changed": 6,
  "coverage": "tree-only",
  "authorship": "unknown (tree-only)",
  "siblings": [],
  "siblings_empty_because": "no other attempt has claimed against this intent",
  "tree_ref": "refs/jiv/claims/15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed",
  "expires": "2026-10-03T10:07:03Z",
  "rationale": [
    "sha256:bb4291996363b4dd25fd6ed2a175014c2a8c1ccbac6d45cd03130ac842c55d7f"
  ],
  "commit": {
    "kind": "git-commit-sha1",
    "value": "f1aee66130ffb8574b2d6f5e4ab4c6579a438347"
  },
  "trailer": "Jiv-Claim: sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed",
  "state": "recorded",
  "fulfills": true,
  "created": "2026-09-03T10:07:03Z",
  "swept_expired_refs": []
}

$ git -C ../wt-a log -1 --format=%B
make CSV parser streaming

Jiv-Claim: sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed


$ jiv verify $C --wait
{
  "policy": {
    "name": "default",
    "version": 0
  },
  "per_claim": [
    {
      "claim": "sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed",
      "tier": "standard",
      "required": [
        "ci"
      ],
      "receipts": [
        {
          "receipt": "sha256:2232b13b4545b2d45e6f9a93ba04a3a8b1c8283421871fddd05028f5d7065349",
          "check": "ci",
          "check_version": "1c63f1b6afd7",
          "verifier": "verifier:shell/ci",
          "final_state": "pass",
          "status": "pass",
          "policy": {
            "name": "default",
            "version": 0
          },
          "memo_key": "9dcde5944e7c3759c20e0f0f4ef6fdb8b9136264c1618b9af7315bbe847a3acc",
          "executions": 1,
          "reused": false,
          "evidence": [
            "sha256:8229f6dd8005532743a1c562820a2e71a903c863380dd7809f4428e6f0ef2170"
          ],
          "issued": "2026-09-03T10:07:03Z",
          "expires": "2026-12-02T10:07:03Z"
        }
      ],
      "memo_hits": 0,
      "gaps": [],
      "gaps_empty_because": "every required check has a usable receipt",
      "state": "verified under policy default@0"
    }
  ]
}

$ jiv admit $C --mode local
{
  "claim": "sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed",
  "decision": "admit",
  "policy": {
    "name": "default",
    "version": 0,
    "tier": "standard"
  },
  "unmet": [],
  "unmet_empty_because": "every rule of tier standard is satisfied",
  "text": "admitted under policy default@0 (tier standard, 1 of 1 checks); refs/heads/main fast-forwarded to f1aee66130ff",
  "admission": "sha256:9d97bdbb1edc91d95ec85c588e740e670588b6e63963fc216a7e6ba4b916182c",
  "produced": {
    "commit": {
      "kind": "git-commit-sha1",
      "value": "f1aee66130ffb8574b2d6f5e4ab4c6579a438347"
    },
    "ref": "refs/heads/main",
    "mover": "user:vj@example.com"
  },
  "state": "admitted",
  "intent": {
    "intent": "sha256:6a1237755ce2129d53abf9eaadb00557549c41e8cfab29eef2ed032b702bf024",
    "state": "fulfilled"
  },
  "siblings": [],
  "satisfied_by": [
    "sha256:2232b13b4545b2d45e6f9a93ba04a3a8b1c8283421871fddd05028f5d7065349"
  ],
  "mode": "local"
}

$ git log --oneline main
f1aee66 make CSV parser streaming
3f24000 initial parser

$ jiv why src/parser/reader.py:1 --human
record: chain
admission:
  text: admitted under policy default@0 (tier standard)
  decision: admit
  admission: sha256:9d97bdbb1edc91d95ec85c588e740e670588b6e63963fc216a7e6ba4b916182c
  commit_reachable_from_durable_line: true
  created: 2026-09-03T10:07:03Z
  mode: local
  policy:
    name: default
    tier: standard
    version: 0
  produced:
    commit:
      kind: git-commit-sha1
      value: f1aee66130ffb8574b2d6f5e4ab4c6579a438347
    mover: user:vj@example.com
    ref: refs/heads/main
audit: sha256:ad3c6ac6fa8fd616e35cf276d92282d0adb73bc74cd3e253cef044caad50830b
chain:
  - sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed
  - sha256:9d97bdbb1edc91d95ec85c588e740e670588b6e63963fc216a7e6ba4b916182c
  - sha256:6a1237755ce2129d53abf9eaadb00557549c41e8cfab29eef2ed032b702bf024
  - sha256:2232b13b4545b2d45e6f9a93ba04a3a8b1c8283421871fddd05028f5d7065349
claim:
  state: admitted
  base:
    commit:
      kind: git-commit-sha1
      value: 3f240007f00e08b6c9f42edd241a9e824d09d84d
    tree:
      kind: git-tree-sha1
      value: 852333f2211eaf8b7632fb111da6c4d26e8c1d00
  candidate:
    tree:
      kind: git-tree-sha1
      value: c56a4c9e53170b7d954fd3a38264da0badf703f6
  changed_paths:
    - src/parser/reader.py
  claim: sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed
  coverage: tree-only
  created: 2026-09-03T10:07:03Z
  fulfills: true
  host: git-worktree:../wt-a
  principal: user:vj@example.com
  producer: agent:git-worktree/wt-a
  rationale:
    - producer-supplied sha256:bb4291996363b4dd25fd6ed2a175014c2a8c1ccbac6d45cd03130ac842c55d7f
intent:
  state: fulfilled
  created: 2026-09-03T10:07:03Z
  external: (none)
  footprint:
    - src/parser/**
  goal: make CSV parser streaming
  intent: sha256:6a1237755ce2129d53abf9eaadb00557549c41e8cfab29eef2ed032b702bf024
  principal: user:vj@example.com
receipts:
  -
    check: ci
    check_version: 1c63f1b6afd7
    evidence:
      - sha256:8229f6dd8005532743a1c562820a2e71a903c863380dd7809f4428e6f0ef2170
    executions: 1
    expires: 2026-12-02T10:07:03Z
    final_state: pass
    issued: 2026-09-03T10:07:03Z
    memo_key: 9dcde5944e7c3759c20e0f0f4ef6fdb8b9136264c1618b9af7315bbe847a3acc
    policy:
      name: default
      version: 0
    receipt: sha256:2232b13b4545b2d45e6f9a93ba04a3a8b1c8283421871fddd05028f5d7065349
    reused: false
    status: pass
    verifier: verifier:shell/ci
resolved:
  claim: sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed
  commit: f1aee66130ffb8574b2d6f5e4ab4c6579a438347
  trailer: sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed
siblings_empty_because: no other claim serves this intent
target: src/parser/reader.py:1

$ jiv why src/parser/reader.py:1 --budget 120
{
  "_steering": {
    "how": "rerun jiv why with a larger --budget, or request one field at a time",
    "omitted": {
      "admission": "object reduced to its id",
      "chain": "1 of 4 items",
      "claim": "object reduced to its id",
      "fields": "4 fields omitted: receipts, resolved, chain, …",
      "intent": "object reduced to its id"
    }
  },
  "admission": {
    "id": "sha256:9d97bdbb1edc91d95ec85c588e740e670588b6e63963fc216a7e6ba4b916182c",
    "omitted": "object truncated"
  },
  "audit": "sha256:785bedbc38aa826cadf59f906d29e351529e971bdb9b53a083bb029d74f117ba",
  "claim": {
    "id": "sha256:15c77af91f87ff5a043cfdc2965d169981b063bd6e75ada80624816b094cf2ed",
    "omitted": "object truncated"
  },
  "intent": {
    "id": "sha256:6a1237755ce2129d53abf9eaadb00557549c41e8cfab29eef2ed032b702bf024",
    "omitted": "object truncated"
  },
  "record": "chain",
  "target": "src/parser/reader.py:1"
}

$ jiv compare $C
error E_NOT_IMPLEMENTED: compare is not implemented in this build
  what failed: compare
  why:         FR-704 (task T-51, Phase 5) aligns sibling claims by changed entities, receipt states per check id, cost and rationale; this build stops after Phase 3
  try:         jiv why <claim-a> and jiv why <claim-b> show each claim's receipts and siblings until T-51 lands

$ # ledger and worktrees left at /tmp/jiv-quickstart
```
<!-- quickstart-output-end -->

## Last verified run

From a fresh `git clone` of commit `bb41a3b` on macOS (arm64, Go 1.27.1, git 2.50.1):

```text
$ go build -o bin/jiv ./cmd/jiv && go test ./...
ok  	jiv.dev/jiv/cmd/jiv	1.873s
ok  	jiv.dev/jiv/conformance	0.286s
?   	jiv.dev/jiv/fixtures	[no test files]
ok  	jiv.dev/jiv/internal/action	0.679s
ok  	jiv.dev/jiv/internal/canon	0.489s
ok  	jiv.dev/jiv/internal/digest	1.362s
?   	jiv.dev/jiv/internal/errs	[no test files]
ok  	jiv.dev/jiv/internal/gitstore	2.681s
ok  	jiv.dev/jiv/internal/graph	1.020s
?   	jiv.dev/jiv/internal/host	[no test files]
ok  	jiv.dev/jiv/internal/ledger	2.460s
ok  	jiv.dev/jiv/internal/policy	2.219s
?   	jiv.dev/jiv/internal/repo	[no test files]
ok  	jiv.dev/jiv/internal/schema	1.790s
ok  	jiv.dev/jiv/internal/sign	1.586s
ok  	jiv.dev/jiv/internal/verbs	5.207s
?   	jiv.dev/jiv/schemas	[no test files]
?   	jiv.dev/jiv/tools/genfixtures	[no test files]
```

The quickstart script from the same clone, condensed to its verdict lines (the full transcript is above):

```text
  "decision": "admit",
  "text": "admitted under policy default@0 (tier standard, 1 of 1 checks); refs/heads/main fast-forwarded to ca4319ec4391",
  "record": "chain",
error E_NOT_IMPLEMENTED: compare is not implemented in this build
```

## Layout

| Path | What |
|------|------|
| `schemas/` | Frozen JSON Schemas for intent, attempt, event, claim, receipt, admission, revocation, lease, policy, policy-node, audit (T-01, T-02). |
| `fixtures/conformance/` | 43 golden fixtures: valid, invalid, tampered, expired, stale, cyclic, single-writer, closed-intent, genesis and seeded-chain samples (T-03). Generated by `go run ./tools/genfixtures`. |
| `conformance/` | The runner (T-05). `internal/graph` passes it; the empty stub fails all 43. |
| `internal/canon` | JCS (RFC 8785) canonicalization with ES6 number formatting (T-10). |
| `internal/digest` | `{kind, value}` digests and node ids (T-10). |
| `internal/ledger` | Append-only SQLite ledger with prev chain, running chain hash, corruption and truncation detection on open (T-11). |
| `internal/graph` | The DAG: single write path, invariants G-1..G-8, edge, path, memo and policy indexes, derived states (T-12). |
| `internal/admin` | The admin seed surface: `append-envelope [--raw]` behind the conformance gate, with per-seed audit rows. |
| `internal/sign` | DSSE envelopes over in-toto v1 statements; local-dev Ed25519 keystore under `.jiv/keys/`; `SigstoreSigner` stub (T-13). |
| `internal/action` | The action registry: eight verb names, typed verbs, teaching errors, budget truncation (T-14). |
| `internal/gitstore` | Git content store: `refs/jiv/claims/<id>`, TTL sweep, snapshots, stamping, blame, trailers (T-15). |
| `internal/policy` | policy-v0 loader, signed `.jiv/policy.yaml` or built-in `default@0`, classifier (T-30). See [docs/policy-v0.md](docs/policy-v0.md). |
| `internal/host` | Host adapter contract and the git-worktree adapter (T-22). |
| `internal/verbs` | intend with advice and leases (T-20, T-21), adopt (T-22, T-25), claim (T-24), verify with the shell verifier (T-31), admit (T-34), why (part of T-50), stubs. |
| `cmd/jiv` | The thin CLI. |
| `docs/` | SPEC.html, DESIGN-RATIONALE.html, PROMPT.md, policy-v0.md. |
| `docs/site/` | Static docs site (WS11.1): quickstart-first landing page with the real transcript, five concept pages mapped to spec sections. No build framework; regenerate the transcript with `python3 scripts/update-site.py`. |

## The merge gate (WS8.2)

Branch protection is the gate's teeth; the scan is its audit trail. Both are tooling commands (`jiv forge ...`), not verbs, and neither writes to the ledger.

**Automated setup.** `jiv forge protect --repo owner/name --branch main` converges the branch's protection onto requiring the `jiv/claim` check run — the stable name every verdict check run is delivered under (the FR-508 summary rides as the run's *title*). The convergence is additive and tighten-only: existing required checks are preserved, review requirements and restrictions round-trip untouched, `strict` and `enforce_admins` are never downgraded, and a branch that already matches is not written at all (idempotent — safe to re-run). Optional flags: `--context` (override the required check name), `--strict` (require up-to-date heads), `--enforce-admins`, `--forge-url` (default `https://api.github.com`), `--token-env` (default `JIV_FORGE_TOKEN`; pass the variable *name*, never the token). The token needs repository administration rights.

**The residual (SC-05), stated plainly: branch protection does not make the gate unconditional.** A human with bypass rights can merge without an admitted claim, and when they do, the merge lands. This is a residual of the current design — the spec's threat model says so — and nothing in jiv removes it; do not read the required check as "merges without claims are impossible". What the design offers instead is visibility: `jiv forge scan --durable-ref refs/heads/main` classifies every first-parent commit on the durable line and exits 3 when a merge is not covered — no `Jiv-Claim` trailer naming an admitted claim, and no recorded admission for the exact commit (the ledger is authoritative when a merge strategy rewrites messages). Each finding names the commit, the claim when there is one, and the unmet rules per FR-508's wording discipline; classifications are `unclaimed` (no trailer, no admission), `unknown_claim` (trailer naming a claim the ledger does not have), and `not_admitted` (the claim exists but never reached admission). `--since <sha>` scopes the walk to post-baseline history. Run the scan on a schedule; a bypass is a finding, never a silent success.

## Serving the ledger (WS6.4)

`jiv serve` runs the ledger over HTTP. It is a bootstrap command like `init` and `admin` — not a ninth verb — and it serves exactly what the frozen contract declares (`contracts/http/openapi.yaml`): the eight verbs and `init` as POST endpoints at `/v0/<verb>` carrying the registry's JSON shapes (Article VI — no server-only capability), teaching errors with `code`/`message`/`what_failed`/`why`/`example` on every failure including unknown paths, and the forge surfaces `POST /v0/check` (FR-505) and `POST /v0/webhook` (T-42) behind the same forge handler the check-run delivery uses. The frozen OpenAPI does not yet declare the two forge paths; [issue #20](https://github.com/vjanma/jiv/issues/20) tracks adding them.

```bash
jiv serve --addr 127.0.0.1:8080 --dir /path/to/repo   # local single-user mode
```

Local mode serves the repository's SQLite ledger under the CLI's own principal (no bearer required — CLI parity). Hosted mode enforces per-write bearer tokens (WS3) and can serve Postgres instead:

| Variable | Meaning |
|---------|---------|
| `JIV_ADDR` | Listen address (`--addr` overrides; default `127.0.0.1:8080`) |
| `JIV_REQUIRE_AUTH` | `1` refuses any request without a valid WS3 bearer token |
| `JIV_DATABASE_URL` | Serve Postgres instead of SQLite (the WS6.2 store) |
| `JIV_DATABASE_SCHEMA` | Tenant schema (default `jiv`; one schema per tenant, NFR-05) |
| `JIV_SKIP_PROVISION` | `1` skips boot-time provisioning when it runs out of band |

Boot-time provisioning applies the versioned migrations (WS6.3) and is idempotent (advisory-locked, safe on restart). Role-separated deployments create the app role once per cluster, run `pg.Provision` as the table owner, then start the server with `JIV_SKIP_PROVISION=1` and a restricted-role `JIV_DATABASE_URL`.

Health and readiness: `GET /healthz` is liveness; `GET /readyz` answers only when the ledger answers (with Postgres, that the store is reachable).

### Container (C-6)

```bash
docker build -t jiv .
docker run -p 8080:8080 \
  -e JIV_DATABASE_URL=postgres://jiv_app:...@db:5432/jiv?sslmode=disable \
  -e JIV_DATABASE_SCHEMA=my-tenant \
  -v /srv/jiv-repo:/data \
  jiv
```

The image is a static no-cgo binary on alpine, runs as a non-root user, exposes 8080, and carries a `HEALTHCHECK` against `/healthz`. `/data` is the served repository: ledger, keys, signed policy, and the git content store live with the repo.

### Resource envelope (NFR-01)

Reference shape: one container serving one repository. Provisional sizing, **unmeasured** — the NFR-01 p95 latency target has never been benchmarked; WS6.7/WS10.4 own the first measurement on the 100k-claim synthetic corpus. Treat these as guidance, not a guarantee: 2 vCPU, 1 GiB RAM, disk sized to the ledger plus its git store (evidence trees live in git under `refs/jiv/claims/`). Re-measure with the WS10.4 harness before committing to SLOs.

## Working files

`STATUS.md` (task table), `BUILD_LOG.md` (append-only log), `DECISIONS.md` (every decision the spec did not make, with the requirement it affects), `BLOCKED.md`.

## What this build does not do

No GitHub App, `revoke`, `adopt --from-claim`, Sigstore keyless signing, evidence encryption, second-opinion or regeneration verifiers. Each absence is a named error that cites the spec task.
