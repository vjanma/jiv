package chapters

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// constitution.go is the constitution chapter (spec chapter
// `constitution`): the twelve articles as fixtures. Ten articles are
// fixture-kind law and are enforced here; Articles IX (tests before code)
// and XI (benchmarking) are process-kind law — no fixture may map them
// (the chapter test pins that), and the coverage report's excluded section
// is where they appear.
//
// The chapter's one divergence from Draft 0.2 is Article XII: the locked
// default is capture-by-default, the draft's reading is an allowlist, and
// the binary implements the draft. The trace fixtures therefore expect
// acceptance and carry an expected_failure declaration naming the schema
// extension that will make the binary conform (suite spec Decision 2) —
// a red run against today's binary is a true positive, not a suite bug.

// declaredFailure builds the mandatory-reason expected-failure declaration.
func declaredFailure(reason, task string) *expFail {
	return &expFail{Reason: reason, Task: task}
}

// input finishes a statement into the fixture's input envelope exactly as
// stamp would have: prev set to the head (null for a genesis node, the
// corpus's canonical form), signed by the given identity. The signer's key
// lands in the fixture's keys via pubB64, matching stamp's registration.
func (c *chain) input(s M, signer string) M {
	s["predicate"].(M)["prev"] = c.prev()
	c.keys[signer] = pubB64(signer)
	return envelopeOver(canon(s), signer)
}

