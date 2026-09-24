package chapters

// The compare chapter documents the ledger states FR-704's compare verb
// reads (T-51, VC-5): sibling claims carrying rationale and receipts whose
// check ids, tier costs and states a comparison aligns. The runner's
// skeleton translates only genesis-intent fixtures today — compare flows
// need the ledger-seeding admin surface — so these fixtures are judged
// in-process (the graph suite validates every chain) and reported as
// excluded by the driver until that surface lands. The verb's behavior is
// pinned by internal/verbs/compare_test.go.

// receiptForCheck is receiptStmt with an explicit check id, tier cost and
// candidate digest, so one claim can carry receipts for several checks and
// siblings can carry distinct memo keys (the memo key is content-derived:
// sha256(check.id || check.version || canonical(inputs)), FR-402).
func receiptForCheck(claimID, verifier, checkID, version string, tier int, cand string, state, expires string) M {
	inputs := []M{{"name": "candidate", "digest": treeDigest(cand)}}
	memo := sha256Hex(checkID + version + string(canon(inputs)))
	return statement("receipt",
		[]M{{"name": "claim", "digest": idDigestSet(claimID)}},
		M{
			"verifier": M{"id": verifier, "kind": "ci"},
			"check":    M{"id": checkID, "version": version, "tier": tier, "inputs": inputs},
			"memo_key": memo,
			"policy":   M{"name": "default", "version": 0},
			"executions": []M{{
				"exec_id":  "exec-" + checkID,
				"started":  t3,
				"ended":    t3,
				"state":    state,
				"evidence": []M{{"kind": "sha256", "value": sha256Hex("log-" + checkID), "media_type": "text/plain"}},
			}},
			"final_state": state,
			"issued":      t3,
			"expires":     expires,
			"nonce":       sha256Hex("nonce-" + claimID + "-" + checkID)[:32],
		})
}

// compareReqs maps the compare fixtures to requirement ids beyond their own
// G-invariants (FR-704 the compare requirement, FR-803 budget steering,
// VC-5 the verb contract).
var compareReqs = map[string][]string{
	"compare-siblings": {"FR-704", "VC-5"},
	"compare-budget":   {"FR-704", "FR-803", "VC-5"},
}

// Compare builds the compare chapter's fixtures.
func Compare() []fixture {
	out := []fixture{}

	// compare-siblings: the US-4 comparison state — one intent, two
	// attempts from different producers, each claimed (the producer's own
	// rationale recorded per C-4) and each carried by a passing ci receipt
	// at the default policy's tier cost 2.
	{
		c := newChain()
		intentID := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		aAttempt := c.add(attemptStmt(intentID, producer(producerA), baseTree), producerA)
		aClaim := c.add(claimStmt(intentID, aAttempt, producer(producerA), baseTree, candTree, nil), producerA)
		c.add(receiptForCheck(aClaim, verifierCI, "ci", "1", 2, candTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		bAttempt := c.add(attemptStmt(intentID, producer(producerB), baseTree), producerB)
		bClaim := c.add(claimStmt(intentID, bAttempt, producer(producerB), baseTree, candTreeB, []string{aClaim}), producerB)
		env, _ := c.stamp(receiptForCheck(bClaim, verifierCI, "ci", "1", 2, candTreeB, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		out = append(out, finish(c, "compare-siblings",
			"Two sibling claims from different producers, one with a producer-supplied rationale, each attested by a passing ci receipt at tier cost 2: the ledger state jiv compare aligns side by side — changed paths and line-level entities from the tree diff, receipt states by check id, cost where reported, rationale labelled assertion (FR-704, VC-5).",
			[]string{"G-5"}, ok("pass"), env))
	}

	// compare-budget: one claim whose aligned check set spans four checks
	// with tier costs 2+2+2+3 — enough aligned receipts that compare's
	// per-claim output overflows a small caller budget and must truncate
	// with steering (FR-803).
	{
		c := newChain()
		intentID := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		attemptID := c.add(attemptStmt(intentID, producer(producerA), baseTree), producerA)
		claimID := c.add(claimStmt(intentID, attemptID, producer(producerA), baseTree, candTree, nil), producerA)
		for _, chk := range []M{{"id": "ci", "tier": 2}, {"id": "unit", "tier": 2}, {"id": "typecheck", "tier": 2}} {
			c.add(receiptForCheck(claimID, verifierCI, chk["id"].(string), "1", chk["tier"].(int), candTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		}
		env, _ := c.stamp(receiptForCheck(claimID, verifierCI, "integration", "1", 3, candTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		out = append(out, finish(c, "compare-budget",
			"One claim with receipts for four checks (tier costs 2, 2, 2, 3): a compare over this many aligned receipts is what a caller's --budget truncates with steering naming what was omitted (FR-704, FR-803, VC-5).",
			[]string{"G-2", "G-7"}, ok("pass"), env))
	}

	for i := range out {
		reqs := append([]string{}, out[i].Invariants...)
		reqs = append(reqs, compareReqs[out[i].Name]...)
		out[i].Requirements = reqs
	}
	return out
}
