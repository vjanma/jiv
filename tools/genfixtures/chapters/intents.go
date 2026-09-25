package chapters

// The intents chapter (FR-101..106, FR-201..206): the producer side of the
// ledger through the binary. Two fixture classes live here:
//
//   - verb fixtures (type "verb"): a caller identity plus a verb input,
//     judged in-process through the action registry (internal/verbs). This
//     is the only way to pin the registry index's advice (FR-102), the
//     D-26 lease lifecycle (FR-103), claim-time lease enforcement
//     (FR-104), and the host adapter contract's refusal side (FR-202).
//
//   - envelope fixtures: DSSE preconditions plus one input node, as in
//     every other chapter — the action-evidence events (FR-203) and the
//     single-producer rule's graph side (FR-206).
//
// The harness scaffolds a real git repository whose durable line carries
// one ordinary commit (README.md with fixed bytes); verbWorkspaceTree is
// that commit's tree digest, computed with the same content-addressed
// algorithm git uses, so claim-level fixtures judge against a base tree
// that exists in a real repository — synthetic digests (1111…) cannot.
//
// Expiry and TTL fixtures judge against the chapter's pinned clock (now):
// the verb harness pins JIV_NOW from the fixture's now, so lease expiries
// are deterministic by construction. Fixtures driving hosts that cannot
// complete in a conformance environment (codex-cloud's vendor surface,
// adopt --from-claim's materializer) pin today's refusal verdicts; the
// requirement rows carry the expected-failure declarations naming the
// implementing tasks (T-61, T-53).

// verbWorkspaceFiles is the file set the verb harness scaffolds into its
// workspace repo (scaffoldGit in internal/verbs).
var verbWorkspaceFiles = M{"README.md": "fixture workspace\n"}

// verbWorkspaceTree is that file set's real git tree digest: the base tree
// every seeded attempt and adopt output in this chapter carries.
var verbWorkspaceTree = gitTreeDigest(verbWorkspaceFiles)["value"].(string)

// chapterNow is the chapter's pinned clock: every verb fixture runs under
// JIV_NOW set to it, so lease TTLs and expiry verdicts are reproducible.
const chapterNow = now

// leasePolicyYAML is the chapter's lease policy, signed into the harness
// repo at .jiv/policy.yaml by the harness (fixtures declare secOwner's key,
// which the harness installs with its private half).
const leasePolicyYAML = `name: lease-policy
version: 1
signed_by: role:security-owner
tiers:
  - name: standard
    require_check: [{ check: ci }]
lease: { paths: ["src/db/**", "migrations/**"], ttl: 24h, breakable_by: security-owner }
retry: { max_inconclusive: 2 }
expiry: { claim_tree_ttl: 30d, evidence_ttl: 90d, advice_lookback: 180d }
`

// tierPolicyYAML is a two-tier policy whose classify paths split src/**
// (standard) from payments/** and auth/** (protected).
const tierPolicyYAML = `name: tier-policy
version: 1
signed_by: role:security-owner
tiers:
  - name: standard
    classify: { paths: ["src/**"] }
    require_check: [{ check: ci }]
  - name: protected
    classify: { paths: ["payments/**", "auth/**"] }
    require_check: [{ check: security-scan }]
retry: { max_inconclusive: 2 }
expiry: { claim_tree_ttl: 30d, evidence_ttl: 90d, advice_lookback: 180d }
`

// producerOn is a producer whose host locator points at a workspace the
// verb harness prepares (the git-worktree adapter resolves locators
// relative to the repo root; ../wt-a is the sibling worktree layout the
// existing verb tests use).
func producerOn(agent, locator string) M {
	p := producer(agent)
	p["host"] = M{"kind": "git-worktree", "locator": locator}
	return p
}

// verbFx builds a verb-level fixture from a seeded chain: the chain's
// ledger prefixes the workspace's ledger, its keys are installed, and the
// invocation names the caller and the verb input. Verb fixtures judge the
// real base tree, so their durable-tree hook is the scaffolded repo's own.
func verbFx(c *chain, name, desc, class string, reqs []string, caller, verb string, in, expect M) fixture {
	f := finish(c, name, desc, nil, expect, nil)
	f.Type = "verb"
	f.Class = class
	f.Requirements = reqs
	f.DurableTree = treeDigest(verbWorkspaceTree)
	// The caller's identity is always a fixture key: verbs sign as the
	// caller (intend as the principal) and the keystore needs the key
	// installed even when the chain seeds nothing.
	f.Keys[caller] = pubB64(caller)
	f.Invocation = M{"caller": caller, "verb": verb, "in": in}
	return f
}

// envFx builds an envelope fixture with the chapter's class and
// requirement mappings (finish's defaults otherwise).
func envFx(c *chain, name, desc, class string, reqs []string, inv []string, expect, input M) fixture {
	f := finish(c, name, desc, inv, expect, input)
	f.Type = class
	f.Requirements = reqs
	return f
}