// admitPrefix appends receipt and policy to the chain — everything an
// admission needs except the admission itself, which the fixture presents
// as its input.
func admitPrefix(c *chain, claimID string) string {
	rc := c.add(receiptStmt(claimID, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
	c.add(policyNodeStmt(), secOwner)
	return rc
}

// policyNodeWith returns a policy statement whose document is doc: the
// subject digest is recomputed over the edited document, exactly as
// policyNodeStmt binds the original one. Genesis shape (prev null — the
// node schemas require the field even at genesis), like policyNodeStmt.
func policyNodeWith(doc M) M {
	s := policyNodeStmt()
	s["predicate"].(M)["policy"] = doc
	s["predicate"].(M)["prev"] = nil
	s["subject"] = []M{{"name": "policy", "digest": M{"sha256": hex.EncodeToString(sha256Of(canon(doc)))}}}
	return s
}

// Constitution builds the constitution chapter's fixtures: one behavior per
// article edge, named art<n>-<behavior>.
func Constitution() []fixture {
	out := []fixture{}
	reqs := map[string][]string{}
	add := func(f fixture, ids ...string) {
		reqs[f.Name] = ids
		out = append(out, f)
	}

	// ---- Article I: the ledger is authoritative; git is a projection ----

	// art1-admission-without-durable-projection: the ledger needs no git to
	// judge an admission — with no durable tree presented at all the
	// staleness consult is skipped, never invented.
	{
		c, _, _, cl := baseChain()
		rc := admitPrefix(c, cl)
		adm := admissionStmt(cl, []string{rc}, true)
		f := typed("happy", finish(c, "art1-admission-without-durable-projection",
			"An admission is judged from the ledger's own records: with no durable tree presented at all the staleness consult is skipped, never invented — git is a projection of the ledger, not a prerequisite for it (Article I).",
			[]string{"G-3"}, ok(""), c.input(adm, principal)))
		f.DurableTree = nil
		add(f, "ART-I", "G-3")
	}
	// art1-durable-tree-kind-mismatch-stale: the staleness compare is
	// kind-and-value — a projection read in a different digest scheme reads
	// as stale, not as authority.
	{
		c, _, _, cl := baseChain()
		rc := admitPrefix(c, cl)
		adm := admissionStmt(cl, []string{rc}, true)
		f := typed("boundary", finish(c, "art1-durable-tree-kind-mismatch-stale",
			"The durable line reports the claim's base tree under a different digest kind: the compare is kind-and-value, so a projection read in a foreign scheme reads as stale — never silently matched, never treated as authority (Article I, Article VIII).",
			[]string{"G-3"}, fail("E_STALE"), c.input(adm, principal)))
		f.DurableTree = M{"kind": "git-tree-sha256", "value": baseTree}
		add(f, "ART-I", "G-3", "ART-VIII")
	}
	// art1-produced-commit-recorded-not-read: the ledger records the
	// projection's address; it does not open git to check its content.
	{
		c, _, _, cl := baseChain()
		rc := admitPrefix(c, cl)
		adm := admissionStmt(cl, []string{rc}, true)
		adm["predicate"].(M)["produced"].(M)["commit"] = M{"kind": "git-commit-sha256", "value": strings.Repeat("ab", 32)}
		f := typed("boundary", finish(c, "art1-produced-commit-recorded-not-read",
			"The admission records the commit it produced as a store-agnostic digest reference, and the ledger never opens git to verify it: the ledger records the projection's address and moves on — auditing the projection's content is not a ledger behavior (Article I, Article II, Article VIII, D-20).",
			[]string{"G-3"}, ok(""), c.input(adm, principal)))
		add(f, "ART-I", "ART-II", "ART-VIII", "G-3")
	}
	// art1-durable-move-without-admission: the gate reads the projection's
	// head as it finds it; how git moved is git's business.
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerA), otherTree), producerA)
		cl := c.add(claimStmt(i, a, producer(producerA), otherTree, candTree, nil), producerA)
		rc := admitPrefix(c, cl)
		adm := admissionStmt(cl, []string{rc}, true)
		f := typed("adversarial", finish(c, "art1-durable-move-without-admission",
			"The durable line has moved to a tree no admission in the ledger produced, and a claim based on that tree is admitted: the gate reads the projection's head as it finds it and does not audit how git moved — the projection-confusion attack finds no ledger hook to exploit because the ledger never claims one (Article I).",
			[]string{"G-3"}, ok(""), c.input(adm, principal)))
		f.DurableTree = treeDigest(otherTree)
		add(f, "ART-I", "G-3")
	}

	// ---- Article II: jiv owns no source bytes ----

	// art2-candidate-tree-sha256: content is referenced by digest and kind,
	// and the kind may name a store jiv does not own.
	{
		c, i, a := baseAttemptChain()
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		s["subject"] = []M{{"name": "candidate", "digest": M{"git-tree-sha256": strings.Repeat("ab", 32)}}}
		f := typed("boundary", finish(c, "art2-candidate-tree-sha256",
			"The candidate is referenced by digest and kind — a sha256 tree store jiv does not own is as legal as a sha1 store: the ledger indexes content it never holds (Article II, Article VIII).",
			[]string{"G-1"}, ok(""), c.input(s, producerA)))
		add(f, "ART-II", "G-1", "ART-VIII")
	}
	// art2-ledger-carries-no-bytes: every content field is a reference —
	// the authorship lists paths, the rationale references a blob digest,
	// and no source byte travels in any node.
	{
		c, i, a := baseAttemptChain()
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		f := typed("happy", finish(c, "art2-ledger-carries-no-bytes",
			"The claim's authorship lists paths, its rationale references a blob digest, its edges are digests — the statement carries no source bytes, only store-agnostic references; the ledger indexes content it never holds (Article II).",
			[]string{"G-1"}, ok(""), c.input(s, producerA)))
		add(f, "ART-II", "G-1")
	}

	// ---- Article III: status names the policy and the evidence ----

	// art3-status-fresh-pass: absent expiry the status is the verification
	// state itself.
	{
		c, _, _, cl := baseChain()
		rc := receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z")
		f := typed("happy", finish(c, "art3-status-fresh-pass",
			"A fresh passing receipt reports plain pass — the degradation clause is caused by expiry alone; absent expiry the status is the verification state, citing the policy and the evidence that produced it (Article III).",
			[]string{"G-2"}, ok("pass"), c.input(rc, verifierCI)))
		add(f, "ART-III", "G-2")
	}
	// art3-status-degrades-on-expiry: the status names the state AND the
	// degradation.
	{
		c, _, _, cl := baseChain()
		rc := receiptStmt(cl, verifierCI, "timeout", "2026-09-03T11:00:00Z")
		f := typed("boundary", finish(c, "art3-status-degrades-on-expiry",
			"A receipt whose final state is timeout and whose expiry has passed reports \"timeout; evidence expired\": the status names the verification state and the degradation, never one instead of the other (Article III).",
			[]string{"G-2"}, ok("timeout; evidence expired"), c.input(rc, verifierCI)))
		add(f, "ART-III", "G-2")
	}
	// art3-admission-cites-policy-and-receipts: the recorded pair is the
	// citation.
	{
		c, _, _, cl := baseChain()
		rc := admitPrefix(c, cl)
		adm := admissionStmt(cl, []string{rc}, true)
		f := typed("boundary", finish(c, "art3-admission-cites-policy-and-receipts",
			"The admission record pairs the policy (name and version) with the receipts that satisfied it — the recorded pair is the data Article III requires: no prose, just the citation any reader can walk (Article III).",
			[]string{"G-3", "G-2"}, ok(""), c.input(adm, principal)))
		add(f, "ART-III", "G-3", "G-2")
	}

	// ---- Article IV: no claim verifies itself ----

	// art4-self-verify-rejected: a producer's receipt over its own claim is
	// refused by construction.
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a := c.add(attemptStmt(i, producer(producerB), baseTree), producerB)
		cl := c.add(claimStmt(i, a, producer(producerB), baseTree, candTree, nil), producerB)
		rc := receiptStmt(cl, producerB, "pass", "2026-12-02T10:15:00Z")
		f := typed("adversarial", finish(c, "art4-self-verify-rejected",
			"A receipt over a claim whose producer is the verifier's own identity is refused: E_SELF_VERIFY fires on the identity equality before any policy runs — a producer cannot verify itself regardless of how good its reasons are (Article IV).",
			[]string{"G-2"}, fail("E_SELF_VERIFY"), c.input(rc, producerB)))
		add(f, "ART-IV", "G-2")
	}
	// art4-identity-equality-exact: resemblance is not equality.
	{
		c, _, _, cl := baseChain()
		prodA2 := "agent:fixture/producer-a-2"
		rc := receiptStmt(cl, prodA2, "pass", "2026-12-02T10:15:00Z")
		f := typed("boundary", finish(c, "art4-identity-equality-exact",
			"A verifier one character from the producer is a different identity and the receipt stands: the independence rule compares identities exactly — prefix or substring resemblance does not taint it (Article IV).",
			[]string{"G-2"}, ok(""), c.input(rc, prodA2)))
		add(f, "ART-IV", "G-2")
	}
	// art4-policy-cannot-remove: the rejection is by construction, upstream
	// of policy evaluation.
	{
		c, _, _, cl := baseChain()
		doc := policyDoc()
		doc["tiers"].([]M)[0]["name"] = "self-verify-waived"
		c.add(policyNodeWith(doc), secOwner)
		rc := receiptStmt(cl, producerA, "pass", "2026-12-02T10:15:00Z")
		f := typed("adversarial", finish(c, "art4-policy-cannot-remove",
			"A self-verification arrives accompanied by a recorded policy that purports to waive the independence rule (a tier named for the waiver): the verifier's id equals the producer's and Article IV still fires — the law is by construction, upstream of policy evaluation, so no policy wording reaches it (Article IV).",
			[]string{"G-2"}, fail("E_SELF_VERIFY"), c.input(rc, producerA)))
		add(f, "ART-IV", "G-2")
	}
	// art4-distinct-agent-accepted: distinctness, not human-ness.
	{
		c, _, _, cl := baseChain()
		rc := receiptStmt(cl, producerB, "pass", "2026-12-02T10:15:00Z")
		f := typed("boundary", finish(c, "art4-distinct-agent-accepted",
			"A receipt from a second agent identity satisfies the independence rule: Article IV requires distinctness, not human-ness — stronger verifier rules are policy's business (and default@0 adds one).",
			[]string{"G-2"}, ok(""), c.input(rc, producerB)))
		add(f, "ART-IV", "G-2")
	}

	// ---- Article V: recorded records are never modified ----

	// art5-reappend-rejected: the write path accepts only bytes chaining to
	// the current head.
	{
		c, _, _, _, _ := admittedChain()
		genesis := intentStmt("make CSV parser streaming", []string{"src/parser/**"}, "")
		genesis["predicate"].(M)["prev"] = nil // the corpus's genesis form, byte-identical to the ledger's first node
		env := envelopeOver(canon(genesis), principal)
		f := typed("adversarial", finish(c, "art5-reappend-rejected",
			"The genesis intent, re-presented byte-for-byte once the chain has grown, is refused: recorded records are never modified, and the write path accepts only bytes chaining to the current head — re-adding history is modification (Article V, G-7).",
			[]string{"G-7"}, fail("E_CHAIN_BROKEN"), env))
		add(f, "ART-V", "G-7")
	}
	// art5-revocation-tombstone: reversal is a new node; the original
	// stands unmodified beside it.
	{
		c, _, _, cl2, _ := admittedChain()
		admID := c.head
		// the reversal rides a revert claim: a fresh intent and attempt (the
		// original intent closed when its claim was admitted), a new claim
		// carrying the reverts edge, and the revocation names it as via
		// (FR-601).
		i2 := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a2 := c.add(attemptStmt(i2, producer(producerA), baseTree), producerA)
		rc2 := claimStmt(i2, a2, producer(producerA), baseTree, candTreeB, nil)
		rc2["predicate"].(M)["reverts"] = cl2
		revClaim := c.add(rc2, producerA)
		rev := revocationStmt(admID, revClaim)
		f := typed("happy", finish(c, "art5-revocation-tombstone",
			"A revocation over an admitted claim is accepted and the original admission's record stands unmodified beside it: v0's tombstone is at reference granularity, recorded by new nodes — never by rewriting old ones (Article V).",
			[]string{"G-4"}, ok(""), c.input(rev, principal)))
		add(f, "ART-V", "G-4")
	}
	// art5-supersede-not-rewrite: correction is a new node.
	{
		c, i, a, _ := baseChain()
		s2 := claimStmt(i, a, producer(producerA), baseTree, candTreeB, nil)
		f := typed("boundary", finish(c, "art5-supersede-not-rewrite",
			"A superseding claim is a new node whose edge names the claim it replaces: correction appends — the superseded record stays exactly as it was first written (Article V, G-6).",
			[]string{"G-6"}, ok(""), c.input(s2, producerA)))
		add(f, "ART-V", "G-6")
	}

	// ---- Article VI: one action model, JSON in, JSON out ----

	// art6-json-in-json-out: the registry as the single definition.
	{
		c := newChain()
		c.keys[principal] = pubB64(principal) // the invocation's caller is the trust anchor
		f := finish(c, "art6-json-in-json-out",
			"An intend invocation through the action registry speaks JSON in and JSON out: every capability is defined once in the registry and the CLI, HTTP and agent-tool surfaces are delegates of that one model — this fixture drives the registry the way a second surface would (Article VI).",
			nil, M{"ok": true, "fields": M{"goal": "make CSV parser streaming"}}, nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "intend", "caller": principal, "in": M{"goal": "make CSV parser streaming", "footprint": []string{"src/parser/**"}}}
		add(f, "ART-VI")
	}
	// art6-unknown-input-field-rejected: no lenient surface to smuggle
	// through.
	{
		c := newChain()
		f := finish(c, "art6-unknown-input-field-rejected",
			"An intend invocation carrying an input field outside the verb's contract is refused with E_SCHEMA: the one model validates input identically on every surface — there is no lenient surface to smuggle through (Articles VI, VII).",
			nil, fail("E_SCHEMA"), nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "intend", "caller": principal, "in": M{"goal": "make CSV parser streaming", "priority": "high"}}
		add(f, "ART-VI", "ART-VII")
	}

	// ---- Article VII: fail closed, with named errors ----

	// art7-complete-pass-admitted: the positive edge — fail closed is a
	// default for missing evidence, not a veto on success.
	{
		c, _, _, cl := baseChain()
		rc := admitPrefix(c, cl)
		adm := admissionStmt(cl, []string{rc}, true)
		f := typed("happy", finish(c, "art7-complete-pass-admitted",
			"With every precondition present and every check passed, the admission happens: fail closed is a default for missing evidence and invalid inputs, not a veto on success (Article VII).",
			[]string{"G-3", "G-2"}, ok(""), c.input(adm, principal)))
		add(f, "ART-VII", "G-3", "G-2")
	}
	// art7-out-of-sequence-rejected: an out-of-sequence input is refused,
	// never applied best-effort.
	{
		c := newChain()
		i := c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		a1 := c.add(attemptStmt(i, producer(producerA), baseTree), producerA)
		s2 := attemptStmt(i, producer(producerA), baseTree)
		s2["predicate"].(M)["prev"] = i // names the genesis, not the head
		_ = a1
		f := typed("adversarial", finish(c, "art7-out-of-sequence-rejected",
			"A second attempt naming the genesis instead of the current head is refused with E_CHAIN_BROKEN: an out-of-sequence input is rejected with a named error, never applied best-effort onto the position it wishes it had (Article VII, G-7).",
			[]string{"G-7"}, fail("E_CHAIN_BROKEN"), envelopeOver(canon(s2), producerA)))
		add(f, "ART-VII", "G-7")
	}
	// art7-missing-precondition-rejected: a precondition-free input is
	// rejected with the missing edge named.
	{
		c, _, _ := baseAttemptChain()
		adm := admissionStmt("sha256:" + strings.Repeat("d", 64), []string{}, true)
		f := typed("adversarial", finish(c, "art7-missing-precondition-rejected",
			"An admission arrives for a claim the ledger does not hold: refused with the missing edge named (E_MISSING_EDGE) — a precondition-free input is rejected, never applied best-effort with the gap papered over (Article VII, G-3).",
			[]string{"G-3"}, fail("E_MISSING_EDGE"), c.input(adm, principal)))
		add(f, "ART-VII", "G-3")
	}
	// art7-no-best-effort-partial-input: malformed is refused wholesale;
	// the valid parts are not recorded with the invalid part dropped.
	{
		c, i, _ := baseAttemptChain()
		s := claimStmt(i, "sha256:" + strings.Repeat("e", 64), producer(producerA), baseTree, candTree, nil)
		f := typed("adversarial", finish(c, "art7-no-best-effort-partial-input",
			"A claim whose attempt edge dangles is refused wholesale: the resolvable edges are not recorded with the dangling one dropped — partial application is not a jiv behavior; the node either arrives complete or does not arrive (Article VII).",
			[]string{"G-1"}, fail("E_MISSING_EDGE"), c.input(s, producerA)))
		add(f, "ART-VII", "G-1")
	}
	// art7-envelope-payload-type: a valid statement in the wrong envelope
	// is still a refusal.
	{
		c := newChain()
		s := intentStmt("make CSV parser streaming", []string{"src/parser/**"}, "")
		env := envelopeOver(canon(s), principal)
		env["payloadType"] = "application/json"
		f := typed("adversarial", finish(c, "art7-envelope-payload-type",
			"An in-toto statement delivered under a foreign payload type is refused (E_BAD_SIGNATURE): the framing is part of the law — a valid statement in the wrong envelope is still a refusal, not a recovery opportunity (Article VII).",
			[]string{"G-7"}, fail("E_BAD_SIGNATURE"), env))
		add(f, "ART-VII", "G-7")
	}
	// art7-envelope-not-dsse: malformed framing is refused, not skipped or
	// best-effort parsed.
	{
		c := newChain()
		f := typed("adversarial", finish(c, "art7-envelope-not-dsse",
			"An envelope that is neither DSSE framing nor a statement — no payload type, no payload — is refused with a named error (E_BAD_SIGNATURE: unexpected payload type): the input is neither skipped silently nor best-effort parsed — fail closed with the defect named (Article VII).",
			[]string{"G-7"}, fail("E_BAD_SIGNATURE"), M{"signatures": []M{{"keyid": principal, "sig": "AAAA"}}}))
		f.Dir = "nonstatement"
		add(f, "ART-VII", "G-7")
	}

	// ---- Article VIII: every content reference is the pair (kind, value) ----

	// art8-kind-value-pair-required: a bare value is not a reference.
	{
		c, i, _ := baseAttemptChain()
		s := attemptStmt(i, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["tree"] = M{"value": baseTree}
		f := typed("adversarial", finish(c, "art8-kind-value-pair-required",
			"A base tree carried as a bare value without its kind is refused: every content reference is the pair (kind, value) — a value without a kind names nothing (Article VIII, G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c.input(s, producerA)))
		add(f, "ART-VIII", "G-8")
	}
	// art8-value-non-hex: the digest charset is hex.
	{
		c, i, a := baseAttemptChain()
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		s["subject"] = []M{{"name": "candidate", "digest": M{"git-tree-sha1": "g111111111111111111111111111111111111111"}}}
		f := typed("adversarial", finish(c, "art8-value-non-hex",
			"A digest value containing a non-hex character is refused: the value half of the pair is hex and nothing else — case is fixed, charset is fixed, and the schema does not negotiate (Article VIII, G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c.input(s, producerA)))
		add(f, "ART-VIII", "G-8")
	}
	// art8-value-at-min-length: the 40-hex floor, from the inside.
	{
		c, i, a := baseAttemptChain()
		s := claimStmt(i, a, producer(producerA), baseTree, "1234567890abcdef1234567890abcdef12345678", nil)
		f := typed("boundary", finish(c, "art8-value-at-min-length",
			"A sha1 tree digest sitting exactly at the 40-hex floor is accepted: the boundary of the digest law, from the inside (Article VIII, G-8).",
			[]string{"G-8"}, ok(""), c.input(s, producerA)))
		add(f, "ART-VIII", "G-8", "ART-II")
	}
	// art8-value-at-max-length: the 128-hex ceiling, from the inside.
	{
		c, i, a := baseAttemptChain()
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		s["subject"] = []M{{"name": "candidate", "digest": M{"blake3": strings.Repeat("ab", 32)}}}
		f := typed("boundary", finish(c, "art8-value-at-max-length",
			"A blake3 digest sitting exactly at its 64-hex length is accepted: the closed kind list reaches its widest legal value (Article VIII, G-8).",
			[]string{"G-8"}, ok(""), c.input(s, producerA)))
		add(f, "ART-VIII", "G-8", "ART-II")
	}

	// ---- Article X: small vocabulary, closed at eight verbs and ten rule kinds ----

	// art10-unknown-verb: a ninth verb does not exist.
	{
		c := newChain()
		f := finish(c, "art10-unknown-verb",
			"An invocation of a verb the registry does not define is refused with E_UNKNOWN_VERB: the verb vocabulary is closed at eight — a ninth verb is refused, not routed, guessed or tolerated (Article X, Article VI).",
			nil, fail("E_UNKNOWN_VERB"), nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "deploy", "caller": principal, "in": M{}}
		add(f, "ART-X", "ART-VI")
	}
	// art10-rule-kind-unknown: the rule vocabulary is closed at ten.
	{
		c := newChain()
		doc := policyDoc()
		doc["tiers"].([]M)[0]["require_vibes"] = []M{{"check": "vibes", "tier_cost": 1}}
		s := policyNodeWith(doc)
		c.keys[secOwner] = pubB64(secOwner)
		f := typed("adversarial", finish(c, "art10-rule-kind-unknown",
			"A policy tier carrying an eleventh rule kind is refused by the closed schema: the vocabulary of rules is closed at ten — new rules are new versions of the law, not extensions of it (Article X, G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), envelopeOver(canon(s), secOwner)))
		add(f, "ART-X", "G-8")
	}
	// art10-rule-kinds-complete: the vocabulary is complete at ten — six
// kinds live on the tier (classify, require_check, require_distinct_verifier,
// require_second_opinion, require_human, require_regeneration) and four on
// the document (retry, expiry, lease, deny).
	{
		c := newChain()
		doc := policyDoc()
		tier := doc["tiers"].([]M)[0]
		tier["classify"] = M{"paths": []string{"src/**"}}
		tier["require_second_opinion"] = M{"families_excluded": []string{}, "rubric": "safety"}
		tier["require_human"] = M{"role": "human-review"}
		tier["require_regeneration"] = M{"checks": []string{"ci"}}
		doc["deny"] = M{"paths": []string{".jiv/**"}}
		doc["lease"] = M{"paths": []string{"**/schema.json"}, "ttl": "2h"}
		s := policyNodeWith(doc)
		c.keys[secOwner] = pubB64(secOwner)
		f := typed("boundary", finish(c, "art10-rule-kinds-complete",
			"A policy document naming all ten rule kinds is accepted: the vocabulary is complete at ten — the boundary of the closed set, from the inside (Article X, G-8).",
			[]string{"G-8"}, ok(""), envelopeOver(canon(s), secOwner)))
		add(f, "ART-X", "G-8")
	}

	// ---- Article XII: session and reasoning traces captured by default ----

	// art12-intent-session-trace: the locked default accepts capture.
	{
		c := newChain()
		s := intentStmt("make CSV parser streaming", []string{"src/parser/**"}, "")
		s["predicate"].(M)["session"] = M{"transcript": "sha256:" + strings.Repeat("7", 64), "adapter": "git-worktree"}
		f := typed("happy", finish(c, "art12-intent-session-trace",
			"An intent carrying a session trace field is accepted: capture-by-default is the locked reading of Article XII — session traces are evidence of the work, recorded with the node that produced them. Today's binary enforces the draft's allowlist reading and rejects the field; the fixture is a declared expected failure naming the schema extension (QUESTIONS.md #2).",
			nil, ok(""), c.input(s, principal)))
		f.ExpectedFailure = declaredFailure(
			"the binary enforces the draft's allowlist reading of Article XII and rejects the session trace field with E_SCHEMA; capture-by-default is the locked default and needs the trace-field schema extension (research §4.7)",
			"jiv schema extension for session/reasoning traces — open question QUESTIONS.md #2, jiv work outside the suite's scope")
		add(f, "ART-XII")
	}
	// art12-claim-reasoning-trace: reasoning traces are the sharpest edge of
	// the capture boundary.
	{
		c, i, a := baseAttemptChain()
		s := claimStmt(i, a, producer(producerA), baseTree, candTree, nil)
		s["predicate"].(M)["reasoning"] = M{"summary": "sha256:" + strings.Repeat("8", 64), "turns": 12}
		f := typed("happy", finish(c, "art12-claim-reasoning-trace",
			"A claim carrying a reasoning trace field is accepted: reasoning traces are exactly the evidence capture-by-default exists to keep — today's binary rejects the field under the draft's allowlist reading; declared expected failure (QUESTIONS.md #2).",
			nil, ok(""), c.input(s, producerA)))
		f.ExpectedFailure = declaredFailure(
			"the binary enforces the draft's allowlist reading of Article XII and rejects the reasoning trace field with E_SCHEMA; capture-by-default is the locked default and needs the trace-field schema extension (research §4.7)",
			"jiv schema extension for session/reasoning traces — open question QUESTIONS.md #2, jiv work outside the suite's scope")
		add(f, "ART-XII")
	}
	// art12-event-trace-over-size: capture never suspends the size bounds —
	// bulk content is smuggled in by digest or not at all.
	{
		c, _, a := baseAttemptChain()
		s := eventStmt("attempt", a, 1, "jiv", "write", 0)
		s["predicate"].(M)["trace"] = strings.Repeat("x", 600)
		if len(canon(s)) <= 512 {
			panic(fmt.Sprintf("art12-event-trace-over-size: padded event is %d bytes, must exceed the 512-byte event bound", len(canon(s))))
		}
		f := typed("adversarial", finish(c, "art12-event-trace-over-size",
			"An event whose trace field carries bulk content pushing it past the 512-byte event bound is refused (E_SIZE): capture-by-default never suspends the size bounds — bulk content belongs in blobs by digest. Today's binary rejects the unknown trace field outright (E_SCHEMA) before the size rule can speak; declared expected failure (QUESTIONS.md #2, NFR-06).",
			[]string{}, fail("E_SIZE"), c.input(s, producerA)))
		f.ExpectedFailure = declaredFailure(
			"today's binary rejects the unknown trace field with E_SCHEMA (the draft's allowlist reading) before the size rule fires; under capture-by-default with the schema extension the verdict is E_SIZE — the size bound survives capture (NFR-06, research §4.7)",
			"jiv schema extension for session/reasoning traces — open question QUESTIONS.md #2, jiv work outside the suite's scope")
		add(f, "ART-XII", "NFR-06")
	}

	for i := range out {
		out[i].Requirements = append([]string{}, reqs[out[i].Name]...)
	}
	return out
}
