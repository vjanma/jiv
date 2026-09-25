package chapters

import "encoding/base64"

// extraReqs maps fixture names to requirement ids beyond the fixture's own
// G-invariants. The ids are the ones each fixture's description cites: FRs,
// NFRs, constitution articles, and verb contracts. The mapping lives here —
// in the generator — because fixtures are generated, never hand-edited.
var extraReqs = map[string][]string{
	"audit-poisoned-writer":       {"TH-9", "FR-703"},
	"bypass-unattested-admission": {"TH-8", "SC-05"},
	"chain-broken":                {"NFR-03"},
	"digest-shape":                {"ART-VIII"},
	"evidence-inline-bytes":       {"TH-7", "NFR-05"},
	"evidence-secret-field":       {"TH-6", "ART-XII"},
	"expired-evidence":            {"FR-408", "ART-III", "EC-8"},
	"forge-receipt-claim":         {"TH-1"},
	"intent-closed":               {"FR-105"},
	"invalid-empty-claim":         {"FR-305"},
	"invalid-empty-footprint":     {"VC-1"},
	"invalid-missing-required":    {"FR-101"},
	"invalid-self-verify":         {"ART-IV"},
	"invalid-unknown-field":       {"ART-XII"},
	"lease-squatter-blocks":       {"TH-10", "FR-103"},
	"producer-mismatch":           {"FR-206"},
	"replayed-receipt":            {"TH-4", "NFR-03"},
	"rebase-partial-inputs":       {"FR-504", "FR-402", "C-5"},
	"rebase-policy-changed":       {"FR-504", "C-5"},
	"rebase-unchanged-inputs":     {"FR-504", "FR-402", "C-5"},
	"sibling-loss-recorded":       {"FR-507"},
	"seeded-intent-chain":         {"VC-1"},
	"stale-base":                  {"FR-504"},
	"tamper-history-splice":       {"TH-5", "NFR-03"},
	"tampered-policy-signer":      {"TH-2"},
	"tampered-signature":          {"NFR-03"},
	"tampered-unknown-signer":     {"ART-VII"},
	"tampered-unsigned":           {"ART-VII"},
	"valid-attempt":               {"FR-201"},
	"valid-audit":                 {"FR-703"},
	"valid-chain-signatures":      {"NFR-03"},
	"valid-child-intent":          {"FR-106"},
	"valid-event":                 {"FR-203", "ART-XII"},
	"valid-intent":                {"FR-101", "VC-1"},
	"valid-lease":                 {"FR-103"},
	"valid-revocation":            {"FR-603"},
	"valid-supersedes":            {"FR-306"},
	// valid-claim is also the NFR-04 instrument: the corpus generator is a
	// second implementation (no jiv internals, own canonical encoder,
	// seeded keys), so its claim-v0 fixture accepted by the binary under
	// test is one implementation producing and another verifying.
	"valid-claim": {"NFR-04"},
}

// Design builds the design chapter's fixtures: the G-invariant corpus
// (G-1..G-8), the skeleton's six genesis-class G-7 samples, and the seeded
// chain sample (the admin seed surface's first real use). Every fixture's
// requirements[] is its invariants plus its extraReqs entry — the join
// between the fixture corpus and requirements.yaml.
func Design() []fixture {
	out := designFixtures()
	out = append(out, genesisSamples()...)
	out = append(out, seededSamples()...)
	out = append(out, threats()...)
	for i := range out {
		reqs := append([]string{}, out[i].Invariants...)
		reqs = append(reqs, extraReqs[out[i].Name]...)
		out[i].Requirements = reqs
	}
	return out
}

