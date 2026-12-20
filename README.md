# jiv

**Version control for code that agents write.** *Evidence, not assertions.*

[![CI](https://github.com/vjanma/jiv/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/vjanma/jiv/actions/workflows/ci.yml)

jiv is a ledger of claims and a gate that admits them. Every change an agent proposes becomes a **claim**: a signed, content-addressed record of what was attempted, for what goal, by whom, and what checked it. A **policy** the team writes once decides which claims are admitted into the real codebase and which need a person.

jiv sits in front of git and never replaces it. An admission is an ordinary git commit carrying one trailer:

```text
make CSV parser streaming

Jiv-Claim: sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c
```

**Status: research prototype.** Spec v0 is written, a single Go binary implements most of it, and nothing here has been security reviewed. Not for production use.

## Why

git was built for people who trust each other by name. Agents are fast, plural, and not trustworthy by name. When five agents attempt the same goal, a reviewer looking at five diffs has no way to tell which one was checked, by what, or why the other four lost.

jiv gives the reviewer a different object. A claim carries its goal, its evidence, and its alternatives, so the question changes from "does this diff look right" to "what did the policy require, and which receipts satisfy it."

## How it works

```text
intent  ─►  attempt  ─►  claim  ─►  receipts  ─►  admission  ─►  git commit
(goal +     (work in     (signed    (signed       (policy        (ordinary commit,
footprint)  any host)    record)    check         decision)      Jiv-Claim trailer)
                                    results)
```

Five rules do most of the work. They are code, not convention:

1. **The ledger is the graph; git is a projection.** Nothing reads git history as authoritative.
2. **No source bytes in the ledger.** It holds digests only. Source stays in git objects.
3. **A verifier can never be the producer.** A receipt whose verifier identity equals the claim's producer is rejected with `E_SELF_VERIFY`.
4. **Append-only.** No update or delete on ledger rows. A revocation is a new row.
5. **No bare "verified".** No output says verified, correct or safe without a policy name and version next to it.

The full set is the 13-article constitution in [the spec](docs/SPEC.html).

## A real record

This is the admission from the quickstart below, unedited. Note that the state is always a typed word with the policy beside it.

```json
{
  "claim": "sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c",
  "decision": "admit",
  "policy": { "name": "default", "version": 0, "tier": "standard" },
  "unmet": [],
  "unmet_empty_because": "every rule of tier standard is satisfied",
  "text": "admitted under policy default@0 (tier standard, 1 of 1 checks); refs/heads/main fast-forwarded to 606dbb18eca8",
  "admission": "sha256:0c19226d6f463935eb3577f298a6f4648285ee97c9810eda882745a6c22b9c8a",
  "state": "admitted",
  "satisfied_by": [
    "sha256:8a04e249d63e37422e18c480bee2285717b51db3a99272506a04b740e7ffc55c"
  ]
}
```

## Try it in two minutes

You need Go 1.26 or later and a `git` binary on the path. No cgo.

```bash
git clone https://github.com/vjanma/jiv && cd jiv
```

```bash
go build -o bin/jiv ./cmd/jiv
```

```bash
sh scripts/quickstart.sh
```

The script creates a sample repository in a temp folder and walks one change from goal to admitted commit:

```text
$ jiv init
$ jiv intend "make CSV parser streaming" --footprint "src/parser/**"
$ jiv adopt --host git-worktree --locator ../wt-a --intent $I
$ # ... agent edits in ../wt-a ...
$ jiv claim --attempt $A --stamp --fulfills --rationale "stream lines instead of reading the whole file"
$ jiv verify $C --wait
      "state": "verified under policy default@0"
$ jiv admit $C --mode local
  "text": "admitted under policy default@0 (tier standard, 1 of 1 checks); refs/heads/main fast-forwarded to 606dbb18eca8"
$ jiv why src/parser/reader.py:1 --human
```

`jiv why` answers the question git blame cannot: for this line, which claim introduced it, for what goal, admitted under which policy, on the strength of which receipts. The complete output of every step is in [docs/quickstart-transcript.md](docs/quickstart-transcript.md).

## The eight verbs

There are exactly eight, and the CLI is a thin shell over one action registry. Each takes JSON (flags, `--json '{...}'`, or `-` for stdin) and emits JSON; add `--human` for people or `--budget <tokens>` for agents with small context.

| Verb | What it does |
|------|--------------|
| `intend` | Register a goal and a footprint. Returns advice: overlapping intents, lost or revoked history on those paths, the policy tier, leases. |
| `adopt` | Attach an attempt that lives in a host (a git worktree, Claude Code, Codex cloud) to an intent. |
| `claim` | Turn the attempt's current tree into a signed claim; optionally stamp the commit with the `Jiv-Claim` trailer. |
| `verify` | Run or reuse the policy's required checks and record signed receipts. |
| `compare` | Align sibling claims side by side: changed paths, receipt states, cost, rationale. |
| `admit` | Evaluate the policy tier over the claim's receipts and move the durable line, or route to a person. |
| `revoke` | Reverse an admitted claim through a revert claim under the same tier. |
| `why` | Trace a `path:line`, commit or claim back to its admission, intent, receipts and siblings. |

Errors are JSON objects that teach: `code`, `message`, `what_failed`, `why`, `example`. Exit codes: 0 ok or admitted, 1 error, 3 denied, 4 routed to a person. `jiv help` lists every flag.

## What works today

| Area | State |
|------|-------|
| Ledger | Append-only, hash-chained, tamper and truncation detection on open. SQLite by default, Postgres backend with migrations. |
| Graph | Single write path, invariants G-1 to G-8, derived states. |
| Signing | DSSE envelopes over in-toto v1 statements, local Ed25519 keys. |
| Verbs | `intend`, `adopt`, `claim`, `verify`, `compare`, `admit --mode local`, `why`. Rebased admission with re-verification of only the checks whose inputs changed. |
| Host adapters | git worktree, Claude Code (hook binary), Codex cloud. |
| Identity | Scoped, signed per-run agent tokens exchanged from an OIDC session (`jiv auth login`). |
| Forge | `jiv forge protect` converges branch protection onto the `jiv/claim` check; `jiv forge scan` audits the durable line. |
| Interfaces | CLI, MCP stdio server (`jiv mcp`), a Go SDK at the module root, generated Python and TypeScript clients, a read-only web viewer. |
| Conformance | 174 golden fixtures generated independently of the implementation, plus a standalone runner (`cmd/jivconf`) that drives any jiv binary by path. |

**Not done yet**, each returning a named error that cites its spec task rather than failing silently: `revoke`, `adopt --from-claim`, `admit --mode forge`, Sigstore keyless signing (local keys stand in), evidence encryption, second-opinion and regeneration verifiers. Several of these are in open pull requests. [STATUS.md](STATUS.md) has the task table and [GAPS.md](GAPS.md) lists where a host cannot yet supply what the spec wants.

## Read more

| If you want | Read |
|-------------|------|
| The specification: constitution, user stories, requirements, design, threat model | [docs/SPEC.html](docs/SPEC.html) |
| Why it is designed this way, including the case against it | [docs/DESIGN-RATIONALE.html](docs/DESIGN-RATIONALE.html) |
| The concepts one page each: claims, ledger, policy, verification, identity | [docs/site/](docs/site/) |
| How to write a policy | [docs/policy-v0.md](docs/policy-v0.md) |
| Wrapping existing CI as a verifier | [docs/ci-wrapper.md](docs/ci-wrapper.md) |
| The frozen wire, CLI, HTTP and identity contracts | [contracts/](contracts/) |
| Admin surface, environment contract, the merge gate and its stated residual | [docs/reference.md](docs/reference.md) |
| Decisions the spec did not make, and open questions | [DECISIONS.md](DECISIONS.md), [QUESTIONS.md](QUESTIONS.md), [BLOCKED.md](BLOCKED.md) |

The `.html` files are self-contained; GitHub shows their source, so clone the repo and open them in a browser.

## Repository map

| Path | What |
|------|------|
| `cmd/jiv` | The CLI. Also `cmd/jivconf` (conformance runner), `cmd/jivaudit`, `cmd/jiv-claude-hook`. |
| `internal/ledger`, `internal/graph` | The append-only ledger and the DAG with its invariants. `internal/graph/invariants.go` has every invariant in one place. |
| `internal/verbs`, `internal/action` | The eight verbs and the registry they live in. |
| `internal/policy`, `internal/sign`, `internal/identity`, `internal/token` | Policy loading and classification, signing, OIDC exchange, agent tokens. |
| `internal/host`, `internal/forge`, `internal/gitstore` | Host adapters, forge tooling, and the git content store (`refs/jiv/claims/<id>`). |
| `internal/mcp`, `internal/viewer` | The MCP server and the web viewer. |
| `schemas/`, `contracts/` | Frozen JSON Schemas and the versioned contracts built on them. |
| `fixtures/`, `conformance/`, `tools/` | Golden fixtures, the conformance suite, and the generators that produce both. |
| `clients/` | Generated Python and TypeScript clients. |

## Develop

```bash
go test ./...
```

This runs the unit tests, the in-process quickstart, and the conformance suite. The Postgres tests download an embedded Postgres on first run.

Most of this code was written by agents working from the spec, with tests and fixtures written first. `STATUS.md`, `BUILD_LOG.md`, `DECISIONS.md` and `CLAUDE.md` are the working files of that process and are left in on purpose.

## Conformance seeding and the admin surface

`jiv admin` is a development and test bootstrap family like `init`, not a ninth verb, and it refuses to run outside a repository created with `jiv init --conformance`. Details, the environment contract (`JIV_NOW`, `JIV_PRINCIPAL`, `JIV_TOKEN`) and the keystore convention are in [docs/reference.md](docs/reference.md).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE). The license covers the code, the specification, the schemas and the contracts, so anyone may implement the format. It does not grant rights to the jiv name or mark.
