package chapters

// The claims + verification chapter (spec chapters `requirements`
// FR-3xx and FR-4xx): claim construction and authorship, content-store
// refs and TTLs, receipt record rules, memo keys and D-22 reuse, the
// retry and stop rules, expiry display, and the surfaces that do not
// exist yet (FR-407's second-opinion engine, FR-409's regeneration
// flow — recordable at the ledger layer, declared on their rows).
//
// Envelope fixtures are judged by the graph checker; verb fixtures
// (type "verb") by the in-process verb checker, which scaffolds a real
// repository, seeds the ledger prefix through the graph, and invokes
// the verb through the action registry. The verb fixtures' world is
// real: attempts name the scaffold commit's actual tree digest (the
// AC-7 self-test in claims_test.go pins that convention against real
// git), the clock is pinned through JIV_NOW, policies are signed
// through the keystore, and check scripts run for real.

// Fixture classes for the chapter. Envelope fixtures carry one of the
// three classes; verb fixtures carry type "verb" (the why chapter's
// convention — judged in-process by the verb checker).
const (
	typeHappy       = "happy"
	typeBoundary    = "boundary"
	typeAdversarial = "adversarial"
	typeVerb        = "verb"
)

// The scaffold's base file set: the claim verb fixtures materialize
// exactly these bytes as the scaffold commit, so the attempt's base tree
// digest is gitTreeDigest(scaffoldFileSet()) by construction. The AC-7
// self-test in claims_test.go recomputes it through real git.
const scaffoldReadme = "fixture workspace\n"

func scaffoldFileSet() M {
	return M{"README.md": scaffoldReadme}
}

// scaffoldTreeValue is the scaffold commit's tree digest — the base the
// claim verb fixtures' attempts record, because the claim verb diffs the
// attempt's recorded base against the worktree snapshot it takes.
func scaffoldTreeValue() string {
	return gitTreeDigest(scaffoldFileSet())["value"].(string)
}

// rationales — the C-4 labelled sources. The blob is the evidence
// digest: sha256 of the verbatim text (what WriteEvidence records).
func ratProducer(text string) M {
	return M{"kind": "assertion", "source": "producer-supplied", "blob": M{"kind": "sha256", "value": sha256Hex(text)}}
}
func ratAdapter(text string) M {
	return M{"kind": "assertion", "source": "adapter-extracted", "blob": M{"kind": "sha256", "value": sha256Hex(text)}}
}

// claimRationale sets the claim's labelled rationale block.
func claimRationale(s M, r []M) M { s["predicate"].(M)["rationale"] = r; return s }

// claimAuthorship sets the claim's per-path authorship classes.
func claimAuthorship(s M, a []M) M { s["predicate"].(M)["authorship"] = a; return s }

// claimReproduce sets the claim's reproduction recipe (FR-409).
func claimReproduce(s M, r M) M { s["predicate"].(M)["reproduce"] = r; return s }

// claimSupersedes sets the claim's supersedes edge.
func claimSupersedes(s M, id string) M { s["predicate"].(M)["supersedes"] = id; return s }

// producerHost is producer with an explicit host adapter — the attempt
// fixtures attach through the adapter the envelope names.
func producerHost(agent, kind, locator string) M {
	p := producer(agent)
	p["host"] = M{"kind": kind, "locator": locator}
	return p
}