// genesisSamples are the skeleton's end-to-end proof fixtures: ledger-null
// genesis intents the runner can translate into `jiv intend` flows and the
// repo binary accepts. They carry real Ed25519 signatures (deterministic
// keys), so the in-process graph suite stays green over them too.
func genesisSamples() []fixture {
	var out []fixture

	// genesis-minimal-footprint
	{
		c := newChain()
		env, _ := c.stamp(intentStmt("single small step", []string{"src/**"}, ""), principal)
		out = append(out, finish(c, "genesis-minimal-footprint", "A genesis intent with a single-pattern footprint is accepted; the smallest valid footprint.", []string{"G-7", "G-8"}, ok(""), env))
	}
	// genesis-multi-external
	{
		c := newChain()
		s := intentStmt("pull three sources", []string{"src/**"}, "")
		s["predicate"].(M)["external"] = []any{"db:orders", "db:users", "svc:billing"}
		env, _ := c.stamp(s, principal)
		out = append(out, finish(c, "genesis-multi-external", "A genesis intent citing three external references is accepted.", []string{"G-7", "G-8"}, ok(""), env))
	}
	// genesis-long-goal
	{
		c := newChain()
		goal := make([]rune, 400)
		for i := range goal {
			goal[i] = 'x'
		}
		env, _ := c.stamp(intentStmt(string(goal), []string{"src/**"}, ""), principal)
		out = append(out, finish(c, "genesis-long-goal", "A genesis intent whose goal is 400 characters is accepted; long goal text is not truncated or rejected.", []string{"G-7", "G-8"}, ok(""), env))
	}
	// genesis-unicode-goal
	{
		c := newChain()
		env, _ := c.stamp(intentStmt("m\u00e9tons \u00e0 jour l'analyseur CSV \u2014 \u4e2d\u6587\u6d4b\u8bd5 \U0001f680", []string{"src/**"}, ""), principal)
		out = append(out, finish(c, "genesis-unicode-goal", "A genesis intent whose goal carries non-ASCII text is accepted.", []string{"G-7", "G-8"}, ok(""), env))
	}
	// genesis-with-constraints
	{
		c := newChain()
		s := intentStmt("constrained work", []string{"src/**"}, "")
		s["predicate"].(M)["constraints"] = M{"budget": "1000", "network": "none"}
		env, _ := c.stamp(s, principal)
		out = append(out, finish(c, "genesis-with-constraints", "A genesis intent carrying the optional constraints field is accepted.", []string{"G-7", "G-8"}, ok(""), env))
	}
	// genesis-with-fileset
	{
		files := M{"reader.py": "def rows(path):\n    ...\n", "parser.py": "def parse(s):\n    return s.split(',')\n"}
		c := newChain()
		env, _ := c.stamp(intentStmt("parse CSV streaming", []string{"src/**"}, ""), principal)
		fx := finish(c, "genesis-with-fileset", "A genesis intent over a declared file set is accepted; its durable_tree is the real git tree digest of those bytes, recomputed by the generator self-test.", []string{"G-7", "G-8"}, ok(""), env)
		fx.DurableTree = gitTreeDigest(files)
		fx.fileSet = files
		out = append(out, fx)
	}
	return out
}

// seededSamples is the admin seed surface's first real fixture: a ledger
// prefix of two valid DSSE envelopes (a genesis intent and a child intent)
// the runner seeds through `jiv admin append-envelope`, then an input intent
// chaining onto the seeded head. G-7 continuity must hold across the admin
// boundary — the verb flow re-derives prev from the seeded head, and the
// parent edge resolves into the prefix. A binary that cannot be seeded
// produces the driver's E_LEDGER_SETUP setup failure, not a fixture verdict.
func seededSamples() []fixture {
	var out []fixture
	{
		c := newChain()
		first := c.add(intentStmt("seed the conformance prefix", []string{"src/**"}, ""), principal)
		second := c.add(intentStmt("extend the seeded chain", []string{"src/**"}, first), principal)
		env, _ := c.stamp(intentStmt("intend over the seeded head", []string{"src/**"}, second), principal)
		out = append(out, finish(c, "seeded-intent-chain",
			"A two-envelope ledger prefix seeded via jiv admin append-envelope, then an input intent chaining onto the seeded head, is accepted; the first real use of the seed path.",
			[]string{"G-7", "G-8"}, ok(""), env))
	}
	return out
}

