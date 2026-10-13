# jiv on Cloudflare: demo video script

Target length: 7:30 (the contest allows 5 to 10 minutes). Recorded as a screen capture with a voiceover; no face camera needed.

Judging weights this script is built around: originality and prototype quality 50%, multi-agent effectiveness 25%, usability 25%. Every scene below is tagged with the criterion it earns.

Items marked **[BUILD]** depend on pieces still being built (the Worker, the review page, the agent runner). When one lands, replace the marker with the real command or screen. Narration lines are written to be read aloud as is.

---

## The story in one sentence

Three agents race to fix the same bug in separate Artifacts forks; jiv checks each one with an independent verifier, admits exactly one under a named policy, records why the other two lost, and can answer "why is this line here?" for every line that ships.

## The sample app

`payments-demo`: a tiny service whose `POST /charge` double-charges a customer when a client retries. The intent is "make /charge idempotent". Three checks run against every candidate:

| Check | What it tests |
|---|---|
| `unit` | the existing test suite still passes |
| `retry-race` | 50 concurrent retries with one idempotency key produce exactly one charge |
| `same-response` | a retried request gets the original response back, not a new one or an error |

The three agents are seeded so the outcome is the same every take. The app, tests, checks, policy and agent solutions live in `demo/payments/`; `npm run matrix` there confirms the table below before each take, and `scripts/local-run.sh` plays the whole jiv flow locally.

| Agent | Approach | Result |
|---|---|---|
| A | remembers seen keys in an in-memory map | fails `retry-race` and `same-response` (concurrent requests all slip through between check and insert) |
| B | unique constraint on the key, returns 409 on a repeat | fails `same-response` (a retry gets an error, not the original receipt) |
| C | unique constraint plus a stored response replayed on repeat | passes all three |

A and B are plausible fixes a reviewer could approve at a glance. That is the point.

---

## Scene 1: The problem (0:00 to 0:40), originality

**Screen:** title card: "jiv: an admission gate for code written by agents". Then a terminal with three agent sessions side by side, all editing the same file.

**Narration:**
> When one agent writes code, a pull request still works. When ten agents attack the same bug at once, you get ten plausible diffs and a reviewer guessing which one is right. Git records what changed. It does not record what each change was trying to do, what checked it, or why it won over the others.
>
> jiv is a ledger and an admission gate for agent-written code, built on Cloudflare Workers and Artifacts. Let me show you.

## Scene 2: One intent, three forks (0:40 to 1:40), multi-agent

**Screen:** **[BUILD]** the review page, empty state. Type the intent into the page (or run `jiv intend "make /charge idempotent" --footprint "src/charge/**"`). The page shows the intent appear, then three attempt cards appear as the Worker creates three Artifacts forks.

**Narration:**
> I declare one intent: make the charge endpoint idempotent. jiv records it in the ledger and the Worker asks Artifacts for three forks of the project repository, one per agent.
>
> Each agent gets a token that can write only its own fork. No agent can touch the main repository. Only the admission service can.

**Callout on screen:** "Artifacts fork per attempt · repo-scoped token · main repo writable by the gate only"

## Scene 3: Agents work concurrently (1:40 to 2:40), multi-agent

