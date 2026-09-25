package chapters

// why builds the why chapter's fixtures (T-50, FR-701..703): verb-level
// test vectors for the provenance walk. Each carries a caller identity and
// the verb input; the in-process verb checker (internal/verbs,
// conformance.RunAll) scaffolds a real repository, seeds the ledger prefix
// through the graph, and judges the answer's shape — record, redacted
// positions, reachability, warnings, audit entry.
func Why() []fixture {
	out := []fixture{}
	reqs := map[string][]string{
		"why-force-pushed": {"FR-701", "FR-703", "EC-8"},
		"why-no-trailer":   {"FR-702"},
		"why-redacted":     {"FR-703"},
		"why-sibling-lost": {"FR-507", "FR-701"},
	}

	// why-redacted: the sibling producer walks the admitted claim. Redaction
	// is per node (FR-703): the caller's own sibling claim is visible with
	// its outcome, while the target claim, its intent, the admission and the
	// receipts render as {id, redacted: true} — the chain keeps every id.
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		cl1 := c.add(claimStmt(i, a1, producer(producerA), baseTree, candTree, nil), producerA)
		a2 := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		cl2 := c.add(claimStmt(i, a2, producer(producerB), baseTree, candTreeB, []string{cl1}), producerB)
		rc := c.add(receiptStmt(cl1, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		c.add(admissionStmt(cl1, []string{rc}, true), principal)
		f := finish(c, "why-redacted",
			"A caller outside a node's trust set sees {id, redacted: true} for it while the sibling it produced stays visible and the chain keeps every id (FR-703, C-3).",
			nil,
			M{"ok": true, "record": "chain",
				"redacted":  []string{"claim", "intent", "admission", "receipts"},
				"fields":    M{"siblings.0.claim": cl2, "siblings.0.state": "lost"},
				"chain_min": 5, "audit": true},
			nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "why", "caller": producerB, "in": M{"target": cl1}}
		out = append(out, f)
	}

	// why-sibling-lost (FR-507): the admission recorded the sibling loss,
	// so the provenance walk explains the lost sibling from the record —
	// the reason superseded-by-admission — while per-node redaction still
	// applies (FR-703) and the caller's own sibling claim stays visible.
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		cl1 := c.add(claimStmt(i, a1, producer(producerA), baseTree, candTree, nil), producerA)
		a2 := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		cl2 := c.add(claimStmt(i, a2, producer(producerB), baseTree, candTreeB, []string{cl1}), producerB)
		rc := c.add(receiptStmt(cl1, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := admissionStmt(cl1, []string{rc}, true)
		ad["predicate"].(M)["lost"] = []M{{"claim": cl2, "reason": "superseded-by-admission"}}
		c.add(ad, principal)
		f := finish(c, "why-sibling-lost",
			"A lost sibling is explained from the admission's recorded loss — the reason superseded-by-admission appears in the answer — while per-node redaction still applies and the caller's own sibling claim stays visible (FR-507, FR-703).",
			nil,
			M{"ok": true, "record": "chain",
				"fields":    M{"siblings.0.claim": cl2, "siblings.0.state": "lost"},
				"contains":  []string{"superseded-by-admission"},
				"chain_min": 5, "audit": true},
			nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "why", "caller": producerB, "in": M{"target": cl1}}
		out = append(out, f)
	}

	// why-force-pushed: the admission names a produced commit that is not
	// reachable from the durable line; the ledger record stands and the
	// answer says so (FR-701, force-push edge case).
	{
		c, _, _, cl := baseChain()
		rc := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		c.add(admissionStmt(cl, []string{rc}, true), principal)
		f := finish(c, "why-force-pushed",
			"An admission whose produced commit is not reachable from the durable line is reported with commit_reachable_from_durable_line false and a warning; the ledger record stands.",
			nil,
			M{"ok": true, "record": "chain",
				"fields":    M{"claim.claim": cl, "admission.commit_reachable_from_durable_line": false},
				"contains":  []string{"not reachable from the durable line"},
				"chain_min": 4, "audit": true},
			nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "why", "caller": principal, "in": M{"target": cl}}
		out = append(out, f)
	}

	// why-no-trailer: a commit without a Jiv-Claim trailer yields record
	// "none"; provenance is not inferred from commit metadata (FR-702).
	{
		c, _, _, _ := baseChain()
		f := finish(c, "why-no-trailer",
			"A commit target without a Jiv-Claim trailer yields record \"none\"; jiv does not infer provenance from commit metadata (FR-702).",
			nil,
			M{"ok": true, "record": "none",
				"contains": []string{"no Jiv-Claim trailer"},
				"audit":    true},
			nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "why", "caller": principal, "in": M{"target": "$head"}}
		out = append(out, f)
	}

	for i := range out {
		out[i].Requirements = append([]string{}, reqs[out[i].Name]...)
	}
	return out
}
