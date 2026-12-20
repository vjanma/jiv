# Operator reference

Material that used to live in the README: the conformance seeding surface, the environment contract, and the merge gate. The CLI reference is [site/cli.html](site/cli.html); the frozen contracts are in [../contracts/](../contracts/).

## Conformance seeding and the admin surface

The conformance suite (a standalone runner, `cmd/jivconf`) drives any jiv binary by path and needs crafted ledger preconditions, forged claims, tampered chains, adversarial prefixes, that the eight verbs cannot construct: they build nodes from scratch, and the verb set is constitutionally closed (Article X).

The `admin` family is the answer, and it is **not a ninth agent-facing verb**. Article X governs the agent-facing action registry; `admin` is a development/test bootstrap family like `init`/`version`/`help`, and it refuses to run outside a repository created with `jiv init --conformance` (the `.jiv/conformance` marker). The reading is recorded in [QUESTIONS.md](../QUESTIONS.md) Q13 and the conformance-suite spec §3, with a stated reversal condition.

```bash
jiv admin append-envelope [--raw] < envelope.json
```

- **Default mode** verifies schema, signature and chain continuity, the graph's normal node validation, then appends and prints the derived node id.
- **`--raw`** appends without node validation, constructing invalid stored states for NFR-02 corruption fixtures without file surgery.
- **Every seeded node gains an `admin_seeds` audit row** `{seeded, raw}` in the ledger; the normal verb path never touches the admin path.

The runner seeds fixture `ledger[]` prefixes through this surface; a rejected seed is the driver's `E_LEDGER_SETUP` setup failure, reported distinctly from a fixture verdict.

**Environment (documented contract, honored by every verb and the admin family):**

- `JIV_NOW=<RFC 3339>` pins the clock, making TTL and expiry runs reproducible.
- `JIV_PRINCIPAL=<identity>` overrides the acting principal for the invocation.
- `JIV_TOKEN=<envelope>` presents a token (env form of `.jiv/token`); every write is then authorized against it.

**Agent token install convention:** `jiv auth login` exchanges your OIDC session for a scoped, signed agent token and stores the envelope at `.jiv/token`, owner-only (0600) and git-ignored via `.jiv/.gitignore`, so the bearer credential never lands in history. See [contracts/identity/tokens.md](../contracts/identity/tokens.md).

**Keystore install convention:** one JSON file per identity at `.jiv/keys/<identity>.json` (non-alphanumeric characters slugged to `_`) with fields `{identity, issuer, algorithm, public, private?}`. Public-only files are supported, the binary verifies with them and refuses to sign as them. The conformance runner installs deterministic fixture keys this way.

## The merge gate (WS8.2)

Branch protection is the gate's teeth; the scan is its audit trail. Both are tooling commands (`jiv forge ...`), not verbs, and neither writes to the ledger.

**Automated setup.** `jiv forge protect --repo owner/name --branch main` converges the branch's protection onto requiring the `jiv/claim` check run, the stable name every verdict check run is delivered under (the FR-508 summary rides as the run's *title*). The convergence is additive and tighten-only: existing required checks are preserved, review requirements and restrictions round-trip untouched, `strict` and `enforce_admins` are never downgraded, and a branch that already matches is not written at all (idempotent, safe to re-run). Optional flags: `--context` (override the required check name), `--strict` (require up-to-date heads), `--enforce-admins`, `--forge-url` (default `https://api.github.com`), `--token-env` (default `JIV_FORGE_TOKEN`; pass the variable *name*, never the token). The token needs repository administration rights.

**The residual (SC-05), stated plainly: branch protection does not make the gate unconditional.** A person with bypass rights can merge without an admitted claim, and when they do, the merge lands. This is a residual of the current design, the spec's threat model says so, and nothing in jiv removes it; do not read the required check as "merges without claims are impossible". What the design offers instead is visibility: `jiv forge scan --durable-ref refs/heads/main` classifies every first-parent commit on the durable line and exits 3 when a merge is not covered, no `Jiv-Claim` trailer naming an admitted claim, and no recorded admission for the exact commit (the ledger is authoritative when a merge strategy rewrites messages). Each finding names the commit, the claim when there is one, and the unmet rules per FR-508's wording discipline; classifications are `unclaimed` (no trailer, no admission), `unknown_claim` (trailer naming a claim the ledger does not have), and `not_admitted` (the claim exists but never reached admission). `--since <sha>` scopes the walk to post-baseline history. Run the scan on a schedule; a bypass is a finding, never a silent success.