// withPolicy is a verb fixture that installs a signed policy file.
func withPolicy(f fixture, policyYAML string) fixture {
	f.Invocation["policy"] = policyYAML
	f.Keys[secOwner] = pubB64(secOwner)
	return f
}

// withWorktrees declares harness-side workspaces: a locator (resolved
// relative to the repo root, matching the adapter) plus the files the
// harness writes into it before the verb runs.
func withWorktrees(f fixture, wts ...M) fixture {
	f.Invocation["worktrees"] = wts
	return f
}

// withForeignRepos declares standalone git repositories the harness
// creates at the given repo-root-relative names — not worktrees of the
// workspace repo, so the adapter must refuse them (Article II).
func withForeignRepos(f fixture, names ...string) fixture {
	f.Invocation["gitInit"] = names
	return f
}

// leaseStmtAt is a lease with an explicit expiry, so one builder serves the
// active (after the pinned now) and expired (before it) halves of the
// lifecycle.
func leaseStmtAt(intentID, path, expires string) M {
	return statement("lease",
		[]M{{"name": "path", "digest": M{"sha256": sha256Hex(path)}}},
		M{"path_class": "**/schema.json", "path": path, "holder": intentID, "granted": t1, "expires": expires})
}

// claimSeedChain seeds intent + attempt with the real base tree — the
// precondition every claim-time verb fixture starts from. The attempt's
// producer points at the wt-a worktree the harness prepares.
func claimSeedChain() (c *chain, intentID, attemptID string) {
	c = newChain()
	intentID = c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
	attemptID = c.add(attemptStmt(intentID, producerOn(producerA, "../wt-a"), verbWorkspaceTree), producerA)
	return
}

// admittedChainInline builds intent, attempt, claim, receipt, policy node
// and admission on one chain, returning the ids the advice fixtures cite.
func admittedChainInline(c *chain) (intentID, attemptID, claimID, receiptID, admissionID string) {
	intentID = c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
	attemptID = c.add(attemptStmt(intentID, producer(producerA), verbWorkspaceTree), producerA)
	claimID = c.add(claimStmt(intentID, attemptID, producer(producerA), verbWorkspaceTree, candTree, nil), producerA)
	receiptID = c.add(receiptStmt(claimID, verifierCI, "pass", "2026-09-30T00:00:00Z"), verifierCI)
	c.add(policyNodeStmt(), secOwner)
	admissionID = c.add(admissionStmt(claimID, []string{receiptID}, true), principal)
	return
}

