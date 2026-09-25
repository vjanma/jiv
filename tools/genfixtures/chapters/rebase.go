package chapters

import "encoding/hex"

// The rebase chapter pins the ledger shape of FR-504's rebased admission
// (decided C-5). When the durable line has moved past a claim's base, admit
// records a superseding claim on the current base — predicate supersedes
// naming the stale claim — and re-verifies it: a check re-runs only when its
// memo-key inputs changed between the two bases (FR-402); an unchanged
// check's fresh receipt carries the same memo key and the memoized
// executions (D-22). Each fixture is one rebased admission's ledger.

// baseTreeB is the durable line's tree after the base moved.
var baseTreeB = "4444444444444444444444444444444444444444"

// parserDigest stands in for the content digest of the src/parser/** glob
// in both candidate trees: the rebase only changed files the declared
// inputs do not cover, so both claims' declared-input digests are equal.
var parserDigest = sha256Hex("parser-paths-unchanged")

// rebaseReceipt is a receipt for one check in the rebased-admission flow.
// A non-empty glob declares the check's path inputs (FR-402): one input
// item per glob, named by the glob, digesting the glob's content in the
// subject claim's candidate tree. An empty glob is the whole-candidate
// default, whose memo key changes whenever the candidate tree does.
func rebaseReceipt(claimID, cand, glob, checkID, version string, tier int, verifier, state, expires string) M {
	inputs := []M{}
	if glob == "" {
		inputs = append(inputs, M{"name": "candidate", "digest": treeDigest(cand)})
	} else {
		inputs = append(inputs, M{"name": glob, "digest": M{"kind": "sha256", "value": parserDigest}})
	}
	memo := sha256Hex(checkID + version + string(canon(inputs)))
	return statement("receipt",
		[]M{{"name": "claim", "digest": idDigestSet(claimID)}},
		M{
			"verifier":    M{"id": verifier, "kind": "ci"},
			"check":       M{"id": checkID, "version": version, "tier": tier, "inputs": inputs},
			"memo_key":    memo,
			"policy":      M{"name": "default", "version": 0},
			"executions":  []M{stdExec(state)},
			"final_state": state,
			"issued":      t3,
			"expires":     expires,
			"nonce":       sha256Hex("nonce-" + claimID + "-" + checkID)[:32],
		})
}

// rebaseSupersede produces the moved-base half of a rebase scenario: a
// second attempt on the moved base and its claim, superseding staleClaim.
func rebaseSupersede(c *chain, intentID, staleClaim string) string {
	a2 := c.add(attemptStmt(intentID, producer(producerB), baseTreeB), producerB)
	cs := claimStmt(intentID, a2, producer(producerB), baseTreeB, candTreeB, nil)
	cs["predicate"].(M)["supersedes"] = staleClaim
	return c.add(cs, producerB)
}

// policyNodeV1 is the edited policy: version 1 adds a strict tier above
// standard, so the edge case applies — admit evaluates at the highest tier
// the edited policy gives the changed rules.
func policyNodeV1() M {
	doc := policyDoc()
	doc["version"] = 1
	doc["tiers"] = []M{
		doc["tiers"].([]M)[0],
		{
			"name":                      "strict",
			"require_check":             []M{{"check": "ci", "tier_cost": 2}, {"check": "lint", "tier_cost": 1}},
			"require_distinct_verifier": M{"dimension": "identity"},
		},
	}
	return statement("policy",
		[]M{{"name": "policy", "digest": M{"sha256": hex.EncodeToString(sha256Of(canon(doc)))}}},
		M{"policy": doc, "created": t4})
}

