# Claude Code recorded-session fixtures (T-23)

Synthetic recordings of the Claude Code hook surface, consumed by the
claude-code adapter's replay harness (`internal/host/replay_test.go`). This is
the adapter-corpus equivalent of the Codex fixtures in `fixtures/codex/`: it is
a recorded vendor surface, not a generated conformance corpus — Article IX's
independence rule for `tools/genfixtures` does not apply here, but the
provenance rule does. Every file states its provenance (`source`:
`synthetic-hand-authored`); re-recording from a live session replaces the
provenance block (QUESTIONS.md O3 stays open).

## Format

- `base` / `candidate` — the workspace's file manifests before and after the
  session, plus the git tree digest of each (`git write-tree` over the
  manifest). The replay harness re-derives both digests with real git and
  fails on disagreement, so a hand-edit that breaks a digest cannot pass.
- `invocations` — the hook invocations in recorded order. Each carries `at`
  (the receipt time the replay injects as `JIV_NOW`), `hook` (empty for a
  change that landed while capture was lost — the tool effect with no hook
  delivery), `payload` (exactly what the hook command receives on stdin) and
  optional `apply` (the file state the tool established before the hook
  fires; only meaningful for PostToolUse and hookless changes).
- `adopt_after_invocation` — where `jiv adopt --host claude-code` runs in the
  replay for the verb-level test (the M1 order: session starts, adopt binds
  the attempt, the agent works, claim reads the capture).
- `provenance.expectations` — what the adapter must derive: coverage class,
  gap intervals, covered/uncovered paths, per-path authorship.

Payloads deliberately carry fields outside the Article XII allowlist
(`tool_input` arguments, `transcript_path`) and a conspicuous
`SECRET-DO-NOT-PERSIST-0123456789` marker; the drop-at-write tests assert none
of it reaches the capture log.

## Hooking a real session (M1)

1. Build the sidecar once: `go build -o /usr/local/bin/jiv-claude-hook ./cmd/jiv-claude-hook`.
2. In the repository where the Claude Code session runs (a checkout or linked
   worktree of the durable repo), add to `.claude/settings.json`:

   ```json
   {
     "hooks": {
       "SessionStart": [{"hooks": [{"type": "command", "command": "jiv-claude-hook"}]}],
       "Stop": [{"hooks": [{"type": "command", "command": "jiv-claude-hook"}]}],
       "PreToolUse": [{"hooks": [{"type": "command", "command": "jiv-claude-hook"}]}],
       "PostToolUse": [{"hooks": [{"type": "command", "command": "jiv-claude-hook"}]}]
     }
   }
   ```

3. Run the session. Claude Code invokes the hook command with the payload on
   stdin and the session's working directory as cwd; the sidecar appends one
   allowlisted record per invocation to `.jiv/capture/events.ndjson` and never
   fails the session (exit 0, diagnostics on stderr).
4. `jiv adopt --host claude-code --locator <workspace> --intent <id>` binds the
   attempt; `jiv claim --attempt <id> --intent <id>` reads the capture at claim
   time, classifies coverage, and marks hunks inside a capture gap `unknown`.

## Limitations recorded for v0

- Bash and other non-file tool calls are recorded as timing evidence only;
  their tree effects surface as unexplained changes (`unknown` authorship).
- One capture stream per workspace: concurrent sessions in one workspace
  share `.jiv/capture/events.ndjson`, so gap intervals may span inter-session
  holes. Authorship stays honest regardless — only paths whose candidate blob
  digest matches an event link are `agent`.
- Pre/Post pairing is LIFO per tool; Claude Code hook payloads carry no tool
  call id to pair on exactly.
