# Quickstart transcript

The real output of [`scripts/quickstart.sh`](../scripts/quickstart.sh) against a fresh sample repository, unedited. It is the validation scenario from the specification's Contracts section. Regenerate it with `python3 scripts/update-readme.py`.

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
    ".jiv/principals.json",
    ".jiv/agents.json",
    ".jiv/ledger.db"
  ],
  "durable_ref": "refs/heads/main",
  "ledger": "/tmp/jiv-quickstart/repo/.jiv/ledger.db",
  "policy": {
    "ref": "default@0",
    "source": "builtin"
  },
  "principal": "user:vj@example.com",
  "root": "/tmp/jiv-quickstart/repo"
}

$ jiv intend "make CSV parser streaming" --footprint "src/parser/**"
{
  "intent": "sha256:82d78d0c2c84ad14bd298228e4d31cfb66eda7702a78fe3e44ebda218857c490",
  "goal": "make CSV parser streaming",
  "footprint": [
    "src/parser/**"
  ],
  "external": [],
  "principal": "user:vj@example.com",
  "state": "open",
  "created": "2026-12-20T06:10:24Z",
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
  "attempt": "sha256:61807a68cb4d3c7780fe441868ff7a3a0b70453c9ee10d5e2914aaf39bd0e529",
  "intent": "sha256:82d78d0c2c84ad14bd298228e4d31cfb66eda7702a78fe3e44ebda218857c490",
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
      "value": "8c35349c0a60747e28312a0d64283c3a3174280a"
    }
  },
  "coverage": "tree-only",
  "state": "adopted",
  "created": "2026-12-20T06:10:24Z"
}

$ # ... agent edits in ../wt-a ...