func Intents() []fixture {
	out := []fixture{}

	// ---- FR-101: intent registration ----

	// int-intent-registered
	out = append(out, verbFx(newChain(), "int-intent-registered",
		"An intent registered through the binary carries its goal, footprint and principal, and starts open (FR-101).",
		"happy", []string{"FR-101", "FR-102"}, principal, "intend",
		M{"goal": "make CSV parser streaming", "footprint": []string{"src/parser/**"}},
		M{"ok": true, "fields": M{"state": "open", "goal": "make CSV parser streaming", "advice.tier": "standard"}}))

	// int-intent-goal-empty
	out = append(out, verbFx(newChain(), "int-intent-goal-empty",
		"Intending with a blank goal is refused: an intent is a goal plus a footprint (FR-101).",
		"adversarial", []string{"FR-101"}, principal, "intend",
		M{"goal": "   ", "footprint": []string{"src/**"}},
		fail("E_SCHEMA")))

	// int-intent-footprint-empty
	out = append(out, verbFx(newChain(), "int-intent-footprint-empty",
		"Intending with no footprint is refused with E_FOOTPRINT_EMPTY at the verb layer: the registry cannot answer who else is in no paths (FR-101, FR-102). The envelope layer rejects the same node with E_SCHEMA — the verb's teaching error is the finer refusal.",
		"adversarial", []string{"FR-101", "FR-102"}, principal, "intend",
		M{"goal": "unscoped work", "footprint": []string{}},
		fail("E_FOOTPRINT_EMPTY")))

	// int-intent-goal-over-max
	{
		goal := ""
		for len(goal) <= 2000 {
			goal += "word "
		}
		out = append(out, verbFx(newChain(), "int-intent-goal-over-max",
			"An intent whose goal exceeds 2000 characters is refused at the verb layer (FR-101; NFR-06's bounded field, enforced where the goal is typed).",
			"boundary", []string{"FR-101"}, principal, "intend",
			M{"goal": goal, "footprint": []string{"src/**"}},
			fail("E_SCHEMA")))
	}

	// int-intent-externals
	{
		c := newChain()
		s := intentStmt("sync orders to the warehouse", []string{"src/**", "docs/runbooks/**"}, "")
		s["predicate"].(M)["external"] = []string{"db:orders", "jira:proj-7"}
		env, _ := c.stamp(s, principal)
		out = append(out, envFx(c, "int-intent-externals",
			"An intent whose footprint mixes path globs and whose external ids name two external systems is accepted (FR-101).",
			"happy", []string{"FR-101"}, nil, ok(""), env))
	}

	// ---- FR-102: the registry index's advice ----

	// int-advice-overlap-shape
	{
		c := newChain()
		sibling := c.add(intentStmt("touch the parser", []string{"src/parser/**"}, ""), principal)
		c.add(attemptStmt(sibling, producer(producerA), verbWorkspaceTree), producerA)
		out = append(out, verbFx(c, "int-advice-overlap-shape",
			"Intending an overlapping footprint names the sibling intent's id and goal and its attempt's producer and host — the registry index answers who else is here (FR-102).",
			"happy", []string{"FR-102"}, principal, "intend",
			M{"goal": "parse CSV streaming", "footprint": []string{"src/parser/**"}},
			M{"ok": true, "fields": M{
				"advice.overlapping.0.intent":      sibling,
				"advice.overlapping.0.goal":        "touch the parser",
				"advice.overlapping.0.producers.0": producerA,
				"advice.overlapping.0.hosts.0":     "git-worktree:../wt-a",
			}}))
	}

	// int-advice-overlap-disjoint
	{
		c := newChain()
		c.add(intentStmt("rewrite the runbooks", []string{"docs/**"}, ""), principal)
		out = append(out, verbFx(c, "int-advice-overlap-disjoint",
			"Intending a disjoint footprint reports why the overlap list is empty — an empty advice section is named, never silent (FR-102).",
			"boundary", []string{"FR-102"}, principal, "intend",
			M{"goal": "parse CSV streaming", "footprint": []string{"src/parser/**"}},
			M{"ok": true, "fields": M{
				"advice.overlapping_empty_because": "no other open intent has a footprint overlapping src/parser/**",
			}}))
	}

	// int-advice-history-lost
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i1, producer(producerA), verbWorkspaceTree), producerA)
		cl1 := c.add(claimStmt(i1, a1, producer(producerA), verbWorkspaceTree, candTree, nil), producerA)
		cl2 := c.add(claimStmt(i1, a1, producer(producerA), verbWorkspaceTree, candTreeB, nil), producerA)
		r1 := c.add(receiptStmtFor(cl2, candTreeB, verifierCI, "pass", "2026-09-30T00:00:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		c.add(admissionStmt(cl2, []string{r1}, true), principal)
		out = append(out, verbFx(c, "int-advice-history-lost",
			"Intending an overlapping footprint names the sibling claim that lost its intent's admission — state lost, with the reason and the paths that overlapped (FR-102).",
			"happy", []string{"FR-102"}, principal, "intend",
			M{"goal": "parse CSV streaming again", "footprint": []string{"src/parser/**"}},
			M{"ok": true, "fields": M{
				"advice.history.0.claim":   cl1,
				"advice.history.0.state":   "lost",
				"advice.history.0.reason":  "superseded-by-admission: a sibling claim for the same intent was admitted",
				"advice.history.0.paths.0": "src/parser/reader.py",
			}}))
	}

	// int-advice-history-revoked
	{
		c := newChain()
		_, _, cl, _, ad := admittedChainInline(c)
		ri := c.add(intentStmt("revoke: make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		ra := c.add(attemptStmt(ri, producer(producerA), verbWorkspaceTree), producerA)
		revert := claimStmt(ri, ra, producer(producerA), verbWorkspaceTree, candTreeB, nil)
		revert["predicate"].(M)["reverts"] = cl
		rv := c.add(revert, producerA)
		c.add(revocationStmt(ad, rv), principal)
		out = append(out, verbFx(c, "int-advice-history-revoked",
			"Intending an overlapping footprint names the revoked claim, its revocation reason, and the paths that overlapped (FR-102).",
			"happy", []string{"FR-102"}, principal, "intend",
			M{"goal": "parse CSV streaming again", "footprint": []string{"src/parser/**"}},
			M{"ok": true, "fields": M{
				"advice.history.0.claim":   cl,
				"advice.history.0.state":   "revoked",
				"advice.history.0.reason":  "revoked: regression in production",
				"advice.history.0.paths.0": "src/parser/reader.py",
			}}))
	}

	// int-advice-tier-protected
	out = append(out, withPolicy(verbFx(newChain(), "int-advice-tier-protected",
		"Intending a footprint no tier's classify paths match falls to the last tier — the catch-all — and the advice names it and the policy (FR-102).",
		"boundary", []string{"FR-102"}, principal, "intend",
		M{"goal": "document the parser", "footprint": []string{"docs/**"}},
		M{"ok": true, "fields": M{"advice.tier": "protected", "advice.policy.name": "tier-policy"}}),
		tierPolicyYAML))

	// int-advice-tier-standard
	out = append(out, withPolicy(verbFx(newChain(), "int-advice-tier-standard",
		"Intending a footprint inside a tier's classify paths falls to that tier (FR-102).",
		"boundary", []string{"FR-102"}, principal, "intend",
		M{"goal": "parse CSV streaming", "footprint": []string{"src/parser/**"}},
		M{"ok": true, "fields": M{"advice.tier": "standard"}}),
		tierPolicyYAML))

	// int-advice-leases-required
	out = append(out, withPolicy(verbFx(newChain(), "int-advice-leases-required",
		"Intending a footprint overlapping a lease-protected path class names the class and the policy's TTL in the advice — the agent learns the lease requirement before granting (FR-102, FR-103).",
		"happy", []string{"FR-102", "FR-103"}, principal, "intend",
		M{"goal": "migrate the schema", "footprint": []string{"src/db/schema.json"}},
		M{"ok": true, "fields": M{
			"advice.leases.0.path_class": "src/db/**",
			"advice.leases.0.ttl":        "24h",
		}}),
		leasePolicyYAML))

	// int-advice-leases-held-by-other
	{
		c := newChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		c.add(leaseStmtAt(i1, "src/db/schema.json", "2026-09-03T14:00:00Z"), principal)
		out = append(out, withPolicy(verbFx(c, "int-advice-leases-held-by-other",
			"Intending a protected path whose lease is actively held by another intent names the holder and the expiry in the advice (FR-102, FR-103).",
			"boundary", []string{"FR-102", "FR-103"}, principal, "intend",
			M{"goal": "migrate the schema again", "footprint": []string{"src/db/schema.json"}},
			M{"ok": true, "fields": M{
				"advice.leases.0.path_class": "src/db/**",
				"advice.leases.0.holder":     i1,
				"advice.leases.0.expires":    "2026-09-03T14:00:00Z",
			}}),
			leasePolicyYAML))
	}

	// int-advice-leases-none
	out = append(out, verbFx(newChain(), "int-advice-leases-none",
		"Under the default policy — no lease rule — the advice says why the lease list is empty: an empty section is named, never silent (FR-102).",
		"boundary", []string{"FR-102"}, principal, "intend",
		M{"goal": "parse CSV streaming", "footprint": []string{"src/parser/**"}},
		M{"ok": true, "fields": M{
			"advice.leases_empty_because": "policy default@0 declares no lease-protected path class overlapping this footprint",
		}}))

	// ---- FR-106: parent intents ----

	// int-intent-parent-advice
	{
		c := newChain()
		parent := c.add(intentStmt("ship the schema migration", []string{"src/**"}, ""), principal)
		sibling := c.add(intentStmt("touch the schema", []string{"src/db/**"}, ""), principal)
		out = append(out, verbFx(c, "int-intent-parent-advice",
			"A child intent records its parent and merges the parent's advice into its own: parent_advice_included is set and the parent's overlapping sibling is deduplicated into one overlap entry (FR-106).",
			"happy", []string{"FR-106", "FR-102"}, principal, "intend",
			M{"goal": "migrate the schema", "footprint": []string{"src/db/schema.json"}, "parent": parent},
			M{"ok": true, "fields": M{
				"parent":                        parent,
				"advice.parent_advice_included": true,
				"advice.overlapping.0.intent":   sibling,
			}}))
	}

	// int-intent-parent-closed
	{
		c := newChain()
		parent := c.add(intentStmt("ship the schema migration", []string{"src/**"}, ""), principal)
		c.add(eventStmt("intent", parent, 0, "jiv", "intent.close", 0), principal)
		out = append(out, verbFx(c, "int-intent-parent-closed",
			"A child intent under a closed parent is refused: a parent's terminal state propagates to its children (FR-106).",
			"adversarial", []string{"FR-106"}, principal, "intend",
			M{"goal": "migrate the schema", "footprint": []string{"src/db/**"}, "parent": parent},
			fail("E_PARENT_CLOSED")))
	}

	// int-intent-parent-dangling
	out = append(out, verbFx(newChain(), "int-intent-parent-dangling",
		"A child intent naming a parent id that matches no intent is refused: references resolve or the verb fails closed (FR-106).",
		"adversarial", []string{"FR-106"}, principal, "intend",
		M{"goal": "migrate the schema", "footprint": []string{"src/db/**"}, "parent": "abc12345def"},
		fail("E_NOT_FOUND")))

	// ---- FR-103: leases granted at intend, lifecycle per D-26 ----

	// int-lease-granted
	out = append(out, withPolicy(verbFx(newChain(), "int-lease-granted",
		"Intending with --lease grants a lease held by the new intent, expiring one policy TTL after the pinned now (FR-103).",
		"happy", []string{"FR-103"}, principal, "intend",
		M{"goal": "migrate the schema", "footprint": []string{"src/db/schema.json"}, "lease": []string{"src/db/schema.json"}},
		M{"ok": true, "fields": M{
			"state":            "open",
			"leases.0.path":    "src/db/schema.json",
			"leases.0.state":   "held",
			"leases.0.expires": "2026-09-04T12:00:00Z",
		}}),
		leasePolicyYAML))

	// int-lease-conflict
	{
		c := newChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		c.add(leaseStmtAt(i1, "src/db/schema.json", "2026-09-03T14:00:00Z"), principal)
		out = append(out, withPolicy(verbFx(c, "int-lease-conflict",
			"Intending --lease on a path whose lease is actively held by another intent is refused with E_LEASE_HELD, naming the holder and the expiry (FR-103).",
			"adversarial", []string{"FR-103"}, principal, "intend",
			M{"goal": "migrate the schema again", "footprint": []string{"src/db/schema.json"}, "lease": []string{"src/db/schema.json"}},
			M{"ok": false, "error": "E_LEASE_HELD", "contains": []string{i1, "2026-09-03T14:00:00Z"}}),
			leasePolicyYAML))
	}

	// int-lease-renew
	{
		c := newChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		c.add(leaseStmtAt(i1, "src/db/schema.json", "2026-09-03T14:00:00Z"), principal)
		out = append(out, withPolicy(verbFx(c, "int-lease-renew",
			"Intending --renew on an open intent re-grants its held leases with a fresh TTL; the action names itself renewed (FR-103, D-26).",
			"happy", []string{"FR-103"}, principal, "intend",
			M{"renew": i1},
			M{"ok": true, "fields": M{"lease_action.action": "renewed"}}),
			leasePolicyYAML))
	}

	// int-lease-release
	{
		c := newChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		l1 := c.add(leaseStmtAt(i1, "src/db/schema.json", "2026-09-03T14:00:00Z"), principal)
		out = append(out, withPolicy(verbFx(c, "int-lease-release",
			"Intending --release on an open intent releases its held leases; the action names the released lease id (FR-103, D-26).",
			"happy", []string{"FR-103"}, principal, "intend",
			M{"release": i1},
			M{"ok": true, "fields": M{"lease_action.action": "released", "lease_action.leases.0": l1}}),
			leasePolicyYAML))
	}

	// int-lease-expired-regrant
	{
		c := newChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		c.add(leaseStmtAt(i1, "src/db/schema.json", "2026-09-03T10:00:00Z"), principal)
		out = append(out, withPolicy(verbFx(c, "int-lease-expired-regrant",
			"A lease that expired before the pinned clock no longer blocks: expiry frees the path, and a new intent's --lease succeeds (FR-103).",
			"boundary", []string{"FR-103"}, principal, "intend",
			M{"goal": "migrate the schema after expiry", "footprint": []string{"src/db/schema.json"}, "lease": []string{"src/db/schema.json"}},
			M{"ok": true, "fields": M{"leases.0.path": "src/db/schema.json"}}),
			leasePolicyYAML))
	}

	// int-lease-break-authorized
	{
		c := newChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		l1 := c.add(leaseStmtAt(i1, "src/db/schema.json", "2026-09-03T14:00:00Z"), principal)
		out = append(out, withPolicy(verbFx(c, "int-lease-break-authorized",
			"The breakable_by role breaks an active lease by its id, with a reason; the action names the breaker (FR-103, D-26).",
			"boundary", []string{"FR-103"}, secOwner, "intend",
			M{"break": l1, "reason": "holder abandoned the migration"},
			M{"ok": true, "fields": M{"lease_action.action": "broken", "lease_action.by": secOwner}}),
			leasePolicyYAML))
	}

	// int-lease-break-unauthorized
	{
		c := newChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		l1 := c.add(leaseStmtAt(i1, "src/db/schema.json", "2026-09-03T14:00:00Z"), principal)
		out = append(out, withPolicy(verbFx(c, "int-lease-break-unauthorized",
			"A principal without the breakable_by role may not break a lease (FR-103, rule 7).",
			"adversarial", []string{"FR-103"}, principal, "intend",
			M{"break": l1, "reason": "because I want the path"},
			fail("E_UNAUTHORIZED")),
			leasePolicyYAML))
	}

	// int-lease-unprotected-path
	out = append(out, withPolicy(verbFx(newChain(), "int-lease-unprotected-path",
		"--lease on a path outside every protected class is refused: only policy-named classes take leases (FR-103).",
		"adversarial", []string{"FR-103"}, principal, "intend",
		M{"goal": "lease the readme", "footprint": []string{"src/**"}, "lease": []string{"README.md"}},
		fail("E_SCHEMA")),
		leasePolicyYAML))

	// int-lease-renew-nothing
	{
		c := newChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		out = append(out, withPolicy(verbFx(c, "int-lease-renew-nothing",
			"Renewing an intent that holds no lease reports why the action's lease list is empty (FR-103).",
			"boundary", []string{"FR-103"}, principal, "intend",
			M{"renew": i1},
			M{"ok": true, "fields": M{"lease_action.leases_empty_because": "intent holds no active lease to renew"}}),
			leasePolicyYAML))
	}

	// ---- FR-104: enforcement at claim, holder and expiry named ----

	// int-claim-lease-missing
	{
		c, _, attemptID := claimSeedChain()
		out = append(out, withPolicy(withWorktrees(verbFx(c, "int-claim-lease-missing",
			"A claim whose changed paths include a lease-protected path while its intent holds no lease is refused with E_LEASE_HELD — the claim-time half of rule 7 (FR-104).",
			"adversarial", []string{"FR-104"}, principal, "claim",
			M{"attempt": attemptID},
			M{"ok": false, "error": "E_LEASE_HELD", "contains": []string{"lease-protected path changed without a lease"}}),
			M{"locator": "../wt-a", "files": M{"src/db/schema.json": "create table t (id integer);\n"}}),
			leasePolicyYAML))
	}

	// int-claim-lease-held-by-other
	{
		c, _, attemptID := claimSeedChain()
		i1 := c.add(intentStmt("migrate the schema", []string{"src/db/schema.json"}, ""), principal)
		c.add(leaseStmtAt(i1, "src/db/schema.json", "2026-09-03T14:00:00Z"), principal)
		out = append(out, withPolicy(withWorktrees(verbFx(c, "int-claim-lease-held-by-other",
			"A claim over a protected path whose lease is actively held by another intent is refused with E_LEASE_HELD naming that holder and the expiry (FR-104).",
			"adversarial", []string{"FR-104"}, principal, "claim",
			M{"attempt": attemptID},
			M{"ok": false, "error": "E_LEASE_HELD", "contains": []string{i1, "2026-09-03T14:00:00Z"}}),
			M{"locator": "../wt-a", "files": M{"src/db/schema.json": "create table t (id integer);\n"}}),
			leasePolicyYAML))
	}

	// int-claim-lease-self
	{
		c, i2, attemptID := claimSeedChain()
		c.add(leaseStmtAt(i2, "src/db/schema.json", "2026-09-03T14:00:00Z"), principal)
		out = append(out, withPolicy(withWorktrees(verbFx(c, "int-claim-lease-self",
			"A claim over a protected path whose lease is held by the claiming intent itself is accepted (FR-104).",
			"happy", []string{"FR-104", "FR-204"}, principal, "claim",
			M{"attempt": attemptID},
			M{"ok": true, "fields": M{"state": "recorded", "coverage": "tree-only"}}),
			M{"locator": "../wt-a", "files": M{"src/db/schema.json": "create table t (id integer);\n"}}),
			leasePolicyYAML))
	}

	// int-claim-lease-expired
	{
		c, i2, attemptID := claimSeedChain()
		c.add(leaseStmtAt(i2, "src/db/schema.json", "2026-09-03T10:00:00Z"), principal)
		out = append(out, withPolicy(withWorktrees(verbFx(c, "int-claim-lease-expired",
			"A lease that expired before the pinned clock is not an active lease: claiming the protected path is refused fail-closed, exactly like a missing lease — expiry is judged against the fixture's now (FR-104, D-26).",
			"boundary", []string{"FR-103", "FR-104"}, principal, "claim",
			M{"attempt": attemptID},
			fail("E_LEASE_HELD")),
			M{"locator": "../wt-a", "files": M{"src/db/schema.json": "create table t (id integer);\n"}}),
			leasePolicyYAML))
	}

	// ---- FR-204: coverage is tree-only for the eventless git-worktree host ----

	// int-claim-tree-only
	{
		c, _, attemptID := claimSeedChain()
		out = append(out, withWorktrees(verbFx(c, "int-claim-tree-only",
			"A claim over a git-worktree attempt whose host emits no action events still records the claim, with coverage tree-only and authorship unknown — gaps are named, never guessed (FR-204).",
			"happy", []string{"FR-204", "FR-201", "FR-206"}, principal, "claim",
			M{"attempt": attemptID},
			M{"ok": true, "fields": M{"coverage": "tree-only", "authorship": "unknown (tree-only)"}}),
			M{"locator": "../wt-a", "files": M{"src/parser/reader.py": "def rows(path):\n    return open(path).readlines()\n"}}))
	}

	// int-claim-tree-only-many-files
	{
		c, _, attemptID := claimSeedChain()
		out = append(out, withWorktrees(verbFx(c, "int-claim-tree-only-many-files",
			"A multi-file change from the eventless git-worktree host still classifies the whole attempt tree-only — the class is the host's capture capability, not a per-file judgment (FR-204).",
			"boundary", []string{"FR-204"}, principal, "claim",
			M{"attempt": attemptID},
			M{"ok": true, "fields": M{"coverage": "tree-only"}}),
			M{"locator": "../wt-a", "files": M{
				"src/parser/reader.py": "def rows(path):\n    return open(path).readlines()\n",
				"src/parser/writer.py": "def write(path, rows):\n    pass\n",
				"docs/notes.md":        "notes\n",
			}}))
	}

	// ---- FR-201 / FR-202: adopt and the host adapter contract ----

	// int-adopt-happy
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		out = append(out, verbFx(c, "int-adopt-happy",
			"Adopting an open intent onto the git-worktree host creates the detached worktree from the durable line and records an attempt naming the intent, the locator-derived producer, the real base tree and tree-only coverage (FR-201).",
			"happy", []string{"FR-201", "FR-204"}, principal, "adopt",
			M{"host": "git-worktree", "locator": "wt-b", "intent": i1},
			M{"ok": true, "fields": M{"state": "adopted", "coverage": "tree-only", "intent": i1,
				"producer": "agent:git-worktree/wt-b", "base.tree": treeDigest(verbWorkspaceTree)}}))
	}

	// int-adopt-explicit-producer
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		out = append(out, verbFx(c, "int-adopt-explicit-producer",
			"Adopting with an explicit producer records that producer as the attempt's (FR-201).",
			"boundary", []string{"FR-201"}, principal, "adopt",
			M{"host": "git-worktree", "locator": "wt-b", "intent": i1, "producer": producerB},
			M{"ok": true, "fields": M{"producer": producerB}}))
	}

	// int-adopt-locator-trailing-slash
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		out = append(out, verbFx(c, "int-adopt-locator-trailing-slash",
			"Adopting with a trailing-slash locator normalizes it before deriving the producer and creating the workspace — one workspace, not two spellings of it (FR-202).",
			"boundary", []string{"FR-202"}, principal, "adopt",
			M{"host": "git-worktree", "locator": "wt-b/", "intent": i1},
			M{"ok": true, "fields": M{"producer": "agent:git-worktree/wt-b"}}))
	}

	// int-adopt-locator-required
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		out = append(out, verbFx(c, "int-adopt-locator-required",
			"Adopting the git-worktree host without a locator is refused: the host contract needs a workspace path (FR-201, FR-202).",
			"adversarial", []string{"FR-201", "FR-202"}, principal, "adopt",
			M{"host": "git-worktree", "intent": i1},
			fail("E_SCHEMA")))
	}

	// int-adopt-from-claim
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i1, producer(producerA), verbWorkspaceTree), producerA)
		cl1 := c.add(claimStmt(i1, a1, producer(producerA), verbWorkspaceTree, candTree, nil), producerA)
		out = append(out, verbFx(c, "int-adopt-from-claim",
			"adopt --from-claim — adopting from a prior claim's workspace — is refused today with E_NOT_IMPLEMENTED; the fixture pins the refusal until the materializer lands (T-53, FR-205).",
			"boundary", []string{"FR-205"}, principal, "adopt",
			M{"from_claim": cl1, "intent": i1},
			fail("E_NOT_IMPLEMENTED")))
	}

	// int-adopt-from-claim-unknown
	out = append(out, verbFx(newChain(), "int-adopt-from-claim-unknown",
		"adopt --from-claim naming a claim that matches no node is refused with the same E_NOT_IMPLEMENTED — the gate precedes resolution, so an unknown id buys nothing (FR-205, T-53).",
		"adversarial", []string{"FR-205"}, principal, "adopt",
		M{"from_claim": "abc12345def"},
		fail("E_NOT_IMPLEMENTED")))

	// int-adopt-from-claim-with-args
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i1, producer(producerA), verbWorkspaceTree), producerA)
		cl1 := c.add(claimStmt(i1, a1, producer(producerA), verbWorkspaceTree, candTree, nil), producerA)
		out = append(out, verbFx(c, "int-adopt-from-claim-with-args",
			"A from-claim adopt with every other argument valid — host, locator, a real open intent, a real claim id — is still refused: the unimplemented surface wins over any arguments (FR-205, T-53).",
			"adversarial", []string{"FR-205"}, principal, "adopt",
			M{"from_claim": cl1, "host": "git-worktree", "locator": "wt-b", "intent": i1},
			fail("E_NOT_IMPLEMENTED")))
	}

	// int-adopt-host-codex-cloud
	{
		c := newChain()
		i1 := c.add(intentStmt("cloud-side refactor", []string{"src/**"}, ""), principal)
		out = append(out, verbFx(c, "int-adopt-host-codex-cloud",
			"Adopting the codex-cloud host is refused with E_HOST_UNREACHABLE in a conformance environment — the vendor task surface (T-61) is unreachable without its endpoint; conformant builds surface the same refusal rather than guessing a base tree (FR-202).",
			"adversarial", []string{"FR-202"}, principal, "adopt",
			M{"host": "codex-cloud", "locator": "codex://agents-api/acme/repo/task-42", "intent": i1},
			fail("E_HOST_UNREACHABLE")))
	}

	// int-adopt-host-unknown
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/**"}, ""), principal)
		out = append(out, verbFx(c, "int-adopt-host-unknown",
			"Adopting a host kind outside the closed five-kind set is refused with E_HOST_UNREACHABLE (FR-202).",
			"adversarial", []string{"FR-202"}, principal, "adopt",
			M{"host": "magic", "locator": "nowhere", "intent": i1},
			fail("E_HOST_UNREACHABLE")))
	}

	// int-adopt-host-foreign-repo
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/**"}, ""), principal)
		out = append(out, withForeignRepos(verbFx(c, "int-adopt-host-foreign-repo",
			"Adopting a locator that is a standalone git repo — not a worktree sharing this repository's object store — is refused: an attempt's workspace must resolve to trees this repo can see (FR-202, Article II).",
			"adversarial", []string{"FR-202"}, principal, "adopt",
			M{"host": "git-worktree", "locator": "fresh", "intent": i1},
			fail("E_HOST_UNREACHABLE")), "fresh"))
	}

	// ---- FR-105: closed intents refuse work (verb side) ----

	// int-adopt-closed-intent
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		c.add(eventStmt("intent", i1, 0, "jiv", "intent.close", 0), principal)
		out = append(out, verbFx(c, "int-adopt-closed-intent",
			"Adopting an intent closed by an intent.close event is refused (FR-105).",
			"adversarial", []string{"FR-105"}, principal, "adopt",
			M{"host": "git-worktree", "locator": "wt-b", "intent": i1},
			fail("E_INTENT_CLOSED")))
	}

	// int-adopt-fulfilled-intent
	{
		c := newChain()
		i1, _, _, _, _ := admittedChainInline(c)
		out = append(out, verbFx(c, "int-adopt-fulfilled-intent",
			"Adopting a fulfilled intent — one whose claim was admitted — is refused exactly like a closed one (FR-105).",
			"boundary", []string{"FR-105"}, principal, "adopt",
			M{"host": "git-worktree", "locator": "wt-b", "intent": i1},
			fail("E_INTENT_CLOSED")))
	}

	// int-claim-closed-intent
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i1, producerOn(producerA, "../wt-a"), verbWorkspaceTree), producerA)
		c.add(eventStmt("intent", i1, 0, "jiv", "intent.close", 0), principal)
		out = append(out, verbFx(c, "int-claim-closed-intent",
			"Claiming a closed intent's attempt is refused before the host is attached (FR-105).",
			"adversarial", []string{"FR-105"}, principal, "claim",
			M{"attempt": a1},
			fail("E_INTENT_CLOSED")))
	}

	// ---- FR-203: action evidence events (envelope side) ----

	// int-event-attempt-happy
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i1, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(eventStmt("attempt", a1, 0, "parser-runner", "tool.run", 0), producerA)
		out = append(out, envFx(c, "int-event-attempt-happy",
			"An allowlisted action-evidence event — tool, action, exit — on an attempt is accepted (FR-203).",
			"happy", []string{"FR-203"}, nil, ok(""), env))
	}

	// int-event-field-unknown
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i1, producer(producerA), baseTree), producerA)
		ev := eventStmt("attempt", a1, 1, "parser-runner", "tool.run", 0)
		ev["predicate"].(M)["session"] = "transcript-17"
		env, _ := c.stamp(ev, producerA)
		out = append(out, envFx(c, "int-event-field-unknown",
			"An event carrying a field outside the closed event schema is rejected with E_SCHEMA: capture beyond the allowlist needs a schema extension, and until one exists the closed set refuses it (FR-203, Article XII, G-8).",
			"adversarial", []string{"FR-203", "ART-XII"}, nil, fail("E_SCHEMA"), env))
	}

	// int-event-by-principal
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i1, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(eventStmt("attempt", a1, 0, "human-tool", "tool.run", 0), principal)
		out = append(out, envFx(c, "int-event-by-principal",
			"An action-evidence event on an attempt signed by the attempt's principal — not its producer — is accepted: the principal is in the event's signer set (FR-203, FR-206).",
			"boundary", []string{"FR-203", "FR-206"}, nil, ok(""), env))
	}

	// ---- FR-206: exactly one producer per attempt ----

	// int-producer-child-different-base
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		c.add(attemptStmt(i1, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(attemptStmt(i1, producer(producerB), candTreeB), producerB)
		out = append(out, envFx(c, "int-producer-child-different-base",
			"A second producer joins the work as a child attempt with its own immutable base — the legal route the single-producer rule leaves open (FR-206).",
			"boundary", []string{"FR-206"}, []string{"G-6"}, ok(""), env))
	}

	// int-producer-event-wrong-writer
	{
		c := newChain()
		i1 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i1, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(eventStmt("attempt", a1, 0, "tool-b", "tool.run", 0), producerB)
		out = append(out, envFx(c, "int-producer-event-wrong-writer",
			"An attempt event signed by a producer that is neither the attempt's producer nor its principal is rejected: exactly one producer writes to an attempt (FR-206, G-8).",
			"adversarial", []string{"FR-206"}, []string{"G-8"}, fail("E_BAD_SIGNATURE"), env))
	}

	return out
}