**Screen:** **[BUILD]** the three agent containers streaming at once (split pane or the page's live activity feed). Pushes land; each attempt card flips to "claimed" and shows the files touched.

**Narration:**
> The three agents work at the same time, in separate containers. When an agent pushes, Artifacts fires an event and jiv turns the push into a claim: a signed record of exactly which tree was produced, for which intent, by which agent, and the agent's own rationale.
>
> Notice none of this is a branch or a pull request. A claim is a record about a tree. Git just stores the bytes.

## Scene 4: Independent verification (2:40 to 3:40), prototype quality

**Screen:** receipts arriving on each card: A shows `retry-race: fail`, B shows `same-response: fail`, C shows three passes. Then, in a terminal, an agent tries to submit a receipt for its own claim and gets `E_SELF_VERIFY`.

**Narration:**
> Every claim is checked by a verifier running under its own identity, not by the agent that wrote the code. Each check produces a receipt bound to the exact tree it tested.
>
> And the gate enforces that separation. Here agent A tries to sign a passing receipt for its own work. jiv refuses it: E_SELF_VERIFY. That rule is code, not a setting someone can turn off.

**Optional 15-second beat:** run the `cheat` candidate (`demo/payments/agents/cheat/`), which leaves the bug in and rewrites the database helper to under-count charges. It still fails `retry-race`.

> And an agent can't game the checks by editing them. The tests and the database helper always come from the main repository, never from the agent's fork.

## Scene 5: Compare and admit (3:40 to 5:00), usability

**Screen:** **[BUILD]** the comparison view: three columns, one per candidate, rows for files changed, each check, cost and the agent's rationale. Click Admit on C. The decision panel shows the real output: "admitted under policy payments-demo@1 (tier standard, 3 of 3 checks)". A and B flip to "lost to C", with the unmet rule named.

**Narration:**
> Here is the decision a reviewer actually faces: three candidates, side by side, with evidence instead of vibes. A looks fine until you see it loses a race under fifty concurrent retries. B is solid but breaks the retry contract.
>
> I admit C. jiv evaluates the team's policy, payments-demo version one, finds every required check satisfied, records the admission, and fast-forwards the main Artifacts repository to C's commit. A and B are not deleted. They are recorded as lost, with the reason.

**On-screen rule:** jiv never prints "verified" or "safe" on its own; every verdict names the policy and version. Keep that visible in the shot.

## Scene 6: Stale evidence (5:00 to 5:50), prototype quality

**Screen:** agent B, still working, rebases onto the new main and pushes an improved fix. Try to admit it with the old receipts: refused, naming the moved base. jiv re-runs only the checks whose inputs changed, then shows the new decision.

**Narration:**
> Now main has moved. Agent B updates its fix and asks to be admitted with the evidence it already has. jiv refuses: those receipts tested a tree on top of an older base, so they do not authorize this one. It re-runs only the checks the change could affect, and decides again on fresh evidence.

## Scene 7: Surviving a failure (5:50 to 6:30), prototype quality

**Screen:** cut the network to the admission service mid-admit (or kill it). The admission is recorded; the card shows "admitted, publication pending". Run `jiv forge reconcile --remote artifacts`: pending, exit 3. Run it with `--apply`: published. Run again: no-op.

**Narration:**
> What if the push to Artifacts fails halfway? The decision is already in the ledger, so nothing is lost and nothing is half-merged. jiv reads the real state of the repository, sees the admission isn't published yet, and finishes the fast-forward. It never forces a push, and running it twice does nothing the second time.

## Scene 8: Why is this line here? (6:30 to 7:10), usability

**Screen:** open a line in C's fix on main. Run `jiv why src/handler.js:22 --human` (or click the line on the page). The answer walks back: admission, claim, agent C, intent, the three receipts, and the two siblings that lost.

**Narration:**
> Six months from now, someone asks why this line exists. jiv answers from the ledger, not from commit messages: the admission that let it in, the claim and agent that wrote it, the intent it served, the checks it passed, and the alternatives it beat.

## Scene 9: Close (7:10 to 7:30)

**Screen:** architecture slide: Workers (coordination, UI) · Artifacts (project repo and one fork per attempt) · Containers (agents, verifiers, the jiv core) · Postgres (the ledger). Then the repo URL and "Apache-2.0".

**Narration:**
> Agents can write code faster than anyone can review it. jiv makes the part that matters, deciding what ships and being able to explain it later, something you can inspect instead of trust. It's open source under Apache 2.0. Thanks for watching.

---

## Before recording

- [ ] Seed the three agents so A fails `retry-race`, B fails `same-response`, C passes, and do two dry runs to confirm it is deterministic.
- [ ] Reset script that deletes the forks and resets the ledger, so every take starts clean.
- [ ] Terminal font at 18pt or larger, browser zoom at 125%, notifications off.
- [ ] Pre-create the stale-evidence and network-cut setups so scenes 6 and 7 take one command each.
- [ ] Record each scene as its own clip; stitch afterwards. A retake costs one scene, not the whole video.
- [ ] Check every on-screen verdict names a policy and version (constitution rule 3).

## If time runs short

Cut in this order, and stop as soon as you're under the deadline:

1. Scene 7 (failure recovery): the narration can become one line in Scene 5.
2. Scene 6 (stale evidence): mention it in the close instead.
3. Scene 4's `E_SELF_VERIFY` moment: keep the receipts, drop the refusal.

Never cut Scenes 2, 3 and 5. They are the qualification requirement (concurrent agents on Workers and Artifacts) and half the usability score.