$ jiv claim --attempt $A --stamp --fulfills --rationale "stream lines instead of reading the whole file"
{
  "claim": "sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c",
  "intent": "sha256:82d78d0c2c84ad14bd298228e4d31cfb66eda7702a78fe3e44ebda218857c490",
  "attempt": "sha256:61807a68cb4d3c7780fe441868ff7a3a0b70453c9ee10d5e2914aaf39bd0e529",
  "producer": "agent:git-worktree/wt-a",
  "base": {
    "tree": {
      "kind": "git-tree-sha1",
      "value": "852333f2211eaf8b7632fb111da6c4d26e8c1d00"
    },
    "commit": {
      "kind": "git-commit-sha1",
      "value": "8c35349c0a60747e28312a0d64283c3a3174280a"
    }
  },
  "candidate": {
    "tree": {
      "kind": "git-tree-sha1",
      "value": "c56a4c9e53170b7d954fd3a38264da0badf703f6"
    },
    "commit": {
      "kind": "git-commit-sha1",
      "value": "606dbb18eca880d2757981275e48c0f775d4c5e9"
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
  "tree_ref": "refs/jiv/claims/8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c",
  "expires": "2027-01-19T06:10:24Z",
  "rationale": [
    "sha256:bb4291996363b4dd25fd6ed2a175014c2a8c1ccbac6d45cd03130ac842c55d7f"
  ],
  "commit": {
    "kind": "git-commit-sha1",
    "value": "606dbb18eca880d2757981275e48c0f775d4c5e9"
  },
  "trailer": "Jiv-Claim: sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c",
  "state": "recorded",
  "fulfills": true,
  "created": "2026-12-20T06:10:24Z",
  "swept_expired_refs": []
}

$ git -C ../wt-a log -1 --format=%B
make CSV parser streaming

Jiv-Claim: sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c


$ jiv verify $C --wait
{
  "policy": {
    "name": "default",
    "version": 0
  },
  "per_claim": [
    {
      "claim": "sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c",
      "tier": "standard",
      "required": [
        "ci"
      ],
      "receipts": [
        {
          "receipt": "sha256:8a04e249d63e37422e18c480bee2285717b51db3a99272506a04b740e7ffc55c",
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
            "sha256:a1bcdaf868653e1f33d6ddc1060f998750e3d75653410f28dce0a940a0768f12"
          ],
          "issued": "2026-12-20T06:10:25Z",
          "expires": "2027-03-20T06:10:25Z"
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
  "claim": "sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c",
  "decision": "admit",
  "policy": {
    "name": "default",
    "version": 0,
    "tier": "standard"
  },
  "unmet": [],
  "unmet_empty_because": "every rule of tier standard is satisfied",
  "text": "admitted under policy default@0 (tier standard, 1 of 1 checks); refs/heads/main fast-forwarded to 606dbb18eca8",
  "admission": "sha256:0c19226d6f463935eb3577f298a6f4648285ee97c9810eda882745a6c22b9c8a",
  "produced": {
    "commit": {
      "kind": "git-commit-sha1",
      "value": "606dbb18eca880d2757981275e48c0f775d4c5e9"
    },
    "ref": "refs/heads/main",
    "mover": "user:vj@example.com"
  },
  "state": "admitted",
  "intent": {
    "intent": "sha256:82d78d0c2c84ad14bd298228e4d31cfb66eda7702a78fe3e44ebda218857c490",
    "state": "fulfilled"
  },
  "siblings": [],
  "satisfied_by": [
    "sha256:8a04e249d63e37422e18c480bee2285717b51db3a99272506a04b740e7ffc55c"
  ],
  "mode": "local"
}

$ git log --oneline main
606dbb1 make CSV parser streaming
8c35349 initial parser

$ jiv why src/parser/reader.py:1 --human
record: chain
admission:
  text: admitted under policy default@0 (tier standard)
  decision: admit
  admission: sha256:0c19226d6f463935eb3577f298a6f4648285ee97c9810eda882745a6c22b9c8a
  commit_reachable_from_durable_line: true
  created: 2026-12-20T06:10:25Z
  mode: local
  policy:
    name: default
    tier: standard
    version: 0
  produced:
    commit:
      kind: git-commit-sha1
      value: 606dbb18eca880d2757981275e48c0f775d4c5e9
    mover: user:vj@example.com
    ref: refs/heads/main
audit: sha256:99f23bb1912955d60765ec04f20c17903e380654b5c06626bb7e1f56124789ae
chain:
  - sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c
  - sha256:0c19226d6f463935eb3577f298a6f4648285ee97c9810eda882745a6c22b9c8a
  - sha256:82d78d0c2c84ad14bd298228e4d31cfb66eda7702a78fe3e44ebda218857c490
  - sha256:8a04e249d63e37422e18c480bee2285717b51db3a99272506a04b740e7ffc55c
claim:
  state: admitted
  base:
    commit:
      kind: git-commit-sha1
      value: 8c35349c0a60747e28312a0d64283c3a3174280a
    tree:
      kind: git-tree-sha1
      value: 852333f2211eaf8b7632fb111da6c4d26e8c1d00
  candidate:
    tree:
      kind: git-tree-sha1
      value: c56a4c9e53170b7d954fd3a38264da0badf703f6
  changed_paths:
    - src/parser/reader.py
  claim: sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c
  coverage: tree-only
  created: 2026-12-20T06:10:24Z
  fulfills: true
  host: git-worktree:../wt-a
  principal: user:vj@example.com
  producer: agent:git-worktree/wt-a
  rationale:
    - producer-supplied sha256:bb4291996363b4dd25fd6ed2a175014c2a8c1ccbac6d45cd03130ac842c55d7f
intent:
  state: fulfilled
  created: 2026-12-20T06:10:24Z
  external: (none)
  footprint:
    - src/parser/**
  goal: make CSV parser streaming
  intent: sha256:82d78d0c2c84ad14bd298228e4d31cfb66eda7702a78fe3e44ebda218857c490
  principal: user:vj@example.com
receipts:
  -
    check: ci
    check_version: 1c63f1b6afd7
    evidence:
      - sha256:a1bcdaf868653e1f33d6ddc1060f998750e3d75653410f28dce0a940a0768f12
    executions: 1
    expires: 2027-03-20T06:10:25Z
    final_state: pass
    issued: 2026-12-20T06:10:25Z
    memo_key: 9dcde5944e7c3759c20e0f0f4ef6fdb8b9136264c1618b9af7315bbe847a3acc
    policy:
      name: default
      version: 0
    receipt: sha256:8a04e249d63e37422e18c480bee2285717b51db3a99272506a04b740e7ffc55c
    reused: false
    status: pass
    verifier: verifier:shell/ci
resolved:
  claim: sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c
  commit: 606dbb18eca880d2757981275e48c0f775d4c5e9
  trailer: sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c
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
    "id": "sha256:0c19226d6f463935eb3577f298a6f4648285ee97c9810eda882745a6c22b9c8a",
    "omitted": "object truncated"
  },
  "audit": "sha256:afb871916ec61c6c813568c966629960e6476996976373472679bad7eec665c7",
  "claim": {
    "id": "sha256:8da97f27360a57f24d067af23f3a951a3385dc3be81e88d946fe9a682a0ae24c",
    "omitted": "object truncated"
  },
  "intent": {
    "id": "sha256:82d78d0c2c84ad14bd298228e4d31cfb66eda7702a78fe3e44ebda218857c490",
    "omitted": "object truncated"
  },
  "record": "chain",
  "target": "src/parser/reader.py:1"
}

$ jiv compare $C
error E_SCHEMA: two or more claims are required, got 1
  what failed: compare aligns sibling claims side by side (FR-704); a single claim has nothing to be compared against
  why:         name at least two sibling claim ids
  try:         jiv compare <claim-a> <claim-b>

$ # ledger and worktrees left at /tmp/jiv-quickstart
```
<!-- quickstart-output-end -->
