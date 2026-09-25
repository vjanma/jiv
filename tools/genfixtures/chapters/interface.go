package chapters

// interface builds the interface chapter's fixtures (FR-601..603, FR-701..704,
// FR-801..803, VC-1..8): the binary's own contract as fixtures — every verb's
// input/output shapes, the five-field teaching-error object (FR-802), the
// budget-truncation steering channel (FR-803), the revoke stub's normative
// E_NOT_IMPLEMENTED contract, and the decision the caller reads from exit
// codes. Each fixture carries a caller identity and a verb input; the
// in-process verb checker (internal/verbs, conformance.RunAll) scaffolds a
// real repository, installs the fixture keys, seeds the ledger prefix through
// the graph, invokes the verb, and judges the raw JSON answer — or, on the
// error path, the serialized teaching-error object itself.

// The scaffold's real file sets. scaffoldGit (internal/verbs) commits exactly
// README.md with scaffoldReadme as the workspace's initial tree; these bytes
// must stay byte-identical across both packages — the fixtures bake their
// git tree digests at generation time and the verb checker materializes the
// same bytes, so digest drift fails the fixture with E_TREE_EXPIRED instead
// of silently comparing synthetic trees.
const (
	scaffoldReadme = "fixture workspace\n"
	scaffoldReader = "def rows(path):\n\treturn path\n"
	verifierShell  = "verifier:shell/ci" // the engine's own shell-verifier identity
)

// shellReceiptForCheck mirrors the receipt jiv verify itself writes for the
// shell verifier when the check script is absent: the check version is
// "missing" and the script input covers digest("missing:<check>"), so the
// engine's memo key (FR-402) matches and verify reuses the receipt without
// re-executing anything.
func shellReceiptForCheck(claimID, checkID, cand string) M {
	inputs := []M{
		{"name": "candidate", "digest": treeDigest(cand)},
		{"name": "check-script", "digest": M{"kind": "sha256", "value": sha256Hex("missing:" + checkID)}},
	}
	memo := sha256Hex(checkID + "missing" + string(canon(inputs)))
	return statement("receipt",
		[]M{{"name": "claim", "digest": idDigestSet(claimID)}},
		M{
			"verifier": M{"id": verifierShell, "kind": "ci"},
			"check":    M{"id": checkID, "version": "missing", "tier": 2, "inputs": inputs},
			"memo_key": memo,
			"policy":   M{"name": "default", "version": 0},
			"executions": []M{{
				"exec_id":  "exec-" + checkID,
				"started":  t3,
				"ended":    t3,
				"state":    "pass",
				"evidence": []M{{"kind": "sha256", "value": sha256Hex("log-" + checkID), "media_type": "text/plain"}},
			}},
			"final_state": "pass",
			"issued":      t3,
			"expires":     "2026-12-02T10:15:00Z",
			"nonce":       sha256Hex("nonce-"+claimID+"-"+checkID+"-missing")[:32],
		})
}

