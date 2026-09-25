package chapters

// identity builds the identity chapter's fixtures (WS3.3, EC-8, FR-701):
// the signer-revoked-after-admission edge case. The record shape is the
// audit action "token-revoke" naming the revoked principal+agent pair —
// ledger state, so the revocation list rides the ledger itself.

// tokenRevokeStmt is one token-revocation audit record: caller (who
// revoked), target, the pair in `identity`, the revocation time in `at`,
// the reason in `detail`.
func tokenRevokeStmt(principal, agentID, reason, at string) M {
	return statement("audit",
		[]M{{"name": "token", "digest": M{"sha256": sha256Hex("token:" + agentID)}}},
		M{
			"caller":   principal,
			"target":   "token:" + agentID,
			"nodes":    []any{},
			"at":       at,
			"result":   M{"kind": "sha256", "value": sha256Hex("token-revocation " + principal + " " + agentID)},
			"action":   "token-revoke",
			"identity": M{"principal": principal, "agent": agentID},
			"detail":   reason,
		})
}

// Identity builds the identity chapter's fixtures. Verb-level test
// vectors: the in-process verb checker (internal/verbs, conformance.RunAll)
// scaffolds a real repository, seeds the ledger prefix through the graph,
// and judges the answer.
func Identity() []fixture {
	out := []fixture{}
	reqs := map[string][]string{
		"identity-revoked-after-admission": {"EC-8", "FR-701"},
	}

	// identity-revoked-after-admission: the signing identity is revoked
	// after admission (EC-8). The admission stands and its signature stays
	// valid — historical records are never rewritten (Article V) — while
	// why names the revocation with the revocation time on the walked
	// chain (FR-701).
	{
		c, _, _, cl := baseChain()
		rc := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		c.add(admissionStmt(cl, []string{rc}, true), principal)
		c.add(tokenRevokeStmt(principal, producerA, "session ended", t5), principal)
		f := finish(c, "identity-revoked-after-admission",
			"The signing identity is revoked after admission (EC-8): the admission stands and its signature stays valid, while why names the revocation with its time.",
			nil,
			M{"ok": true, "record": "chain",
				"fields":    M{"signer_revoked.revoked_at": t5, "signer_revoked.agent_id": producerA},
				"contains":  []string{"signer revoked after admission"},
				"chain_min": 5, "audit": true},
			nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "why", "caller": principal, "in": M{"target": cl}}
		out = append(out, f)
	}

	for i := range out {
		out[i].Requirements = append([]string{}, reqs[out[i].Name]...)
	}
	return out
}