// cloneM is a shallow copy of a statement predicate map, so a chapter
// fixture can extend a shared builder's predicate without mutating the
// builder's own map.
func cloneM(m M) M {
	out := M{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// engineMemoInputs is the exact input list the verify engine computes
// for the required check ci when no check script is installed: the
// subject claim's whole candidate tree plus the missing script's digest
// (the engine's version for it is "missing"). Seeded receipts reuse
// these inputs so their memo keys match the engine's computation at run
// time.
func engineMemoInputs(cand string) []M {
	return []M{
		{"name": "candidate", "digest": treeDigest(cand)},
		{"name": "check-script", "digest": M{"kind": "sha256", "value": sha256Hex("missing:ci")}},
	}
}

func engineMemoKey(cand string) string {
	return sha256Hex("ci" + "missing" + string(canon(engineMemoInputs(cand))))
}

// stdCheck is the receipt's check block for the engine-computed memo.
func stdCheck(inputs []M) M {
	return M{"id": "ci", "version": "missing", "tier": 2, "inputs": inputs}
}

// clReceipt builds a receipt attesting claimID with full control over
// the record: verifier block, check inputs, memo key, executions, final
// state, expiry, and optional extra fields (model families). The nonce
// varies by salt so sibling receipts in one chain never collide into a
// duplicate node. drop removes otherwise-required fields for the
// adversarial shapes.
func clReceipt(claimID string, verifier M, check M, memo string, execs []M, final, expires string, extra M, salt string, drop ...string) M {
	if memo == "" {
		memo = sha256Hex("ci" + "missing" + string(canon(check["inputs"].([]M))))
	}
	p := M{
		"verifier":    verifier,
		"check":       check,
		"memo_key":    memo,
		"policy":      M{"name": "default", "version": 0},
		"executions":  execs,
		"final_state": final,
		"issued":      t3,
		"expires":     expires,
		"nonce":       sha256Hex("nonce-claims-" + claimID + "-" + salt)[:32],
	}
	for k, v := range extra {
		p[k] = v
	}
	s := statement("receipt", []M{{"name": "claim", "digest": idDigestSet(claimID)}}, p)
	for _, k := range drop {
		delete(p, k)
	}
	return s
}

// verifierCI is the receipt verifier block the fixtures use: the fixture
// CI identity, kind ci. Model families (FR-407's recordable slice) ride
// in the extra map when a fixture needs them.
func clVerifier(id string) M {
	return M{"id": id, "kind": "ci"}
}

// verifierLint is the second verifier identity the multi-check coverage
// fixture signs as — a distinct verifier per distinct required check.
const verifierLint = "verifier:fixture/lint"

// clPolicy renders a claims-chapter policy document (policy-v0): the
// required name/version/signed_by/tiers plus optional rule snippets.
func clPolicy(tierChecks string, rules string) string {
	doc := `name: claims-chapter
version: 3
signed_by: role:security-owner
tiers:
  - name: standard
    require_check: ` + tierChecks + `
`
	if rules != "" {
		doc += rules
	}
	return doc
}

// twoChecks is the require_check list for the ci/lint scenarios.
const twoChecks = "[{ check: ci, tier_cost: 2 }, { check: lint, tier_cost: 3 }]"

// oneCheck is the require_check list for the single-check scenarios.
const oneCheck = "[{ check: ci, tier_cost: 2 }]"

// verifyChain is baseChain for the verify verb fixtures: the claim's
// candidate tree is the scaffold's real tree, because the verify engine
// exports the candidate from the content store before running any check —
// a synthetic tree digest cannot export, and the check would land
// infrastructure-error instead of the outcome under test. Returns the
// chain, the intent id, and the claim id plus the candidate value (the
// seeded receipts' memo inputs must use the same tree).
func verifyChain() (c *chain, intentID, claimID, cand string) {
	cand = scaffoldTreeValue()
	c = newChain()
	intentID = c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
	a := c.add(attemptStmt(intentID, producer(producerA), baseTree), producerA)
	claimID = c.add(claimStmt(intentID, a, producer(producerA), baseTree, cand, nil), producerA)
	return
}

// Claims builds the claims + verification chapter's fixtures.
func Claims() []fixture {
	out := []fixture{}
	add := func(class, name, desc string, inv []string, expect M, c *chain, input M, extra ...string) {
		f := finish(c, name, desc, inv, expect, input)
		f.Requirements = append(append([]string{}, inv...), extra...)
		out = append(out, typed(class, f))
	}
	verb := func(name, desc string, reqs []string, expect M, c *chain, inv M) {
		f := finish(c, name, desc, nil, expect, nil)
		f.Requirements = reqs
		f.Type = typeVerb
		inv["now"] = now
		f.Invocation = inv
		out = append(out, f)
	}

	// ---- FR-301: the claim statement, from the adopted attempt's tree,
	// rationale labelled by source ----

	// cl-claim-full-block
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		claimRationale(s, []M{ratProducer("Implemented the streaming reader per the intent."), ratAdapter("The parser now streams; tests pass.")})
		claimAuthorship(s, []M{{"path": "src/parser/reader.py", "hunks": []M{{"range": []int{1, 3}, "class": "unknown"}}}})
		claimReproduce(s, M{"prompt": M{"kind": "sha256", "value": sha256Hex("make the CSV parser streaming")}, "toolchain": M{"kind": "sha256", "value": sha256Hex("go1.25")}, "seed": "0"})
		env, _ := c.stamp(s, producerA)
		add(typeHappy, "cl-claim-full-block",
			"A claim carrying the complete producer block is accepted: rationale from both sources each labelled (producer-supplied, adapter-extracted), per-path authorship classes, and a reproduction recipe (FR-301, C-4).",
			[]string{"G-1"}, ok(""), c, env, "FR-301", "FR-303", "FR-304")
	}
	// cl-claim-rationale-adapter-source
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		claimRationale(s, []M{ratAdapter("The parser now streams; tests pass.")})
		env, _ := c.stamp(s, producerA)
		add(typeBoundary, "cl-claim-rationale-adapter-source",
			"A claim whose only rationale entry is adapter-extracted is accepted: the label is a legal source, and the verb records it whenever the host adapter supplies a final assistant message (FR-301, C-4).",
			[]string{"G-1"}, ok(""), c, env, "FR-301")
	}
	// cl-claim-rationale-source-closed
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		r := ratProducer("x")
		r["source"] = "jiv-composed"
		claimRationale(s, []M{r})
		env, _ := c.stamp(s, producerA)
		add(typeAdversarial, "cl-claim-rationale-source-closed",
			"A rationale entry whose source is not one of the two provenance labels is rejected: a summary jiv composed itself cannot enter the record (FR-301, C-4; closed fields, G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "FR-301")
	}
	// cl-claim-rationale-kind-closed
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		r := ratProducer("x")
		r["kind"] = "summary"
		claimRationale(s, []M{r})
		env, _ := c.stamp(s, producerA)
		add(typeAdversarial, "cl-claim-rationale-kind-closed",
			"A rationale entry whose kind is not assertion is rejected: the rationale block is closed (FR-301; G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "FR-301")
	}

	// ---- FR-305: the empty claim ----

	// cl-claim-base-candidate-differ-kind
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		cand := M{"kind": "git-tree-sha256", "value": sha256Hex("differ-kind-candidate")} // a different kind carrying its own width of value
		s := claimStmt(i, a, producer(producerA), baseTree, "", nil)
		s["subject"] = []M{{"name": "candidate", "digest": M{"git-tree-sha256": cand["value"]}}}
		s["predicate"].(M)["base"] = M{"tree": treeDigest(baseTree)}
		env, _ := c.stamp(s, producerA)
		add(typeBoundary, "cl-claim-base-candidate-differ-kind",
			"A base and candidate recorded under different digest kinds are not an empty claim: emptiness compares the digest pair, and digest kinds are part of identity, so unlike kinds never compare equal (FR-305; Article VIII).",
			[]string{"G-8"}, ok(""), c, env, "FR-305")
	}

	// ---- FR-306: supersedes, siblings, immutability ----

	// cl-claim-immutable-replay
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		env, _ := c.addEnv(claimStmt(i, a, producer(producerA), baseTree, candTree, nil), producerA)
		add(typeAdversarial, "cl-claim-immutable-replay",
			"Re-appending a recorded claim envelope is rejected: the replayed node's prev no longer names the ledger head, so chain continuity refuses the replay — the ledger stays append-only and un-replayable (FR-306; Article I, G-7).",
			[]string{"G-7"}, fail("E_CHAIN_BROKEN"), c, env, "FR-306", "ART-I")
	}
	// cl-claim-supersedes-cross-attempt
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		cl1 := c.add(claimStmt(i, a1, producer(producerA), baseTree, candTree, nil), producerA)
		a2 := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		s := claimStmt(i, a2, producer(producerB), baseTree, candTreeB, []string{cl1})
		claimSupersedes(s, cl1)
		env, _ := c.stamp(s, producerB)
		add(typeBoundary, "cl-claim-supersedes-cross-attempt",
			"A superseding claim from a second attempt on the same intent is accepted: supersedes resolves to the recorded claim while the first stays a sibling (FR-306, G-5).",
			[]string{"G-5", "G-6"}, ok(""), c, env, "FR-306")
	}

	// ---- FR-403: the receipt record ----

	fullReceipt := func(name, desc, class string, execs []M, final string, extra M) {
		c, _, _, cl := baseChain()
		s := clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), execs, final, "2026-12-02T10:15:00Z", extra, "full")
		env, _ := c.stamp(s, verifierCI)
		add(class, name, desc, []string{"G-2"}, ok(""), c, env, "FR-403", "FR-401")
	}
	fullReceipt("cl-receipt-full-record",
		"A receipt carrying the full record is accepted: verifier identity and kind, check id/version/tier and content inputs, the memo key over those inputs, the policy that required the check, ordered executions with evidence digests, the final state, issue and expiry, and a nonce (FR-403).",
		typeHappy, []M{stdExec("pass")}, "pass", nil)
	fullReceipt("cl-receipt-state-missing-evidence",
		"A receipt whose final state is missing-evidence is accepted: inconclusive outcomes are recorded, never dropped (FR-403's state set).",
		typeBoundary, []M{stdExec("missing-evidence")}, "missing-evidence", nil)
	fullReceipt("cl-receipt-state-policy-denial",
		"A receipt whose final state is policy-denial is accepted: the state set is closed and each outcome is recordable (FR-403).",
		typeBoundary, []M{stdExec("policy-denial")}, "policy-denial", nil)
	fullReceipt("cl-receipt-state-cancelled",
		"A receipt whose final state is cancelled is accepted: cancellation is an outcome, not an error (FR-403).",
		typeBoundary, []M{stdExec("cancelled")}, "cancelled", nil)
	fullReceipt("cl-receipt-state-infrastructure-error",
		"A receipt whose final state is infrastructure-error is accepted: the runner's own failure is part of the verification record (FR-403).",
		typeBoundary, []M{stdExec("infrastructure-error")}, "infrastructure-error", nil)
	fullReceipt("cl-receipt-state-check-failure",
		"A receipt whose final state is check-failure is accepted: the permanent verdict is recordable — refusing to record a failure would erase what the stop rule needs (FR-403; the stop is FR-406).",
		typeBoundary, []M{stdExec("check-failure")}, "check-failure", nil)
	// cl-receipt-missing-nonce
	{
		c, _, _, cl := baseChain()
		s := clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "nonceless", "nonce")
		env, _ := c.stamp(s, verifierCI)
		add(typeAdversarial, "cl-receipt-missing-nonce",
			"A receipt without a nonce is rejected: the nonce makes receipts unforgeable by replay within a chain (FR-403; closed required fields, G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "FR-403")
	}

	// ---- FR-402: memo keys and D-22 ----

	// cl-receipt-memo-key-mismatch
	{
		c, _, _, cl := baseChain()
		s := clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), sha256Hex("forged-memo-key"), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "mismatch")
		env, _ := c.stamp(s, verifierCI)
		add(typeAdversarial, "cl-receipt-memo-key-mismatch",
			"A receipt whose memo_key does not match sha256(check.id || check.version || canonical(inputs)) is rejected: memo keys are computed, not claimed, so a receipt cannot lie about what it would be reused for (FR-402; G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "FR-402")
	}
	// cl-receipt-memo-shared-claims
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		cl1 := c.add(claimStmt(i, a1, producer(producerA), baseTree, candTree, nil), producerA)
		a2 := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		cl2 := c.add(claimStmt(i, a2, producer(producerB), baseTree, candTree, nil), producerB)
		c.add(clReceipt(cl1, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "shared-a"), verifierCI)
		s := clReceipt(cl2, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "shared-b")
		env, _ := c.stamp(s, verifierCI)
		add(typeBoundary, "cl-receipt-memo-shared-claims",
			"Two receipts carrying the same memo key while attesting different claims are both accepted: the memo key covers the check's content inputs, so equal inputs share a key across claims — the mechanism D-22's fresh-receipt rule reuses (FR-402).",
			[]string{"G-2"}, ok(""), c, env, "FR-402")
	}

	// ---- FR-404: no identity verifies its own claim ----

	// cl-receipt-self-verify
	{
		c, _, _, cl := baseChain() // producerA's claim
		s := clReceipt(cl, clVerifier(producerA), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "self")
		env, _ := c.stamp(s, producerA)
		add(typeAdversarial, "cl-receipt-self-verify",
			"A receipt whose verifier identity equals the claim's producer is rejected: no identity verifies its own work (FR-404, Article IV) — the ledger-layer guard.",
			[]string{"G-2"}, fail("E_SELF_VERIFY"), c, env, "FR-404", "ART-IV")
	}
	// cl-receipt-self-verify-other-claim
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		cl1 := c.add(claimStmt(i, a1, producer(producerA), baseTree, candTree, nil), producerA)
		a2 := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		cl2 := c.add(claimStmt(i, a2, producer(producerB), baseTree, candTreeB, nil), producerB)
		_ = cl1
		s := clReceipt(cl2, clVerifier(producerA), stdCheck(engineMemoInputs(candTreeB)), engineMemoKey(candTreeB), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "other")
		env, _ := c.stamp(s, producerA)
		add(typeBoundary, "cl-receipt-self-verify-other-claim",
			"A verifier that produced a sibling claim may verify this one: Article IV binds per claim — producer of a sibling is not producer of this claim (FR-404).",
			[]string{"G-2"}, ok(""), c, env, "FR-404", "ART-IV")
	}

	// ---- FR-406: per-check coverage at the ledger layer ----

	// cl-receipt-multi-check-coverage
	{
		c, _, _, cl := baseChain()
		inputs := engineMemoInputs(candTree)
		lintInputs := []M{{"name": "candidate", "digest": treeDigest(candTree)}, {"name": "check-script", "digest": M{"kind": "sha256", "value": sha256Hex("missing:lint")}}}
		c.add(clReceipt(cl, clVerifier(verifierCI), stdCheck(inputs), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "multi-ci"), verifierCI)
		s := clReceipt(cl, clVerifier(verifierLint), M{"id": "lint", "version": "missing", "tier": 3, "inputs": lintInputs}, sha256Hex("lint"+"missing"+string(canon(lintInputs))), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "multi-lint")
		env, _ := c.stamp(s, verifierLint)
		add(typeBoundary, "cl-receipt-multi-check-coverage",
			"One claim carries receipts for two distinct required checks, each keyed and executed by its own verifier: multi-check coverage is a recordable state — the stop rule (FR-406) consumes exactly this per-check trail.",
			[]string{"G-2"}, ok(""), c, env, "FR-406")
	}

	// ---- FR-407: the second-opinion record (engine: T-33) ----

	// cl-receipt-second-opinion-families / cl-receipt-second-opinion-same-family
	{
		c, _, _, cl := baseChain()
		s := clReceipt(cl, M{"id": verifierCI, "kind": "ci", "model_family": "verifier-family-v"}, stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z",
			M{"producer_model_family": "fixture-family-a"}, "families")
		env, _ := c.stamp(s, verifierCI)
		add(typeHappy, "cl-receipt-second-opinion-families",
			"A receipt carrying the verifier's model family and the producer's declared family is accepted with the families differing: the second-opinion record is content jiv keeps from the first verifier that can supply one (FR-407; the enforcement engine lands with T-33).",
			[]string{"G-2"}, ok(""), c, env, "FR-407")
	}
	{
		c, _, _, cl := baseChain()
		s := clReceipt(cl, M{"id": verifierCI, "kind": "ci", "model_family": "fixture-family-a"}, stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z",
			M{"producer_model_family": "fixture-family-a"}, "same-family")
		env, _ := c.stamp(s, verifierCI)
		add(typeBoundary, "cl-receipt-second-opinion-same-family",
			"A receipt whose verifier family equals the producer's is accepted at the ledger layer: recording never enforces — distinct-family enforcement is the second-opinion engine's rule (FR-407).",
			[]string{"G-2"}, ok(""), c, env, "FR-407")
	}

	// ---- FR-405: the retry trail ----

	// cl-receipt-retry-executions
	{
		c, _, _, cl := baseChain()
		execs := []M{stdExec("timeout"), stdExec("timeout"), stdExec("check-failure")}
		s := clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), execs, "check-failure", "2026-12-02T10:15:00Z", nil, "retry-trail")
		env, _ := c.stamp(s, verifierCI)
		add(typeBoundary, "cl-receipt-retry-executions",
			"A receipt whose executions record two timeouts followed by a check-failure is accepted: the retry trail is part of the record — transient outcomes retried, the permanent one last (FR-405).",
			[]string{"G-2"}, ok(""), c, env, "FR-405")
	}
	// cl-receipt-execution-state-closed
	{
		c, _, _, cl := baseChain()
		e := stdExec("timeout")
		e["state"] = "crashed"
		s := clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{e}, "timeout", "2026-12-02T10:15:00Z", nil, "crashed")
		env, _ := c.stamp(s, verifierCI)
		add(typeAdversarial, "cl-receipt-execution-state-closed",
			"An execution whose state is outside the closed outcome set is rejected: the record cannot name states the engine never returns (FR-405's state set; G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "FR-405")
	}

	// ---- FR-408: expiry is display, not deletion ----

	// cl-receipt-unexpired-status
	{
		c, _, _, cl := baseChain()
		s := clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-09-03T12:00:01Z", nil, "unexpired")
		env, _ := c.stamp(s, verifierCI)
		add(typeHappy, "cl-receipt-unexpired-status",
			"A receipt expiring one second after the pinned clock reads status pass: the expiry overlay begins at expiry, never before (FR-408).",
			[]string{"G-2"}, ok("pass"), c, env, "FR-408")
	}
	// cl-receipt-expired-at-boundary
	{
		c, _, _, cl := baseChain()
		s := clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("pass")}, "pass", "2026-09-03T11:59:59Z", nil, "expired")
		env, _ := c.stamp(s, verifierCI)
		add(typeBoundary, "cl-receipt-expired-at-boundary",
			"A receipt past its expiry is retained and reads status \"pass; evidence expired\": expiry is an overlay on the display, never a deletion from the ledger (FR-408).",
			[]string{"G-2"}, ok("pass; evidence expired"), c, env, "FR-408")
	}
	// cl-receipt-expired-failure-state
	{
		c, _, _, cl := baseChain()
		s := clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(candTree)), engineMemoKey(candTree), []M{stdExec("check-failure")}, "check-failure", "2026-09-03T11:59:59Z", nil, "expired-fail")
		env, _ := c.stamp(s, verifierCI)
		add(typeBoundary, "cl-receipt-expired-failure-state",
			"An expired receipt whose final state is check-failure reads \"check-failure; evidence expired\": the overlay never masks the verdict it annotates (FR-408).",
			[]string{"G-2"}, ok("check-failure; evidence expired"), c, env, "FR-408")
	}

	// ---- FR-409: the reproduction recipe and the regeneration rule (flow: T-62) ----

	// cl-claim-reproduce-recipe
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		claimReproduce(s, M{"prompt": M{"kind": "sha256", "value": sha256Hex("make the CSV parser streaming")}, "toolchain": M{"kind": "sha256", "value": sha256Hex("go1.25")}, "seed": "0"})
		env, _ := c.stamp(s, producerA)
		add(typeHappy, "cl-claim-reproduce-recipe",
			"A claim carrying a reproduction recipe (prompt, toolchain, seed) is accepted: the recipe is recorded content — the regeneration flow that replays it lands with T-62 (FR-409).",
			[]string{"G-1"}, ok(""), c, env, "FR-409", "FR-301")
	}
	// cl-regen-both-candidates-shared-check
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		aA := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		aB := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		recipe := M{"prompt": M{"kind": "sha256", "value": sha256Hex("make the CSV parser streaming")}, "toolchain": M{"kind": "sha256", "value": sha256Hex("go1.25")}, "seed": "0"}
		sA := claimStmt(i, aA, producer(producerA), baseTree, candTree, nil)
		claimReproduce(sA, recipe)
		clA := c.add(sA, producerA)
		sB := claimStmt(i, aB, producer(producerB), baseTree, candTree, nil)
		claimReproduce(sB, recipe)
		clB := c.add(sB, producerB)
		c.add(receiptStmt(clA, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		envB, _ := c.stamp(receiptStmt(clB, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		add(typeBoundary, "cl-regen-both-candidates-shared-check",
			"Two independent re-attempts at the same intent — the regeneration shape — record both candidates, and the regenerated candidate's receipt passes the same shared check the first passed: both candidates agree under the shared check set, the recordable precondition of the pass-only-if-both rule (the orchestration flow lands with T-62) (FR-409, G-5).",
			[]string{"G-5"}, ok(""), c, envB, "FR-409")
	}
	// cl-policy-regen-unknown-rule
	{
		c, _, _, _ := baseChain()
		p := policyNodeStmt()
		pred := p["predicate"].(M)
		policy := cloneM(pred["policy"].(M))
		policy["require_regeneration"] = M{"checks": []string{"ci", "lint"}}
		pred["policy"] = policy
		env, _ := c.stamp(p, secOwner)
		add(typeAdversarial, "cl-policy-regen-unknown-rule",
			"A policy node carrying a require_regeneration rule is rejected: the policy document's rule set is closed (name, version, signed_by, tiers, lease, retry, expiry, deny) — the regeneration rule needs a schema extension that lands with the T-62 flow (FR-409, rule 9; true positive, G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "FR-409")
	}

	// ---- verb fixtures: the claim verb against a real repository ----

	// The prepare block every worktree fixture shares: repo-local git
	// identity (the stamp commit needs an author), then the linked
	// worktree the attempt's locator names.
	prepareWorktree := []string{
		"git config user.email t@example.com",
		"git config user.name t",
		"git worktree add --detach wt HEAD",
	}
	scaffoldBase := scaffoldTreeValue()

	// cl-claim-recorded-tree-only
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "git-worktree", "wt"), scaffoldBase), producerA)
		prepare := append(prepareWorktree, "mkdir -p wt/src/parser", "printf 'streaming read\\n' > wt/src/parser/reader.py")
		verb("cl-claim-recorded-tree-only",
			"The claim verb turns an adopted attempt's changed worktree into a recorded claim: the tree_ref content-store ref is written, the TTL is the policy's claim_tree_ttl from the pinned clock, changed paths are the worktree diff, and with no host events the coverage is tree-only and authorship resolves to unknown — never guessed (FR-301, FR-303, FR-304).",
			[]string{"FR-301", "FR-303", "FR-304", "FR-204"},
			M{"ok": true, "fields": M{
				"state":                   "recorded",
				"coverage":                "tree-only",
				"authorship":              "unknown (tree-only)",
				"changed_paths.0":         "src/parser/reader.py",
				"siblings_empty_because":  "no other attempt has claimed against this intent",
				"rationale_empty_because": "no --rationale given and the host captured no final assistant message (C-4)",
				"expires":                 "2026-10-03T12:00:00Z",
			}, "contains": []string{"\"tree_ref\":\"refs/jiv/claims/"}},
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a}, "prepare": prepare})
	}
	// cl-claim-rationale-both-sources-verb
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "claude-code", "wt"), scaffoldBase), producerA)
		prepare := append(prepareWorktree,
			"mkdir -p wt/src/parser wt/.jiv/capture",
			"printf 'streaming read\\n' > wt/src/parser/reader.py",
			"printf '%s\\n' '{\"type\":\"assistant-message\",\"source\":\"adapter-extracted\",\"at\":\"2026-09-03T11:58:00Z\",\"text\":\"The parser now streams; tests pass.\"}' > wt/.jiv/capture/rationale.ndjson")
		verb("cl-claim-rationale-both-sources-verb",
			"A claim through the claude-code adapter with an explicit --rationale records both C-4 sources, each labelled: the producer's own text as producer-supplied and the session's final assistant message as adapter-extracted, byte for byte (FR-301, C-4).",
			[]string{"FR-301", "FR-303"},
			M{"ok": true, "fields": M{
				"state":       "recorded",
				"rationale.0": "sha256:" + sha256Hex("producer rationale text"),
				"rationale.1": "sha256:" + sha256Hex("The parser now streams; tests pass."),
			}},
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a, "rationale": "producer rationale text"}, "prepare": prepare})
	}
	// cl-claim-authorship-agent-events
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "claude-code", "wt"), scaffoldBase), producerA)
		prepare := append(prepareWorktree,
			"mkdir -p wt/src/parser wt/.jiv/capture",
			"printf 'streaming read\\n' > wt/src/parser/reader.py",
			"D=$(printf 'streaming read\\n' | sha256sum | cut -d' ' -f1); printf '{\"type\":\"event\",\"at\":\"2026-09-03T11:55:00Z\",\"hook\":\"PostToolUse\",\"tool\":\"Write\",\"exit\":0,\"links\":[{\"kind\":\"blob\",\"digest\":{\"kind\":\"sha256\",\"value\":\"'\"$D\"'\"}}]}\\n' > wt/.jiv/capture/events.ndjson")
		verb("cl-claim-authorship-agent-events",
			"A claim whose capture log links the changed file's exact content digest classifies coverage as events and authorship as agent: the file's hunks are agent-authored, not guessed (FR-304, FR-204).",
			[]string{"FR-304", "FR-204"},
			M{"ok": true, "fields": M{
				"state":      "recorded",
				"coverage":   "events",
				"authorship": "agent (events)",
			}},
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a}, "prepare": prepare})
	}
	// cl-claim-empty-rejected
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "git-worktree", "wt"), scaffoldBase), producerA)
		verb("cl-claim-empty-rejected",
			"Claiming an adopted attempt whose workspace is unchanged is refused: an empty claim would make the tree_ref a copy of the base with nothing claimed (FR-305).",
			[]string{"FR-305"},
			fail("E_EMPTY_CLAIM"),
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a}, "prepare": prepareWorktree})
	}
	// cl-claim-only-capture-changed
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "git-worktree", "wt"), scaffoldBase), producerA)
		prepare := append(prepareWorktree, "mkdir -p wt/.jiv/capture", "printf 'noise\\n' > wt/.jiv/capture/events.ndjson")
		verb("cl-claim-only-capture-changed",
			"Edits confined to the capture sidecar's directory are not a claim: the snapshot excludes jiv's bookkeeping, so the candidate still equals the base and the claim is refused as empty (FR-305).",
			[]string{"FR-305"},
			fail("E_EMPTY_CLAIM"),
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a}, "prepare": prepare})
	}
	// cl-claim-stamp-trailer
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "git-worktree", "wt"), scaffoldBase), producerA)
		prepare := append(prepareWorktree, "mkdir -p wt/src/parser", "printf 'streaming read\\n' > wt/src/parser/reader.py")
		verb("cl-claim-stamp-trailer",
			"Claiming with --stamp commits the candidate tree with the Jiv-Claim trailer naming the claim: git becomes a projection of the ledger under the locked trailer name (C-7, FR-303).",
			[]string{"C-7", "FR-303"},
			M{"ok": true, "fields": M{"state": "recorded"}, "contains": []string{"\"trailer\":\"Jiv-Claim: sha256:"}},
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a, "stamp": true}, "prepare": prepare})
	}
	// cl-claim-supersedes-latest
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "git-worktree", "wt"), scaffoldBase), producerA)
		cl1 := c.add(claimStmt(i, a, producer(producerA), scaffoldBase, candTree, nil), producerA)
		prepare := append(prepareWorktree, "mkdir -p wt/src/parser", "printf 'streaming read\\n' > wt/src/parser/reader.py")
		verb("cl-claim-supersedes-latest",
			"Claiming a second time from the same attempt supersedes the attempt's latest claim: one live claim per attempt, the superseded one staying in the ledger (FR-306).",
			[]string{"FR-306", "FR-303"},
			M{"ok": true, "fields": M{"state": "recorded", "supersedes": cl1}},
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a}, "prepare": prepare})
	}
	// cl-claim-deny-path
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "git-worktree", "wt"), scaffoldBase), producerA)
		prepare := append(prepareWorktree, "mkdir -p wt/db/migrations", "printf 'CREATE TABLE x;\\n' > wt/db/migrations/init.sql")
		verb("cl-claim-deny-path",
			"Claiming a changed path the policy denies is refused before anything is recorded: rule 10's deny list guards the claim, not just admission (rule 10, PK-10).",
			[]string{"PK-10"},
			fail("E_DENY_PATH"),
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a}, "policy": clPolicy(oneCheck, "deny: { paths: [\"db/migrations/**\"] }\n"), "prepare": prepare})
	}
	// cl-claim-lease-held / cl-claim-lease-honored
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**", "db/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "git-worktree", "wt"), scaffoldBase), producerA)
		prepare := append(prepareWorktree, "mkdir -p wt/db", "printf 'CREATE TABLE y;\\n' > wt/db/schema.sql")
		verb("cl-claim-lease-held",
			"Claiming a lease-protected path with no lease held is refused: rule 7 guards claims on protected path classes (FR-104, rule 7, PK-7).",
			[]string{"PK-7", "FR-104"},
			fail("E_LEASE_HELD"),
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a}, "policy": clPolicy(oneCheck, "lease: { paths: [\"db/**\"], ttl: 2h }\n"), "prepare": prepare})
	}
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**", "db/**"}, ""), principal)
		a := c.add(attemptStmt(i, producerHost(producerA, "git-worktree", "wt"), scaffoldBase), producerA)
		c.add(leaseStmt(i, "db/schema.sql"), principal)
		prepare := append(prepareWorktree, "mkdir -p wt/db", "printf 'CREATE TABLE y;\\n' > wt/db/schema.sql")
		verb("cl-claim-lease-honored",
			"Claiming a lease-protected path while this intent holds an unexpired lease is accepted: the lease satisfies rule 7 until its expiry (FR-104, rule 7, PK-7).",
			[]string{"PK-7", "FR-104", "FR-301"},
			M{"ok": true, "fields": M{"state": "recorded"}},
			c, M{"verb": "claim", "caller": producerA, "in": M{"attempt": a}, "policy": clPolicy(oneCheck, "lease: { paths: [\"db/**\"], ttl: 2h }\n"), "prepare": prepare})
	}

	// ---- verb fixtures: the verify verb, the decision engine ----

	// cl-verify-required-from-policy
	{
		c, _, cl, _ := verifyChain()
		verb("cl-verify-required-from-policy",
			"Verifying a claim under default@0 runs the required checks: with no verifier installed, ci executes, finds no script, and the outcome is the inconclusive missing-evidence — the engine reports verifying, never invents a pass (FR-401).",
			[]string{"FR-401"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "verifying under policy default@0: ci has no pass receipt",
				"per_claim.0.receipts.0.check":       "ci",
				"per_claim.0.receipts.0.final_state": "missing-evidence",
			}, "contains": []string{"\"memo_hits\":0"}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}}})
	}
	// cl-verify-memo-hit
	{
		c, _, cl, cand := verifyChain()
		c.add(clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(cand)), engineMemoKey(cand), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "memo-hit"), verifierCI)
		verb("cl-verify-memo-hit",
			"Verifying a claim whose seeded receipt carries the memo key the engine computes serves the check from the ledger: the receipt is reused and the memo hit counted (FR-402, FR-401).",
			[]string{"FR-402", "FR-401"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "verified under policy default@0",
				"per_claim.0.receipts.0.reused":      true,
				"per_claim.0.receipts.0.final_state": "pass",
			}, "contains": []string{"\"memo_hits\":1"}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}}})
	}
	// cl-verify-memo-cross-claim-fresh-receipt
	{
		c, intentID, clA, cand := verifyChain()
		aB := c.add(attemptStmt(intentID, producer(producerB), baseTree), producerB)
		clB := c.add(claimStmt(intentID, aB, producer(producerB), baseTree, cand, nil), producerB)
		c.add(clReceipt(clA, clVerifier(verifierCI), stdCheck(engineMemoInputs(cand)), engineMemoKey(cand), []M{stdExec("pass")}, "pass", "2026-12-02T10:15:00Z", nil, "cross-a"), verifierCI)
		verb("cl-verify-memo-cross-claim-fresh-receipt",
			"A memo hit for a receipt attesting a sibling claim still writes a fresh receipt attesting THIS claim: memoization reuses executions, never the attestation — a receipt's subject is one claim (D-22, FR-402).",
			[]string{"FR-402"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "verified under policy default@0",
				"per_claim.0.receipts.0.reused":      true,
				"per_claim.0.receipts.0.final_state": "pass",
			}, "contains": []string{"\"memo_hits\":1"}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{clB}}})
	}
	// cl-verify-permanent-no-rerun
	{
		c, _, cl, cand := verifyChain()
		c.add(clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(cand)), engineMemoKey(cand), []M{stdExec("check-failure")}, "check-failure", "2026-12-02T10:15:00Z", nil, "perm"), verifierCI)
		verb("cl-verify-permanent-no-rerun",
			"Verifying a claim whose seeded receipt records a check-failure denies without re-running the check: a permanent verdict is final — the engine never burns a second run on a settled failure (FR-405, FR-406).",
			[]string{"FR-405", "FR-406"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "denied under policy default@0: ci check-failure",
				"per_claim.0.receipts.0.reused":      true,
				"per_claim.0.receipts.0.final_state": "check-failure",
			}, "contains": []string{"\"executions\":1", "\"memo_hits\":1"}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}}})
	}
	// cl-verify-retry-budget-exhausted
	{
		c, _, cl, cand := verifyChain()
		for _, salt := range []string{"t1", "t2", "t3"} {
			c.add(clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(cand)), engineMemoKey(cand), []M{stdExec("timeout")}, "timeout", "2026-12-02T10:15:00Z", nil, salt), verifierCI)
		}
		verb("cl-verify-retry-budget-exhausted",
			"Three inconclusive executions against a retry budget of two exhaust the budget: re-running is refused with the counts named — the retry rule bounds transient flapping instead of retrying forever (FR-405).",
			[]string{"FR-405"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":         "verifying under policy claims-chapter@3: ci has no pass receipt",
				"per_claim.0.gaps.0.reason": "retry budget exhausted: 3 inconclusive executions, policy allows 2 retries (FR-405)",
			}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}}, "policy": clPolicy(oneCheck, "retry: { max_inconclusive: 2 }\n")})
	}
	// cl-verify-superseded-never-pass
	{
		c, _, cl, cand := verifyChain()
		c.add(clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(cand)), engineMemoKey(cand), []M{stdExec("superseded")}, "superseded", "2026-12-02T10:15:00Z", nil, "sup1"), verifierCI)
		verb("cl-verify-superseded-never-pass",
			"A receipt whose final state is superseded never satisfies the check: the engine re-runs it, and with no verifier installed the fresh execution lands inconclusive — superseded is not a pass wearing another name (FR-405).",
			[]string{"FR-405"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "verifying under policy default@0: ci has no pass receipt",
				"per_claim.0.receipts.0.final_state": "missing-evidence",
			}, "contains": []string{"\"memo_hits\":0"}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}}})
	}
	// cl-verify-stop-on-permanent
	{
		c, _, cl, _ := verifyChain()
		verb("cl-verify-stop-on-permanent",
			"With two required checks and a failing ci script, verification stops after ci's permanent failure: lint is reported not-run with the stop named — remaining checks do not run after a permanent failure (FR-406).",
			[]string{"FR-406", "FR-401"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "denied under policy claims-chapter@3: ci check-failure",
				"per_claim.0.receipts.0.check":       "ci",
				"per_claim.0.receipts.0.final_state": "check-failure",
			}, "contains": []string{"not-run: stopped after permanent failure of ci (FR-406)"}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}},
				"policy": clPolicy(twoChecks, ""),
				"checks": M{"ci": "exit 1\n", "lint": "exit 0\n"}})
	}
	// cl-verify-tier-order
	{
		c, _, cl, _ := verifyChain()
		verb("cl-verify-tier-order",
			"Two required checks run in tier-cost order — the cheaper ci before the pricier lint — and both passing receipts verify the claim (FR-406).",
			[]string{"FR-406", "FR-401"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "verified under policy claims-chapter@3",
				"per_claim.0.receipts.0.check":       "ci",
				"per_claim.0.receipts.0.final_state": "pass",
				"per_claim.0.receipts.1.check":       "lint",
				"per_claim.0.receipts.1.final_state": "pass",
			}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}},
				"policy": clPolicy(twoChecks, ""),
				"checks": M{"ci": "exit 0\n", "lint": "exit 0\n"}})
	}
	// cl-verify-selective-checks
	{
		c, _, cl, _ := verifyChain()
		verb("cl-verify-selective-checks",
			"Verifying with --check runs only the named checks: the passing ci receipt is recorded while lint is reported not requested — a limited run never claims full verification (FR-401).",
			[]string{"FR-401"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "verifying under policy claims-chapter@3: lint has no pass receipt",
				"per_claim.0.receipts.0.check":       "ci",
				"per_claim.0.receipts.0.final_state": "pass",
			}, "contains": []string{"not requested: --check limited this run"}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}, "checks": []string{"ci"}},
				"policy": clPolicy(twoChecks, ""),
				"checks": M{"ci": "exit 0\n", "lint": "exit 0\n"}})
	}
	// cl-verify-expired-receipt-not-satisfied
	{
		c, _, cl, cand := verifyChain()
		c.add(clReceipt(cl, clVerifier(verifierCI), stdCheck(engineMemoInputs(cand)), engineMemoKey(cand), []M{stdExec("pass")}, "pass", "2026-09-03T11:59:59Z", nil, "expired-verify"), verifierCI)
		verb("cl-verify-expired-receipt-not-satisfied",
			"An expired pass receipt does not satisfy the check under the pinned clock: the engine re-runs it, and with no verifier installed the fresh execution is inconclusive — expiry never certifies (FR-408, FR-401).",
			[]string{"FR-408", "FR-401"},
			M{"ok": true, "fields": M{
				"per_claim.0.state":                  "verifying under policy default@0: ci has no pass receipt",
				"per_claim.0.receipts.0.final_state": "missing-evidence",
			}, "contains": []string{"\"memo_hits\":0"}},
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}}})
	}
	// cl-verify-self-verify-engine
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer("verifier:shell/ci"), baseTree), "verifier:shell/ci")
		cl := c.add(claimStmt(i, a, producer("verifier:shell/ci"), baseTree, candTree, nil), "verifier:shell/ci")
		verb("cl-verify-self-verify-engine",
			"Verifying a claim whose producer identity is the check's verifier identity is refused: the shell verifier for ci is verifier:shell/ci, and no identity verifies its own work (FR-404, Article IV) — the engine-layer guard.",
			[]string{"FR-404", "ART-IV"},
			fail("E_SELF_VERIFY"),
			c, M{"verb": "verify", "caller": principal, "in": M{"claims": []string{cl}}})
	}

	return out
}
