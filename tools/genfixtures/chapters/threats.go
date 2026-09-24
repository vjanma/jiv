package chapters

// The threat-model chapter (T-63, WS10.2): one adversarial fixture per
// threat-model row of docs/SPEC.html Part III, each asserting the row's
// fail-closed outcome at the ledger surface. Where a row's full defense
// ships separately (tier classification with WS2, keyed tenant digests with
// WS6.5, token scoping with WS3, why-redaction with WS1.1, signer
// revocation with WS3.3), the fixture pins the ledger-enforced slice that
// exists on main and the fixture description says which half is pending —
// the conformance suite records current verdicts honestly, never green
// over a missing defense.

// threats builds the threat-model chapter's fixtures. Every fixture names
// its TH row (plus the FR/NFR/SC ids it exercises) in extraReqs.
func threats() []fixture {
	var out []fixture

	// forge-receipt-claim (threat row 1)
	{
		c, _, _, cl := baseChain()
		s := receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z")
		s["predicate"].(M)["prev"] = c.head
		env := envelopeOver(canon(s), producerA)
		env["signatures"].([]M)[0]["keyid"] = verifierCI // claims the verifier's identity
		c.keys[verifierCI] = pubB64(verifierCI)          // the real verifier key is known; the signature cannot be by it
		out = append(out, finish(c, "forge-receipt-claim",
			"A receipt whose envelope claims the verifier's identity but whose signature was made with the producer's key is rejected; a producer cannot forge a passing receipt under an identity it does not hold (threat row 1, G-7).",
			[]string{"G-7"}, fail("E_BAD_SIGNATURE"), env))
	}
	// tampered-policy-signer (threat row 2)
	{
		c := newChain()
		s := policyNodeStmt() // signed_by names the security owner
		env, _ := c.stamp(s, producerA)
		out = append(out, finish(c, "tampered-policy-signer",
			"A policy node whose document is signed by an identity other than its declared signed_by is rejected; a producer cannot mint the policy that would classify its own test-path edits into a lenient tier (threat row 2's policy-integrity precondition; tier classification itself is admit-verb policy behavior).",
			[]string{"G-7"}, fail("E_BAD_SIGNATURE"), env))
	}
	// replayed-receipt (threat row 4)
	{
		c, _, _, cl := baseChain()
		c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		env, _ := c.stamp(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		out = append(out, finish(c, "replayed-receipt",
			"The same receipt envelope replayed against the ledger is rejected; receipts are content-addressed and carry an anti-replay nonce, so replay is a duplicate, not evidence (threat row 4, FR-403).",
			[]string{"G-2"}, fail("E_DUPLICATE_NODE"), env))
	}
	// tamper-history-splice (threat row 5)
	{
		c, _, _, cl := baseChain()
		c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		s := receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z")
		s["predicate"].(M)["prev"] = cl // splice after verified history, not the head
		env := envelopeOver(canon(s), verifierCI)
		c.keys[verifierCI] = pubB64(verifierCI)
		out = append(out, finish(c, "tamper-history-splice",
			"A node whose prev names an interior node of verified history rather than the ledger head is rejected; splicing a re-signed node into the chain breaks head continuity and is detected (threat row 5, NFR-03).",
			[]string{"G-7"}, fail("E_CHAIN_BROKEN"), env))
	}
	// evidence-secret-field (threat row 6)
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s := eventStmt("attempt", a, 0, "Edit", "write", 0)
		s["predicate"].(M)["stdout"] = "Authorization: Bearer sk-live-fixture-secret"
		env, _ := c.stamp(s, producerA)
		out = append(out, finish(c, "evidence-secret-field",
			"An event carrying a captured tool-output field (stdout) is rejected; the Article XII allowlist is exhaustive, so arguments, stdin, stdout and environment can never carry captured secrets into the ledger (threat row 6).",
			[]string{"G-8"}, fail("E_SCHEMA"), env))
	}
	// evidence-inline-bytes (threat row 7)
	{
		c, _, _, cl := baseChain()
		s := receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z")
		s["predicate"].(M)["executions"].([]M)[0]["evidence"] = []any{"bG9nIGxpbmVzIHdpdGggc2VjcmV0cw=="}
		env, _ := c.stamp(s, verifierCI)
		out = append(out, finish(c, "evidence-inline-bytes",
			"A receipt whose evidence is inline bytes rather than a digest reference is rejected; evidence lives outside the ledger under tenant-scoped keyed digests (NFR-05) and only tree digests are public-in-git (threat row 7; the keyed-digest scheme itself lands with WS6.5/T-35).",
			[]string{"G-2"}, fail("E_SCHEMA"), env))
	}
	// bypass-unattested-admission (threat row 8, detection side)
	{
		c, _, _, cl := baseChain()
		c.add(policyNodeStmt(), secOwner)
		ghost := "sha256:" + sha256Hex("no such receipt")
		env, _ := c.stamp(admissionStmt(cl, []string{ghost}, true), principal)
		out = append(out, finish(c, "bypass-unattested-admission",
			"An admission fabricated after a bypass merge has no verification to cite; naming receipts that do not exist is rejected, so every admission carries policy-satisfying evidence (threat row 8's detection side, SC-05's ledger anchor; token scoping and branch protection are the WS3/WS8 halves).",
			[]string{"G-3"}, fail("E_MISSING_EDGE"), env))
	}
	// audit-poisoned-writer (threat row 9)
	{
		c, i, _, cl := baseChain()
		s := auditStmt("src/parser/reader.py:1", []string{cl, i})
		s["predicate"].(M)["prev"] = c.head
		env := envelopeOver(canon(s), "user:stranger@example.com")
		delete(c.keys, "user:stranger@example.com") // the stranger's key is not known to the ledger
		out = append(out, finish(c, "audit-poisoned-writer",
			"An audit entry for a why query signed by a key the ledger does not know is rejected; the audit trail cannot be poisoned by an untrusted writer (threat row 9's audit-integrity slice, FR-703; per-node redaction of unauthorized traversal lands with WS1.1).",
			[]string{"G-8"}, fail("E_UNKNOWN_SIGNER"), env))
	}
	// lease-squatter-blocks (threat row 10)
	{
		c := newChain()
		i1 := c.add(intentStmt("schema migration", []string{"schema.json"}, ""), principal)
		c.add(leaseStmt(i1, "schema.json"), principal) // the stuck holder's active lease
		i2 := c.add(intentStmt("contending work", []string{"schema.json"}, ""), principal)
		env, _ := c.stamp(leaseStmt(i2, "schema.json"), principal)
		out = append(out, finish(c, "lease-squatter-blocks",
			"A second lease on a lease-protected path while a squatter's lease is active is rejected with E_LEASE_HELD naming holder and expiry; contention fails closed instead of silently displacing the holder (threat row 10, FR-103).",
			[]string{"G-7"}, fail("E_LEASE_HELD"), env))
	}
	return out
}