// Interface builds the interface chapter's fixtures.
func Interface() []fixture {
	out := []fixture{}
	verb := func(f fixture, v string, in M) fixture {
		f.Type = "verb"
		f.Invocation = M{"verb": v, "caller": principal, "in": in}
		return f
	}

	// ---- revoke: the stub contract is normative (FR-601..603, VC-7) ----

	// if-revoke-stub-rejected: an admitted claim cannot be revoked in this
	// build; the stub names the requirement family and the implementing
	// task instead of failing silently.
	{
		c, _, _, cl := baseChain()
		rc := c.add(receiptForCheck(cl, verifierCI, "ci", "1", 2, candTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		c.add(admissionStmt(cl, []string{rc}, true), principal)
		f := finish(c, "if-revoke-stub-rejected",
			"Revoking an admitted claim is rejected with the stub's teaching error, whose why names FR-601..603 and task T-52: the unimplemented surface reports a named error rather than a generic one (FR-601, FR-602, VC-7, FR-802).",
			nil,
			M{"ok": false, "error": "E_NOT_IMPLEMENTED",
				"fields":   M{"code": "E_NOT_IMPLEMENTED", "what_failed": "revoke"},
				"contains": []string{"FR-601..603", "T-52"}},
			nil)
		out = append(out, verb(f, "revoke", M{"claim": cl, "reason": "regression in production"}))
	}

	// if-revoke-stub-scope-vocabulary: even the stub's teaching text carries
	// the FR-603 scope-report vocabulary, so the documented vocabulary of
	// the revocation response survives the unimplemented surface.
	{
		c, _, _, cl := baseChain()
		rc := c.add(receiptForCheck(cl, verifierCI, "ci", "1", 2, candTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		c.add(admissionStmt(cl, []string{rc}, true), principal)
		f := finish(c, "if-revoke-stub-scope-vocabulary",
			"The revoke stub's teaching error spells out the revocation response's scope-report vocabulary — covered, excluded, unknown_external_effects — so FR-603's contract is documented even before the surface exists (FR-603, VC-7).",
			nil,
			M{"ok": false, "error": "E_NOT_IMPLEMENTED",
				"fields":   M{"code": "E_NOT_IMPLEMENTED"},
				"contains": []string{"covered", "excluded", "unknown_external_effects"}},
			nil)
		out = append(out, verb(f, "revoke", M{"claim": cl, "reason": "regression in production"}))
	}

	// if-revoke-stub-manual-fallback: the stub never resolves the claim — a
	// revocation of a claim the ledger never recorded reports the same
	// named error and points at the manual fallback; it does not pretend to
	// have found the claim.
	{
		c, _, _, _ := baseChain()
		missing := "sha256:" + sha256Hex("never-admitted")
		f := finish(c, "if-revoke-stub-manual-fallback",
			"Revoking a claim the ledger never recorded still reports the stub's E_NOT_IMPLEMENTED with the manual git-revert fallback — the unimplemented surface resolves no claims and invents no not-found verdict (VC-7, FR-802).",
			nil,
			M{"ok": false, "error": "E_NOT_IMPLEMENTED",
				"fields":   M{"code": "E_NOT_IMPLEMENTED"},
				"contains": []string{"git revert", "still standing"}},
			nil)
		out = append(out, verb(f, "revoke", M{"claim": missing, "reason": "regression in production"}))
	}

	// if-revoke-unknown-field-rejected: the registry's closed-input rule
	// (Article VII) fires before the stub — even unimplemented verbs refuse
	// unknown input fields.
	{
		c, _, _, _ := baseChain()
		f := finish(c, "if-revoke-unknown-field-rejected",
			"A revoke invocation carrying an unknown input field is rejected E_SCHEMA before the stub runs: closed inputs hold for every verb, implemented or not (Article VII, VC-7, FR-802).",
			nil,
			M{"ok": false, "error": "E_SCHEMA",
				"fields": M{"code": "E_SCHEMA"}},
			nil)
		out = append(out, verb(f, "revoke", M{"claim": "sha256:"+sha256Hex("x"), "reason": "r", "bogus": "x"}))
	}

	// ---- why: revocation reporting and target grammar (FR-701, VC-8) ----
	// (compare's count contract — two or more claims — comes first below;
	// every compare happy-path fixture therefore carries a sibling pair.)

	// if-why-revocation-reported: a why over an admitted claim that has
	// since been revoked reports the revocation with its reason and scope
	// report alongside the admission that still stands in the ledger.
	{
		c, _, _, cl := baseChain()
		rc := c.add(receiptForCheck(cl, verifierCI, "ci", "1", 2, candTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := c.add(admissionStmt(cl, []string{rc}, true), principal)
		ri := c.add(intentStmt("revoke: make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		ra := c.add(attemptStmt(ri, producer(producerA), candTree), producerA)
		revert := claimStmt(ri, ra, producer(producerA), candTree, baseTree, nil)
		revert["predicate"].(M)["reverts"] = cl
		rv := c.add(revert, producerA)
		c.add(revocationStmt(ad, rv), principal)
		f := finish(c, "if-why-revocation-reported",
			"A why over an admitted-then-revoked claim reports the revocation — its reason and the FR-603 scope report — alongside the claim and admission records (FR-701, FR-603, VC-8).",
			nil,
			M{"ok": true, "record": "chain",
				"fields":   M{"claim.claim": cl, "revocation.reason": "regression in production"},
				"contains": []string{"unknown_external_effects"},
				"chain_min": 4, "audit": true},
			nil)
		out = append(out, verb(f, "why", M{"target": cl}))
	}

	// if-why-empty-target-rejected: the target is the verb's whole point —
	// omitting it is a teaching error (FR-701, FR-802).
	{
		c, _, _, _ := baseChain()
		f := finish(c, "if-why-empty-target-rejected",
			"A why invocation with no target is rejected E_SCHEMA naming FR-701 — the verb teaches what a target is rather than returning an empty answer (VC-8, FR-802).",
			nil,
			M{"ok": false, "error": "E_SCHEMA",
				"fields":   M{"code": "E_SCHEMA"},
				"contains": []string{"target is required", "FR-701"}},
			nil)
		out = append(out, verb(f, "why", M{}))
	}

	// if-why-unknown-target: a well-formed node id the ledger never
	// recorded is E_NOT_FOUND with the resolution grammar in the why.
	{
		c, _, _, _ := baseChain()
		missing := "sha256:" + sha256Hex("never-recorded")
		f := finish(c, "if-why-unknown-target",
			"A why over a well-formed digest the ledger never recorded is E_NOT_FOUND with teaching text naming the accepted target forms (VC-8, FR-802).",
			nil,
			M{"ok": false, "error": "E_NOT_FOUND",
				"fields":   M{"code": "E_NOT_FOUND"},
				"contains": []string{"no such node"}},
			nil)
		out = append(out, verb(f, "why", M{"target": missing}))
	}

	// if-why-path-line-rejected: a path:line target whose line is not a
	// line number is rejected with the path:line example.
	{
		c, _, _, _ := baseChain()
		f := finish(c, "if-why-path-line-rejected",
			"A why target shaped like a path but carrying a non-numeric line is rejected E_SCHEMA with the path:line form as the example (FR-701, VC-8, FR-802).",
			nil,
			M{"ok": false, "error": "E_SCHEMA",
				"fields":   M{"code": "E_SCHEMA"},
				"contains": []string{"path:line"}},
			nil)
		out = append(out, verb(f, "why", M{"target": "src/parser/reader.py:notaline"}))
	}

	// if-why-commit-no-trailer: a commit without the Jiv-Claim trailer
	// resolves to {record: "none"} — provenance is never inferred from
	// commit metadata (FR-702).
	{
		c := newChain()
		f := finish(c, "if-why-commit-no-trailer",
			"A why target resolving to a commit that carries no Jiv-Claim trailer returns record none and states that jiv does not infer provenance from commit metadata (FR-702, VC-8).",
			nil,
			M{"ok": true,
				"fields":   M{"record": "none"},
				"contains": []string{"carries no Jiv-Claim trailer", "FR-702"}},
			nil)
		out = append(out, verb(f, "why", M{"target": "HEAD"}))
	}

	// ---- compare: real-tree happy path, empty diff, expiry, contract ----

	// The real-tree state for compare fixtures: the scaffold's initial tree
	// (README only) and a candidate tree adding reader.py. The fixture
	// declares the file set; the checker materializes the same bytes and
	// amends the scaffold commit, so the digests exist in the content store
	// and the diff is real (AC-7).
	readmeTree := gitTreeDigest(M{"README.md": scaffoldReadme})["value"].(string)
	readerTree := gitTreeDigest(M{"README.md": scaffoldReadme, "reader.py": scaffoldReader})["value"].(string)
	readerFiles := M{"README.md": scaffoldReadme, "reader.py": scaffoldReader}

	// if-compare-real-tree-shape: two real trees, passing ci receipts —
	// compare's full per-claim shape over content that exists, aligned in
	// input order across a sibling pair.
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		aa := c.add(attemptStmt(i, producer(producerA), readmeTree), producerA)
		ca := c.add(claimStmt(i, aa, producer(producerA), readmeTree, readerTree, nil), producerA)
		c.add(receiptForCheck(ca, verifierCI, "ci", "1", 2, readerTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		ab := c.add(attemptStmt(i, producer(producerB), readmeTree), producerB)
		cb := c.add(claimStmt(i, ab, producer(producerB), readmeTree, readerTree, []string{ca}), producerB)
		c.add(receiptForCheck(cb, verifierCI, "ci", "1", 2, readerTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		f := finish(c, "if-compare-real-tree-shape",
			"Comparing two sibling claims whose candidate and base trees exist in the content store returns the per-claim shape in input order: changed paths from the real tree diff, receipt states by check id, the producers' own rationale labelled assertion (FR-704, VC-5, FR-801).",
			nil,
			M{"ok": true,
				"fields": M{
					"per_claim.0.claim":                ca,
					"per_claim.1.claim":                cb,
					"per_claim.0.paths.0":              "reader.py",
					"per_claim.0.receipts_by_check.ci": "pass",
					"per_claim.0.rationale.0.source":   "producer-supplied",
				}},
			nil)
		f.FileSet = readerFiles
		f.DurableTree = gitTreeDigest(readerFiles)
		out = append(out, verb(f, "compare", M{"claims": []string{ca, cb}}))
	}

	// if-compare-unchanged-annotated: a claim whose candidate tree differs
	// from its base only by an empty added file diffs to no text hunks —
	// compare says why the entities are empty instead of returning bare
	// arrays (FR-704, FR-802).
	{
		placeholderTree := gitTreeDigest(M{"README.md": scaffoldReadme, "placeholder.txt": ""})["value"].(string)
		placeholderFiles := M{"README.md": scaffoldReadme, "placeholder.txt": ""}
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		aa := c.add(attemptStmt(i, producer(producerA), readmeTree), producerA)
		ca := c.add(claimStmt(i, aa, producer(producerA), readmeTree, placeholderTree, nil), producerA)
		ab := c.add(attemptStmt(i, producer(producerB), readmeTree), producerB)
		cb := c.add(claimStmt(i, ab, producer(producerB), readmeTree, placeholderTree, []string{ca}), producerB)
		f := finish(c, "if-compare-unchanged-annotated",
			"Comparing sibling claims whose candidate tree adds only an empty file reports the changed path and the empty-entities annotation — the tree diff carries no text hunks, and every empty result states why it is empty (FR-704, FR-802).",
			nil,
			M{"ok": true,
				"fields":   M{"per_claim.0.paths.0": "placeholder.txt"},
				"contains": []string{"entities_empty_because"}},
			nil)
		f.FileSet = placeholderFiles
		f.DurableTree = gitTreeDigest(placeholderFiles)
		out = append(out, verb(f, "compare", M{"claims": []string{ca, cb}}))
	}

	// if-compare-tree-expired: claims carrying the synthetic tree digests of
	// the envelope fixtures cannot be compared — the trees were never in a
	// content store, and compare refuses rather than degrade (VC-5).
	{
		c, i, _, ca := baseChain()
		ab := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		cb := c.add(claimStmt(i, ab, producer(producerB), baseTree, candTreeB, []string{ca}), producerB)
		f := finish(c, "if-compare-tree-expired",
			"Comparing claims whose candidate trees are not in the content store is E_TREE_EXPIRED with the claim and the store named — compare never degrades to a partial answer (VC-5).",
			nil,
			M{"ok": false, "error": "E_TREE_EXPIRED",
				"fields":   M{"code": "E_TREE_EXPIRED"},
				"contains": []string{"no longer in the content store"}},
			nil)
		out = append(out, verb(f, "compare", M{"claims": []string{ca, cb}}))
	}

	// if-compare-single-claim-rejected: comparing needs two or more claims.
	{
		c, _, _, cl := baseChain()
		f := finish(c, "if-compare-single-claim-rejected",
			"A compare over one claim is rejected E_SCHEMA naming the requirement and the count — the verb's input contract is enforced at the boundary (VC-5, FR-802).",
			nil,
			M{"ok": false, "error": "E_SCHEMA",
				"fields":   M{"code": "E_SCHEMA"},
				"contains": []string{"two or more claims are required, got 1", "FR-704"}},
			nil)
		out = append(out, verb(f, "compare", M{"claims": []string{cl}}))
	}

	// if-compare-budget-steering: a small caller budget truncates the
	// per-claim comparison and appends steering naming the remedy (FR-803).
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		aa := c.add(attemptStmt(i, producer(producerA), readmeTree), producerA)
		ca := c.add(claimStmt(i, aa, producer(producerA), readmeTree, readerTree, nil), producerA)
		c.add(receiptForCheck(ca, verifierCI, "ci", "1", 2, readerTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		ab := c.add(attemptStmt(i, producer(producerB), readmeTree), producerB)
		cb := c.add(claimStmt(i, ab, producer(producerB), readmeTree, readerTree, []string{ca}), producerB)
		c.add(receiptForCheck(cb, verifierCI, "ci", "1", 2, readerTree, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		f := finish(c, "if-compare-budget-steering",
			"The same real-tree sibling comparison under a small caller budget truncates the answer and appends _steering naming what was omitted and how to request it (FR-803, VC-5).",
			nil,
			M{"ok": true,
				"fields":   M{"_steering.how": "rerun jiv compare with a larger --budget, or request one field at a time"},
				"contains": []string{"_steering"}},
			nil)
		f.FileSet = readerFiles
		f.DurableTree = gitTreeDigest(readerFiles)
		fv := verb(f, "compare", M{"claims": []string{ca, cb}})
		fv.Invocation["budget"] = 100
		out = append(out, fv)
	}

	// ---- intend: advice shape and input contract (VC-1) ----

	// The intend fixtures need the caller's key installed (the new intent is
	// signed by the principal) even when the ledger stays empty.
	emptyChainKeys := func() *chain {
		c := newChain()
		c.keys[principal] = pubB64(principal)
		return c
	}

	// if-intend-advice-shape: intend's answer on an empty ledger — the
	// advice block with tier and the empty-result annotations (FR-102,
	// FR-802, VC-1).
	{
		c := emptyChainKeys()
		f := finish(c, "if-intend-advice-shape",
			"Intending work on a fresh repository returns the advice block: tier standard under default@0, and both overlapping and lease advice stating why they are empty (FR-102, FR-802, VC-1, FR-801).",
			nil,
			M{"ok": true,
				"fields":   M{"state": "open", "advice.tier": "standard"},
				"contains": []string{"no other open intent", "lease-protected path class"}},
			nil)
		out = append(out, verb(f, "intend", M{"goal": "stream it", "footprint": []string{"src/**"}}))
	}

	// if-intend-overlap-advice: a second intent over the same footprint
	// names the first in its advice — overlap is advice, not a gate.
	{
		c := emptyChainKeys()
		c.add(intentStmt("parse CSV streaming", []string{"src/**"}, ""), principal)
		f := finish(c, "if-intend-overlap-advice",
			"A second intent whose footprint overlaps an open intent's carries that intent in advice.overlapping with its goal — overlap advises, it does not block (FR-102, VC-1).",
			nil,
			M{"ok": true,
				"fields": M{"advice.overlapping.0.goal": "parse CSV streaming"}},
			nil)
		out = append(out, verb(f, "intend", M{"goal": "second goal", "footprint": []string{"src/**"}}))
	}

	// if-intend-empty-footprint-rejected: no footprint, no advice.
	{
		c := emptyChainKeys()
		f := finish(c, "if-intend-empty-footprint-rejected",
			"Intending without a footprint is E_FOOTPRINT_EMPTY teaching FR-102 — the registry cannot say who else is in the paths without knowing the paths (VC-1, FR-802).",
			nil,
			M{"ok": false, "error": "E_FOOTPRINT_EMPTY",
				"fields":   M{"code": "E_FOOTPRINT_EMPTY", "what_failed": "footprint: []"},
				"contains": []string{"FR-102"}},
			nil)
		out = append(out, verb(f, "intend", M{"goal": "stream it"}))
	}

	// if-intend-empty-goal-rejected: no goal, no intent.
	{
		c := emptyChainKeys()
		f := finish(c, "if-intend-empty-goal-rejected",
			"Intending without a goal is E_SCHEMA teaching FR-101 — an intent is a goal plus a footprint (VC-1, FR-802).",
			nil,
			M{"ok": false, "error": "E_SCHEMA",
				"fields":   M{"code": "E_SCHEMA"},
				"contains": []string{"goal is required", "FR-101"}},
			nil)
		out = append(out, verb(f, "intend", M{"footprint": []string{"src/**"}}))
	}

	// if-intend-budget-steering: a tiny budget truncates the advice block
	// and appends the steering remedy (FR-803).
	{
		c := emptyChainKeys()
		f := finish(c, "if-intend-budget-steering",
			"An intend answer under a tiny caller budget keeps the headline state, drops the advice detail and appends _steering naming the remedy (FR-803, VC-1).",
			nil,
			M{"ok": true,
				"fields":   M{"state": "open", "_steering.how": "rerun jiv intend with a larger --budget, or request one field at a time"},
				"contains": []string{"_steering"}},
			nil)
		fv := verb(f, "intend", M{"goal": "stream it", "footprint": []string{"src/**"}})
		fv.Invocation["budget"] = 100
		out = append(out, fv)
	}

	// ---- verify: input contract and engine behavior (VC-4) ----

	// The verify fixtures need the engine's shell-verifier key installed:
	// verify signs the receipts it writes as verifier:shell/<check>, and
	// the deterministic fixture derivation gives the checker the private
	// half for exactly the identities the fixture declares.
	shellVerifierKeys := func() *chain {
		c := newChain()
		c.keys[principal] = pubB64(principal)
		c.keys[verifierShell] = pubB64(verifierShell)
		return c
	}

	// if-verify-empty-claims-rejected: verify without claims is a teaching
	// error (FR-401, FR-802).
	{
		c := shellVerifierKeys()
		f := finish(c, "if-verify-empty-claims-rejected",
			"Verifying with no claims is E_SCHEMA teaching FR-401 — the verb states what it verifies (VC-4, FR-802).",
			nil,
			M{"ok": false, "error": "E_SCHEMA",
				"fields":   M{"code": "E_SCHEMA", "what_failed": "claims: []"},
				"contains": []string{"at least one claim is required", "FR-401"}},
			nil)
		out = append(out, verb(f, "verify", M{}))
	}

	// if-verify-self-verify-rejected: a claim whose producer is the shell
	// verifier itself trips Article IV's self-verification rule before any
	// check runs.
	{
		c := shellVerifierKeys()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		prod := producer(producerA)
		prod["agent_id"] = verifierShell
		a := c.add(attemptStmt(i, prod, baseTree), verifierShell)
		cl := c.add(claimStmt(i, a, prod, baseTree, candTree, nil), verifierShell)
		f := finish(c, "if-verify-self-verify-rejected",
			"Verifying a claim whose producer identity is the shell verifier is E_SELF_VERIFY citing Article IV — no verifier may verify its own work (VC-4, Article IV).",
			nil,
			M{"ok": false, "error": "E_SELF_VERIFY",
				"fields":   M{"code": "E_SELF_VERIFY"},
				"contains": []string{"Article IV"}},
			nil)
		out = append(out, verb(f, "verify", M{"claims": []string{cl}}))
	}

	// if-verify-missing-check-annotated: the default policy requires ci;
	// with no check script installed, verify reports the inconclusive run
	// as a gap with the retry remedy, not as a pass or a denial.
	{
		c, _, _, cl := baseChain()
		c.keys[verifierShell] = pubB64(verifierShell)
		f := finish(c, "if-verify-missing-check-annotated",
			"Verifying under default@0 with no ci script installed reports the required check, the verifying state naming the missing pass receipt, and the inconclusive gap with the retry remedy (FR-405, VC-4, FR-802).",
			nil,
			M{"ok": true,
				"fields": M{
					"per_claim.0.state":     "verifying under policy default@0: ci has no pass receipt",
					"per_claim.0.required.0": "ci",
					"per_claim.0.gaps.0.reason": "inconclusive: missing-evidence; rerun jiv verify to retry with a fresh execution id (FR-405)",
				}},
			nil)
		out = append(out, verb(f, "verify", M{"claims": []string{cl}}))
	}

	// if-verify-memo-hit-reused: a receipt whose memo key matches what
	// verify computes for the missing ci script (candidate tree plus the
	// digest of "missing:ci") is reused without re-execution — FR-402's
	// memoization, exercised against the engine's own derivation.
	{
		c, _, _, cl := baseChain()
		c.keys[verifierShell] = pubB64(verifierShell)
		c.add(shellReceiptForCheck(cl, "ci", candTree), verifierShell)
		f := finish(c, "if-verify-memo-hit-reused",
			"Verifying a claim already attested by a receipt with the matching memo key reuses that receipt — memo_hits 1, reused true, verified state — without re-executing the check (FR-402, VC-4).",
			nil,
			M{"ok": true,
				"fields": M{
					"per_claim.0.memo_hits":        1,
					"per_claim.0.state":            "verified under policy default@0",
					"per_claim.0.receipts.0.reused": true,
				}},
			nil)
		out = append(out, verb(f, "verify", M{"claims": []string{cl}}))
	}

	// ---- adopt: host adapter contract (VC-2) ----

	// if-adopt-unknown-host-rejected: an unknown host kind is
	// E_HOST_UNREACHABLE naming the kind — the adapter registry is closed.
	{
		c, i, _, _ := baseChain()
		f := finish(c, "if-adopt-unknown-host-rejected",
			"Adopting through a host kind the registry does not carry is E_HOST_UNREACHABLE naming the kind — the adapter registry is closed and reports its misses (VC-2, FR-802).",
			nil,
			M{"ok": false, "error": "E_HOST_UNREACHABLE",
				"fields":   M{"code": "E_HOST_UNREACHABLE", "what_failed": "no-such-host"},
				"contains": []string{"no adapter for host kind"}},
			nil)
		out = append(out, verb(f, "adopt", M{"host": "no-such-host", "locator": "../wt-x", "intent": i}))
	}

	// if-adopt-from-claim-stub: adopt --from-claim (deriving an attempt from
	// a prior claim) is unimplemented and says so with its task.
	{
		c, _, _, cl := baseChain()
		f := finish(c, "if-adopt-from-claim-stub",
			"Adopting from a prior claim is rejected E_NOT_IMPLEMENTED — the surface names its implementing task rather than failing silently (VC-2, FR-802).",
			nil,
			M{"ok": false, "error": "E_NOT_IMPLEMENTED",
				"fields":   M{"code": "E_NOT_IMPLEMENTED"},
				"contains": []string{"adopt --from-claim"}},
			nil)
		out = append(out, verb(f, "adopt", M{"from_claim": cl}))
	}

	// ---- claim: input contract (VC-3) ----

	// if-claim-requires-attempt: a claim is made from an adopted attempt.
	{
		c, _, _, _ := baseChain()
		f := finish(c, "if-claim-requires-attempt",
			"Claiming without an attempt is E_SCHEMA teaching FR-301 — a claim is made from an adopted attempt (VC-3, FR-802).",
			nil,
			M{"ok": false, "error": "E_SCHEMA",
				"fields":   M{"code": "E_SCHEMA"},
				"contains": []string{"attempt is required", "FR-301"}},
			nil)
		out = append(out, verb(f, "claim", M{}))
	}

	// ---- admit: input contract and mode surface (VC-6) ----

	// if-admit-unknown-mode-rejected: the mode is checked before the claim
	// resolves — the only implemented mode is local, and the surface says
	// so (the forge/hosted modes are a declared gap, FR-505).
	{
		c, _, _, _ := baseChain()
		f := finish(c, "if-admit-unknown-mode-rejected",
			"Admitting in a mode other than local is E_NOT_IMPLEMENTED naming the mode — the build implements the local mode only and reports the gap instead of guessing (VC-6, FR-802).",
			nil,
			M{"ok": false, "error": "E_NOT_IMPLEMENTED",
				"fields":   M{"code": "E_NOT_IMPLEMENTED", "what_failed": "hosted"},
				"contains": []string{"only --mode local is implemented in this build"}},
			nil)
		out = append(out, verb(f, "admit", M{"claim": "sha256:" + sha256Hex("whatever"), "mode": "hosted"}))
	}

	// if-admit-unknown-claim-rejected: admitting a digest the ledger never
	// recorded is E_NOT_FOUND naming the id (VC-6, FR-802).
	{
		c, _, _, _ := baseChain()
		missing := "sha256:" + sha256Hex("never-claimed")
		f := finish(c, "if-admit-unknown-claim-rejected",
			"Admitting a claim digest the ledger never recorded is E_NOT_FOUND naming the id — the verb resolves its subject before deciding anything (VC-6, FR-802).",
			nil,
			M{"ok": false, "error": "E_NOT_FOUND",
				"fields":   M{"code": "E_NOT_FOUND"},
				"contains": []string{"no such node"}},
			nil)
		out = append(out, verb(f, "admit", M{"claim": missing}))
	}

	// Merge the chapter's requirement mappings beyond the fixtures' own
	// invariants (compare.go's pattern).
	reqs := map[string][]string{
		"if-revoke-stub-rejected":          {"FR-601", "FR-602", "VC-7", "FR-802"},
		"if-revoke-stub-scope-vocabulary":  {"FR-603", "VC-7"},
		"if-revoke-stub-manual-fallback":   {"VC-7", "FR-802"},
		"if-revoke-unknown-field-rejected": {"ART-VII", "VC-7", "FR-802"},
		"if-why-revocation-reported":       {"FR-701", "FR-603", "VC-8"},
		"if-why-empty-target-rejected":     {"VC-8", "FR-802"},
		"if-why-commit-no-trailer":         {"FR-702", "VC-8"},
		"if-why-unknown-target":            {"VC-8", "FR-802"},
		"if-why-path-line-rejected":        {"VC-8", "FR-802"},
		"if-compare-real-tree-shape":       {"FR-704", "VC-5", "FR-801"},
		"if-compare-unchanged-annotated":   {"FR-704", "FR-802"},
		"if-compare-tree-expired":          {"VC-5"},
		"if-compare-single-claim-rejected": {"VC-5", "FR-802"},
		"if-compare-budget-steering":       {"FR-803", "VC-5"},
		"if-intend-advice-shape":           {"VC-1", "FR-801", "FR-802"},
		"if-intend-overlap-advice":         {"VC-1"},
		"if-intend-empty-footprint-rejected": {"VC-1", "FR-802"},
		"if-intend-empty-goal-rejected":    {"VC-1", "FR-802"},
		"if-intend-budget-steering":        {"FR-803", "VC-1"},
		"if-verify-empty-claims-rejected":  {"VC-4", "FR-802"},
		"if-verify-self-verify-rejected":   {"VC-4", "ART-IV"},
		"if-verify-missing-check-annotated": {"VC-4", "FR-802"},
		"if-verify-memo-hit-reused":        {"VC-4"},
		"if-adopt-unknown-host-rejected":   {"VC-2", "FR-802"},
		"if-adopt-from-claim-stub":         {"VC-2", "FR-802"},
		"if-claim-requires-attempt":        {"VC-3", "FR-802"},
		"if-admit-unknown-mode-rejected":   {"VC-6", "FR-802"},
		"if-admit-unknown-claim-rejected":  {"VC-6", "FR-802"},
	}
	for i := range out {
		out[i].Requirements = append(out[i].Requirements, reqs[out[i].Name]...)
	}
	return out
}