func designFixtures() []fixture {
	var out []fixture

	// valid-intent
	{
		c := newChain()
		env, _ := c.stamp(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		out = append(out, finish(c, "valid-intent", "A well-formed intent signed by its principal is accepted as the genesis node.", []string{"G-7", "G-8"}, ok(""), env))
	}
	// valid-child-intent
	{
		c := newChain()
		parent := c.add(intentStmt("parser work", []string{"src/parser/**"}, ""), principal)
		env, _ := c.stamp(intentStmt("make CSV parser streaming", []string{"src/parser/reader.py"}, parent), principal)
		out = append(out, finish(c, "valid-child-intent", "An intent naming an existing parent is accepted (FR-106).", []string{"G-6", "G-7"}, ok(""), env))
	}
	// valid-attempt
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		env, _ := c.stamp(attemptStmt(i, producer(producerA), baseTree), producerA)
		out = append(out, finish(c, "valid-attempt", "An attempt referencing an existing intent, signed by its producer, is accepted (FR-201).", []string{"G-7", "G-8"}, ok(""), env))
	}
	// valid-claim
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(claimStmt(i, a, producer(producerA), baseTree, candTree, nil), producerA)
		out = append(out, finish(c, "valid-claim", "A claim with one from, one serves, one base and one candidate that differ is accepted (G-1).", []string{"G-1", "G-7", "G-8"}, ok(""), env))
	}
	// valid-receipt
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		out = append(out, finish(c, "valid-receipt", "A receipt from a verifier distinct from the producer, attesting an existing claim, is accepted (G-2).", []string{"G-2", "G-7"}, ok("pass"), env))
	}
	// receipt-ci-wrapper (T-32): the repository's existing CI ran the check.
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptExecsStmt(cl, candTree, "verifier:ci/ci", []M{ciExec("pass", "exec-c1f2a3")}, "2026-12-02T10:15:00Z"), "verifier:ci/ci")
		out = append(out, finish(c, "receipt-ci-wrapper", "A receipt from the repository's CI wrapper verifier — invoking the repo's existing CI for the candidate tree — carries the machine-readable CI result as an evidence blob and is accepted (FR-403).", []string{"G-2"}, ok("pass"), env))
	}
	// receipt-ci-retry (T-32): inconclusive runs are retained; pass replaces them.
	{
		c, _, _, cl := baseChain()
		execs := []M{ciExec("infrastructure-error", "exec-c1f2a3"), ciExec("pass", "exec-b4c5d6")}
		env, _ := c.stamp(receiptExecsStmt(cl, candTree, "verifier:ci/ci", execs, "2026-12-02T10:15:00Z"), "verifier:ci/ci")
		out = append(out, finish(c, "receipt-ci-retry", "A receipt whose ordered executions retain an inconclusive run before the complete pass that replaced it is accepted; every execution is recorded and only a pass replaces inconclusive ones (FR-405).", []string{"G-2"}, ok("pass"), env))
	}
	// valid-admission
	{
		c, _, _, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		env, _ := c.stamp(admissionStmt(cl, []string{r}, true), principal)
		out = append(out, finish(c, "valid-admission", "An admission citing a recorded policy and receipts that attest the same claim is accepted (G-3).", []string{"G-3", "G-4"}, ok(""), env))
	}
	// valid-policy-node
	{
		c := newChain()
		env, _ := c.stamp(policyNodeStmt(), secOwner)
		out = append(out, finish(c, "valid-policy-node", "A policy node signed by the identity named in signed_by is accepted.", []string{"G-7", "G-8"}, ok(""), env))
	}
	// valid-lease
	{
		c := newChain()
		i := c.add(intentStmt("bump schema", []string{"schema.json"}, ""), principal)
		env, _ := c.stamp(leaseStmt(i, "schema.json"), principal)
		out = append(out, finish(c, "valid-lease", "A lease held by an existing intent is accepted (FR-103).", []string{"G-7", "G-8"}, ok(""), env))
	}
	// valid-event (attempt action evidence)
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(eventStmt("attempt", a, 0, "Edit", "write", 0), producerA)
		out = append(out, finish(c, "valid-event", "An allowlisted action-evidence event for an attempt is accepted (FR-203, Article XII).", []string{"G-8"}, ok(""), env))
	}
	// valid-revocation
	{
		c, i, a, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := c.add(admissionStmt(cl, []string{r}, true), principal)
		_ = i
		_ = a
		// FR-601: the revert claim attaches to a revocation intent, not the fulfilled original.
		ri := c.add(intentStmt("revoke: make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		ra := c.add(attemptStmt(ri, producer(producerA), candTree), producerA)
		revert := claimStmt(ri, ra, producer(producerA), candTree, baseTree, nil)
		revert["predicate"].(M)["reverts"] = cl
		rv := c.add(revert, producerA)
		env, _ := c.stamp(revocationStmt(ad, rv), principal)
		out = append(out, finish(c, "valid-revocation", "A revocation of an existing admission via an existing revert claim is accepted (FR-603).", []string{"G-6", "G-7"}, ok(""), env))
	}
	// valid-audit
	{
		c, i, _, cl := baseChain()
		env, _ := c.stamp(auditStmt("src/parser/reader.py:1", []string{cl, i}), principal)
		out = append(out, finish(c, "valid-audit", "An audit entry for a why query is accepted (FR-703).", []string{"G-8"}, ok(""), env))
	}
	// valid-chain-signatures (NFR-03 positive half): a four-node chain —
	// intent, attempt, claim, then an audit entry over them — each
	// carrying a DSSE Ed25519 signature. This is the ledger shape the
	// offline verifiers (jiv verify-chain and tools/verifychain) walk;
	// the rejection half lives in the tampered-* fixtures.
	{
		c, i, a, cl := baseChain()
		env, _ := c.stamp(auditStmt("src/parser/reader.py:1", []string{cl, i, a}), principal)
		out = append(out, finish(c, "valid-chain-signatures", "A four-node chain of signed statements — intent, attempt, claim, audit — is accepted; the positive half of offline verification (NFR-03): every node's id, chain hash, and Ed25519 signature hold.", []string{"G-7"}, ok(""), env))
	}
	// valid-supersedes
	{
		c, i, a, cl := baseChain()
		s := claimStmt(i, a, producer(producerA), baseTree, candTreeB, nil)
		s["predicate"].(M)["supersedes"] = cl
		env, _ := c.stamp(s, producerA)
		out = append(out, finish(c, "valid-supersedes", "A claim superseding an existing claim on the same attempt is accepted (FR-306).", []string{"G-6"}, ok(""), env))
	}
	// valid-siblings
	{
		c, i, _, cl := baseChain()
		a2 := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		env, _ := c.stamp(claimStmt(i, a2, producer(producerB), baseTree, candTreeB, []string{cl}), producerB)
		out = append(out, finish(c, "valid-siblings", "A claim naming a sibling that serves the same intent is accepted (G-5).", []string{"G-5"}, ok(""), env))
	}
	// invalid-unknown-field
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		s["predicate"].(M)["confidence"] = 99
		env, _ := c.stamp(s, producerA)
		out = append(out, finish(c, "invalid-unknown-field", "A claim carrying a field outside its schema is rejected, not preserved (G-8, Article XII).", []string{"G-8"}, fail("E_SCHEMA"), env))
	}
	// invalid-missing-required
	{
		c := newChain()
		s := intentStmt("make CSV parser streaming", []string{"src/parser/**"}, "")
		delete(s["predicate"].(M), "principal")
		env, _ := c.stamp(s, principal)
		out = append(out, finish(c, "invalid-missing-required", "An intent without a principal is rejected (FR-101).", []string{"G-8"}, fail("E_SCHEMA"), env))
	}
	// invalid-empty-footprint
	{
		c := newChain()
		s := intentStmt("make CSV parser streaming", []string{}, "")
		env, _ := c.stamp(s, principal)
		out = append(out, finish(c, "invalid-empty-footprint", "An intent with an empty footprint is rejected (E_FOOTPRINT_EMPTY collapses to schema rejection at the ledger).", []string{"G-8"}, fail("E_SCHEMA"), env))
	}
	// invalid-missing-edge
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		ghost := "sha256:" + sha256Hex("no such attempt")
		env, _ := c.stamp(claimStmt(i, ghost, producer(producerA), baseTree, candTree, nil), producerA)
		out = append(out, finish(c, "invalid-missing-edge", "A claim whose from edge targets an attempt not in the ledger is rejected (G-1).", []string{"G-1"}, fail("E_MISSING_EDGE"), env))
	}
	// invalid-self-verify
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptStmt(cl, producerA, "pass", "2026-12-02T10:15:00Z"), producerA)
		out = append(out, finish(c, "invalid-self-verify", "A receipt whose verifier identity equals the claim's producer identity is rejected with E_SELF_VERIFY (Article IV, G-2).", []string{"G-2"}, fail("E_SELF_VERIFY"), env))
	}
	// invalid-empty-claim
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(claimStmt(i, a, producer(producerA), baseTree, baseTree, nil), producerA)
		out = append(out, finish(c, "invalid-empty-claim", "A claim whose candidate tree equals its base tree is rejected (FR-305, G-1).", []string{"G-1"}, fail("E_EMPTY_CLAIM"), env))
	}
	// tampered-signature
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		env, _ := c.stamp(s, producerA)
		s["predicate"].(M)["created"] = "2026-09-03T10:11:00Z" // altered after signing
		env["payload"] = base64.StdEncoding.EncodeToString(canon(s))
		out = append(out, finish(c, "tampered-signature", "A payload altered after signing fails signature verification (NFR-03).", []string{"G-7"}, fail("E_BAD_SIGNATURE"), env))
	}
	// tampered-unsigned
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(claimStmt(i, a, producer(producerA), baseTree, candTree, nil), producerA)
		env["signatures"] = []M{}
		out = append(out, finish(c, "tampered-unsigned", "An envelope with no signatures is rejected (Article VII).", []string{"G-7"}, fail("E_UNSIGNED"), env))
	}
	// tampered-wrong-signer
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(claimStmt(i, a, producer(producerA), baseTree, candTree, nil), producerB)
		out = append(out, finish(c, "tampered-wrong-signer", "A claim signed by an identity other than its producer is rejected (D-10).", []string{"G-7"}, fail("E_BAD_SIGNATURE"), env))
	}
	// tampered-unknown-signer
	{
		c := newChain()
		env, _ := c.stamp(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), "user:stranger@example.com")
		delete(c.keys, "user:stranger@example.com")
		out = append(out, finish(c, "tampered-unknown-signer", "A node signed by a key the ledger does not know is rejected (Article VII).", []string{"G-7"}, fail("E_UNKNOWN_SIGNER"), env))
	}
	// chain-broken
	{
		c, _, _, cl := baseChain()
		s := receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z")
		s["predicate"].(M)["prev"] = "sha256:" + sha256Hex("not the head")
		env := envelopeOver(canon(s), verifierCI)
		c.keys[verifierCI] = pubB64(verifierCI)
		out = append(out, finish(c, "chain-broken", "A node whose prev is not the ledger head is rejected (G-7, NFR-03).", []string{"G-7"}, fail("E_CHAIN_BROKEN"), env))
	}
	// expired-evidence
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptStmt(cl, verifierCI, "pass", "2026-09-03T11:00:00Z"), verifierCI)
		out = append(out, finish(c, "expired-evidence", "A receipt whose evidence has expired is retained and reported as 'pass; evidence expired' (FR-408, Article III).", []string{"G-2"}, ok("pass; evidence expired"), env))
	}
	// stale-base
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), otherTree), producerA)
		cl := c.add(claimStmt(i, a, producer(producerA), otherTree, candTree, nil), producerA)
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		env, _ := c.stamp(admissionStmt(cl, []string{r}, false), principal)
		out = append(out, finish(c, "stale-base", "An admission for a claim whose base tree differs from the durable line's tree is rejected as stale (FR-504).", []string{"G-3"}, fail("E_STALE"), env))
	}
	// cyclic-supersedes
	{
		c, i, a, _ := baseChain()
		s := claimStmt(i, a, producer(producerA), baseTree, candTreeB, nil)
		// Forward reference: a claim cannot supersede a node that does not yet exist.
		// With content-addressed ids a real cycle is unconstructible (D-11); the
		// rejection of a dangling supersedes target is what keeps the graph acyclic.
		s["predicate"].(M)["supersedes"] = "sha256:" + sha256Hex("future claim")
		env, _ := c.stamp(s, producerA)
		out = append(out, finish(c, "cyclic-supersedes", "A supersedes edge to a node not yet in the ledger is rejected; acyclicity over supersedes, child_of, resumes and reverts follows (G-6).", []string{"G-6"}, fail("E_MISSING_EDGE"), env))
	}
	// self-parent intent
	{
		c := newChain()
		s := intentStmt("loop", []string{"src/**"}, "sha256:"+sha256Hex("myself"))
		env, _ := c.stamp(s, principal)
		out = append(out, finish(c, "cyclic-child-of", "An intent whose parent does not exist is rejected (G-6).", []string{"G-6"}, fail("E_MISSING_EDGE"), env))
	}
	// sibling-different-intent
	{
		c, _, _, cl := baseChain()
		i2 := c.add(intentStmt("unrelated goal", []string{"docs/**"}, ""), principal)
		a2 := c.add(attemptStmt(i2, producer(producerB), baseTree), producerB)
		env, _ := c.stamp(claimStmt(i2, a2, producer(producerB), baseTree, candTreeB, []string{cl}), producerB)
		out = append(out, finish(c, "sibling-different-intent", "A claim naming a sibling that serves a different intent is rejected (G-5).", []string{"G-5"}, fail("E_SIBLING_INTENT"), env))
	}
	// duplicate-admission
	{
		c, _, _, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		c.add(admissionStmt(cl, []string{r}, true), principal)
		second := admissionStmt(cl, []string{r}, true)
		second["predicate"].(M)["created"] = t5
		env, _ := c.stamp(second, principal)
		out = append(out, finish(c, "duplicate-admission", "A second admission for an already admitted claim is rejected (G-4).", []string{"G-4"}, fail("E_DUPLICATE_ADMISSION"), env))
	}
	// admission-receipt-mismatch
	{
		c, i, _, cl := baseChain()
		a2 := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		cl2 := c.add(claimStmt(i, a2, producer(producerB), baseTree, candTreeB, []string{cl}), producerB)
		r2 := c.add(receiptStmtFor(cl2, candTreeB, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		env, _ := c.stamp(admissionStmt(cl, []string{r2}, true), principal)
		out = append(out, finish(c, "admission-receipt-mismatch", "An admission whose satisfied_by names a receipt attesting a different claim is rejected (G-3).", []string{"G-3"}, fail("E_RECEIPT_MISMATCH"), env))
	}
	// admission-unknown-policy
	{
		c, _, _, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		env, _ := c.stamp(admissionStmt(cl, []string{r}, true), principal)
		out = append(out, finish(c, "admission-unknown-policy", "An admission citing a policy version the ledger has not recorded is rejected (G-3).", []string{"G-3"}, fail("E_MISSING_EDGE"), env))
	}
	// producer-mismatch (FR-206 single writer)
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(claimStmt(i, a, producer(producerB), baseTree, candTree, nil), producerB)
		out = append(out, finish(c, "producer-mismatch", "A claim whose producer differs from the attempt's producer is rejected; a second producer must open a child attempt (FR-206).", []string{"G-1"}, fail("E_PRODUCER_MISMATCH"), env))
	}
	// intent-closed
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		c.add(eventStmt("intent", i, 0, "jiv", "intent.close", 0), principal)
		env, _ := c.stamp(claimStmt(i, a, producer(producerA), baseTree, candTree, nil), producerA)
		out = append(out, finish(c, "intent-closed", "A claim against an explicitly closed intent is rejected (FR-105).", []string{"G-1"}, fail("E_INTENT_CLOSED"), env))
	}
	// event-unknown-action
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		env, _ := c.stamp(eventStmt("intent", i, 0, "jiv", "intent.reopen", 0), principal)
		out = append(out, finish(c, "event-unknown-action", "A state-change event with an action outside the closed set is rejected (D-14, state machines).", []string{"G-8"}, fail("E_SCHEMA"), env))
	}
	// digest-shape
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		s := attemptStmt(i, producer(producerA), baseTree)
		s["predicate"].(M)["base"] = M{"tree": baseTree}
		env, _ := c.stamp(s, producerA)
		out = append(out, finish(c, "digest-shape", "A bare-string digest is rejected; digests are {kind, value} pairs (Article VIII).", []string{"G-8"}, fail("E_SCHEMA"), env))
	}
	return out
}