// Rebase builds the rebased-admission fixtures (FR-504, decided C-5).
func Rebase() []fixture {
	expires := "2026-12-02T10:15:00Z"
	var out []fixture

	// rebase-unchanged-inputs: every check's declared inputs are unchanged
	// between the two bases — the admission cites fresh receipts whose memo
	// keys equal the stale claim's receipts' (D-22: memoized executions).
	{
		c, i, _, cl := baseChain()
		c.add(rebaseReceipt(cl, candTree, "src/parser/**", "ci", "1", 2, verifierCI, "pass", expires), verifierCI)
		c2 := rebaseSupersede(c, i, cl)
		r2 := c.add(rebaseReceipt(c2, candTreeB, "src/parser/**", "ci", "1", 2, verifierCI, "pass", expires), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		env, _ := c.stamp(admissionStmt(c2, []string{r2}, true), principal)
		f := finish(c, "rebase-unchanged-inputs",
			"A rebased admission whose check's declared inputs are unchanged between the bases cites a fresh receipt with the stale claim's memo key: memoized executions are reused, nothing re-ran (FR-504, FR-402, D-22).",
			[]string{"G-3", "G-4"}, ok(""), env)
		f.DurableTree = treeDigest(baseTreeB)
		out = append(out, f)
	}

	// rebase-partial-inputs: two checks — ci declares its inputs (unchanged,
	// memo reused), lint is whole-candidate (the candidate changed, memo
	// differs, re-run). The subset re-run is visible in the memo keys.
	{
		c, i, _, cl := baseChain()
		c.add(rebaseReceipt(cl, candTree, "src/parser/**", "ci", "1", 2, verifierCI, "pass", expires), verifierCI)
		c.add(rebaseReceipt(cl, candTree, "", "lint", "1", 1, "verifier:fixture/lint", "pass", expires), "verifier:fixture/lint")
		c2 := rebaseSupersede(c, i, cl)
		r2ci := c.add(rebaseReceipt(c2, candTreeB, "src/parser/**", "ci", "1", 2, verifierCI, "pass", expires), verifierCI)
		r2lint := c.add(rebaseReceipt(c2, candTreeB, "", "lint", "1", 1, "verifier:fixture/lint", "pass", expires), "verifier:fixture/lint")
		c.add(policyNodeStmt(), secOwner)
		env, _ := c.stamp(admissionStmt(c2, []string{r2ci, r2lint}, true), principal)
		f := finish(c, "rebase-partial-inputs",
			"A rebased admission re-runs only the checks whose memo-key inputs changed: the declared-input check's fresh receipt repeats the stale claim's memo key while the whole-candidate check's carries a new one (FR-504, FR-402, D-22).",
			[]string{"G-3", "G-4"}, ok(""), env)
		f.DurableTree = treeDigest(baseTreeB)
		out = append(out, f)
	}

	// rebase-policy-changed: the policy was edited between the bases — the
	// admission is recorded under the edited version at the highest tier
	// the edit's rules give (the spec's policy-edit edge case).
	{
		c, i, _, cl := baseChain()
		c.add(rebaseReceipt(cl, candTree, "src/parser/**", "ci", "1", 2, verifierCI, "pass", expires), verifierCI)
		c2 := rebaseSupersede(c, i, cl)
		c.add(policyNodeV1(), secOwner)
		r2 := c.add(rebaseReceipt(c2, candTreeB, "src/parser/**", "ci", "1", 2, verifierCI, "pass", expires), verifierCI)
		ad := admissionStmt(c2, []string{r2}, true)
		ad["predicate"].(M)["policy"] = M{"name": "default", "version": 1, "tier": "strict"}
		env, _ := c.stamp(ad, principal)
		f := finish(c, "rebase-policy-changed",
			"A rebased admission under an edited policy is recorded at the edited version's highest tier: the superseding claim is verified under policy v1 and admitted at tier strict (FR-504).",
			[]string{"G-3", "G-4"}, ok(""), env)
		f.DurableTree = treeDigest(baseTreeB)
		out = append(out, f)
	}

	// sibling-loss-recorded (FR-507): an admission between sibling claims
	// records each displaced sibling with the reason superseded-by-admission
	// — the loss is a record the provenance walk can cite, not only a
	// derived state — and the lost sibling's tree ref keeps its TTL (D-24).
	{
		c := newChain()
		i := c.add(intentStmt("two agents race one intent", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		cl1 := c.add(claimStmt(i, a1, producer(producerA), baseTree, candTree, nil), producerA)
		a2 := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		cl2 := c.add(claimStmt(i, a2, producer(producerB), baseTree, candTreeB, []string{cl1}), producerB)
		rc := c.add(receiptStmt(cl1, verifierCI, "pass", expires), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := admissionStmt(cl1, []string{rc}, true)
		ad["predicate"].(M)["lost"] = []M{{"claim": cl2, "reason": "superseded-by-admission"}}
		env, _ := c.stamp(ad, principal)
		out = append(out, finish(c, "sibling-loss-recorded",
			"An admission between sibling claims records each displaced sibling with the reason superseded-by-admission (FR-507): the loss is a record the provenance walk can cite, not only a derived state, and the lost sibling's tree ref keeps its TTL (D-24).",
			[]string{"G-4"}, ok(""), env))
	}

	for i := range out {
		reqs := append([]string{}, out[i].Invariants...)
		reqs = append(reqs, extraReqs[out[i].Name]...)
		out[i].Requirements = reqs
	}
	return out
}
