package chapters

import (
	"encoding/json"
	"fmt"
	"strings"
)

// graph.go is the graph-invariants + data-model chapter (spec chapters
// `design` and `datamodel`): the deepened G-invariant corpus, the state
// machines' legal and illegal transitions, and the data-model rules —
// closed fields, digest kinds (D-20), event of-semantics (D-06), and the
// NFR-06 size bounds.
//
// This file fixes the chapter pattern the later chapter files copy:

// Per-chapter builders. One file per spec chapter, one exported builder
// (Graph here) returning []fixture. Shared machinery — chains, statement
// builders, canonical encoding, finish — stays in gen.go; a chapter file
// only composes scenarios and declares requirements.

// Naming. Fixtures are named <area>-<behavior>, kebab-case, where the area
// is the rule under test: g1..g8 for the graph invariants, sm- for
// state-machine transitions, dm- for data-model rules. Names are unique
// across the whole corpus; the generator panics on a collision. One
// subdirectory exists: nonstatement/ holds the deliberately non-statement
// payloads (f.Dir routes the write there) — the frozen contract tests walk
// the corpus top level flat and skip subdirectories, so fixtures carrying
// no statement to validate stay out of their walk, while the conformance
// loaders read it recursively.

// Classes. Every chapter fixture carries a type — happy (the law accepts),
// boundary (the edge of a rule), adversarial (an attack on it) — set via
// typed(). The coverage bar (AC-3) spans the classes per requirement.

// Requirements. requirements[] lists the ids the fixture's law comes from —
// the fixture's own G-invariants first, then the FRs, articles and NFRs its
// description cites. The fixture-side mapping is the single machine-read
// source of truth: the coverage gate (jivaudit) and the COVERAGE.md matrix
// aggregate a row's fixture list from the corpus, never from the YAML row
// (whose fixtures: list stays empty). The requirements.yaml row-editing
// pattern: a chapter PR edits only the rows for the requirements its
// chapter owns — adding a default_note row only where a locked default
// overrides the spec's reading — and never touches another row, so parallel
// chapter PRs merge without colliding.

// Expected failures. A chapter fixture encodes the locked default's
// verdict. Graph-layer law is settled in Draft 0.2 and the code agrees
// with it, so this chapter declares no expected failures: every verdict
// here is the graph's own.

// typed classifies a fixture: happy, boundary or adversarial.
func typed(class string, f fixture) fixture {
	f.Type = class
	return f
}

// eventOfSize returns an attempt-event statement whose canonical encoding
// is exactly target bytes. The knobs are the event's schema-capped
// free-form fields (action, tool.name, tool.version); the re-measure at
// the end turns any drift between the generator's canonical encoder and
// the byte count the size rule measures into a generation-time panic.
func eventOfSize(prev, ofID string, target int) M {
	s := eventStmt("attempt", ofID, 0, "jiv", "write", 0)
	s["predicate"].(M)["prev"] = prev // stamp() re-sets the same prev; measure the final bytes
	pred := s["predicate"].(M)
	pred["tool"].(M)["version"] = "1" // widen the tool knob; version is schema-legal
	pad := target - len(canon(s))
	if pad < 0 {
		panic(fmt.Sprintf("eventOfSize: target %d below base size", target))
	}
	action := "write"
	if take := min(128-len(action), pad); take > 0 {
		action += strings.Repeat("x", take)
		pad -= take
	}
	pred["action"] = action
	if pad > 0 {
		tool := pred["tool"].(M)
		name := "jiv"
		if take := min(64-len(name), pad); take > 0 {
			name += strings.Repeat("x", take)
			pad -= take
		}
		tool["name"] = name
	}
	if pad > 0 {
		tool := pred["tool"].(M)
		ver := "1"
		if take := min(64-len(ver), pad); take > 0 {
			ver += strings.Repeat("x", take)
			pad -= take
		}
		tool["version"] = ver
	}
	if pad != 0 {
		panic("eventOfSize: knobs cannot reach the target")
	}
	if got := len(canon(s)); got != target {
		panic(fmt.Sprintf("eventOfSize: canonical size %d, want %d", got, target))
	}
	return s
}

// receiptOfSize returns a receipt statement whose canonical encoding is
// exactly target bytes: whole executions pad coarsely, the executions'
// exec_id strings (each schema-capped at 128) pad finely.
func receiptOfSize(prev, claimID, verifier string, target int) M {
	execs := []M{stdExec("pass")}
	build := func() M { return receiptExecsStmt(claimID, candTree, verifier, execs, "2026-12-02T10:15:00Z") }
	for len(canon(build()))+250 < target {
		e := stdExec("pass")
		e["exec_id"] = fmt.Sprintf("exec-%d", len(execs)+1)
		execs = append(execs, e)
	}
	stmt := build()
	stmt["predicate"].(M)["prev"] = prev // stamp() re-sets the same prev; measure the final bytes
	pad := target - len(canon(stmt))
	if pad < 0 {
		panic(fmt.Sprintf("receiptOfSize: target %d below base size", target))
	}
	for _, e := range execs {
		if pad == 0 {
			break
		}
		id := e["exec_id"].(string)
		if take := min(128-len(id), pad); take > 0 {
			e["exec_id"] = id + strings.Repeat("0", take)
			pad -= take
		}
	}
	if pad != 0 {
		panic("receiptOfSize: fine knobs cannot reach the target")
	}
	if got := len(canon(stmt)); got != target {
		panic(fmt.Sprintf("receiptOfSize: canonical size %d, want %d", got, target))
	}
	return stmt
}

// claimOfSize returns a claim statement whose canonical encoding is exactly
// target bytes: authorship entries pad coarsely, the last entry's path
// (schema-capped at 1024) pads finely.
func claimOfSize(prev, intentID, attemptID string, prod M, base, cand string, target int) M {
	s := claimStmt(intentID, attemptID, prod, base, cand, nil)
	s["predicate"].(M)["prev"] = prev // stamp() re-sets the same prev; measure the final bytes
	auth := s["predicate"].(M)["authorship"].([]M)
	item := func(path string) M {
		return M{"path": path, "hunks": []M{{"range": []any{1, 40}, "class": "unknown"}}}
	}
	for len(canon(s))+950 < target {
		auth = append(auth, item(fmt.Sprintf("src/gen/part-%04d.py", len(auth))))
		s["predicate"].(M)["authorship"] = auth
	}
	pad := target - len(canon(s))
	if pad < 0 {
		panic(fmt.Sprintf("claimOfSize: target %d below base size", target))
	}
	last := auth[len(auth)-1]
	p := last["path"].(string)
	take := min(1024-len(p), pad)
	if take < pad {
		panic("claimOfSize: fine knob cannot reach the target")
	}
	last["path"] = p + strings.Repeat("x", take)
	pad -= take
	if pad != 0 || len(canon(s)) != target {
		panic(fmt.Sprintf("claimOfSize: canonical size %d, want %d", len(canon(s)), target))
	}
	return s
}

// baseAttemptChain is baseChain's attempt-level prefix: intent + attempt,
// for fixtures whose node under test hangs off an attempt (events).
func baseAttemptChain() (c *chain, intentID, attemptID string) {
	c = newChain()
	intentID = c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
	attemptID = c.add(attemptStmt(intentID, producer(producerA), baseTree), producerA)
	return
}

// admittedChain is baseChain plus receipt, policy and admission: the
// prefix every fulfilled-intent and revocation fixture builds on.
func admittedChain() (c *chain, intentID, attemptID, claimID, receiptID string) {
	c, intentID, attemptID, claimID = baseChain()
	receiptID = c.add(receiptStmt(claimID, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
	c.add(policyNodeStmt(), secOwner)
	c.add(admissionStmt(claimID, []string{receiptID}, true), principal)
	return
}

// Graph builds the graph-invariants + data-model chapter's fixtures.
func Graph() []fixture {
	var out []fixture
	add := func(class, name, desc string, inv []string, expect M, c *chain, input M, extra ...string) {
		f := finish(c, name, desc, inv, expect, input)
		f.Requirements = append(append([]string{}, inv...), extra...)
		out = append(out, typed(class, f))
	}

	// ---- G-1: a claim's edges — one attempt serving one intent ----

	// g1-attempt-intent-mismatch
	{
		c, _, a1, _ := baseChain()
		i2 := c.add(intentStmt("an unrelated goal", []string{"docs/**"}, ""), principal)
		s := claimStmt(i2, a1, producer(producerA), baseTree, candTree, nil)
		env, _ := c.stamp(s, producerA)
		add("adversarial", "g1-attempt-intent-mismatch",
			"A claim serving intent i2 while its attempt serves i1 is rejected: the claim's one serves edge is the attempt's (G-1).",
			[]string{"G-1"}, fail("E_MISSING_EDGE"), c, env)
	}
	// g1-claim-from-intent-kind
	{
		c, i1, _, _ := baseChain()
		s := claimStmt(i1, i1, producer(producerA), baseTree, candTree, nil) // from names the intent
		env, _ := c.stamp(s, producerA)
		add("adversarial", "g1-claim-from-intent-kind",
			"A claim whose attempt edge names an intent node is rejected: the from edge resolves only to an attempt (closed edge set, G-1).",
			[]string{"G-1"}, fail("E_MISSING_EDGE"), c, env, "ART-VII")
	}
	// g1-serves-wrong-kind
	{
		c, _, a1, _ := baseChain()
		s := claimStmt(a1, a1, producer(producerA), baseTree, candTree, nil) // serves names the attempt
		env, _ := c.stamp(s, producerA)
		add("adversarial", "g1-serves-wrong-kind",
			"A claim whose intent edge names an attempt node is rejected: the serves edge resolves only to an intent (closed edge set, G-1).",
			[]string{"G-1"}, fail("E_MISSING_EDGE"), c, env, "ART-VII")
	}
	// g1-base-cand-different-kind
	{
		c, i1, a1, _ := baseChain()
		s := claimStmt(i1, a1, producer(producerA), baseTree, candTree, nil)
		s["subject"].([]M)[0]["digest"] = M{"git-tree-sha256": strings.Repeat("ab", 32)}
		env, _ := c.stamp(s, producerA)
		add("boundary", "g1-base-cand-different-kind",
			"A claim whose base and candidate digests differ in kind (git-tree-sha1 vs git-tree-sha256) is accepted: the empty-claim rule compares kind and value together (G-1, D-20's closed digest kinds).",
			[]string{"G-1"}, ok(""), c, env, "ART-VIII")
	}

	// ---- G-2: receipts attest real claims; no self-verification ----

	// g2-receipt-missing-claim
	{
		c, _, _, _ := baseChain()
		ghost := "sha256:" + sha256Hex("no such claim")
		env, _ := c.stamp(receiptStmt(ghost, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		add("adversarial", "g2-receipt-missing-claim",
			"A receipt attesting a claim the ledger has never recorded is rejected (G-2).",
			[]string{"G-2"}, fail("E_MISSING_EDGE"), c, env)
	}
	// g2-verifier-principal-not-producer
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptStmt(cl, principal, "pass", "2026-12-02T10:15:00Z"), principal)
		add("boundary", "g2-verifier-principal-not-producer",
			"A receipt whose verifier is the run's principal is accepted: the self-verification rule compares the verifier to the claim's producer agent identity, not to the principal (G-2, Article IV).",
			[]string{"G-2"}, ok(""), c, env)
	}
	// g2-receipt-verifier-kind-agent
	{
		c, _, _, cl := baseChain()
		r := receiptStmt(cl, "agent:fixture/verifier-1", "pass", "2026-12-02T10:15:00Z")
		r["predicate"].(M)["verifier"].(M)["kind"] = "agent"
		env, _ := c.stamp(r, "agent:fixture/verifier-1")
		add("boundary", "g2-receipt-verifier-kind-agent",
			"A receipt from a verifier of kind agent — a distinct agent identity verifying another agent's claim — is accepted; the closed verifier-kind set spans ci, static, agent and human (G-2).",
			[]string{"G-2", "G-8"}, ok(""), c, env)
	}

	// ---- G-3: admissions cite a current policy and their own receipts ----

	// g3-admission-empty-receipts
	{
		c, _, _, cl := baseChain()
		c.add(policyNodeStmt(), secOwner)
		env, _ := c.stamp(admissionStmt(cl, []string{}, true), principal)
		add("boundary", "g3-admission-empty-receipts",
			"An admission with an empty satisfied_by list is accepted at the graph layer: G-3's receipt rule is vacuous over an empty list, and receipt adequacy is the policy engine's verdict, not the graph's (G-3).",
			[]string{"G-3"}, ok(""), c, env)
	}
	// g3-admission-deny-decision
	{
		c, _, _, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := admissionStmt(cl, []string{r}, true)
		pred := ad["predicate"].(M)
		pred["decision"] = "deny"
		delete(pred, "produced")
		env, _ := c.stamp(ad, principal)
		add("boundary", "g3-admission-deny-decision",
			"A deny decision with no produced fields is accepted: a recorded denial carries the decision and the claim it denies, and only admit decisions carry produced state (G-3).",
			[]string{"G-3", "G-4"}, ok(""), c, env)
	}
	// g3-admission-wrong-kind-satisfied-by
	{
		c, _, _, cl := baseChain()
		c.add(policyNodeStmt(), secOwner)
		env, _ := c.stamp(admissionStmt(cl, []string{cl}, true), principal) // satisfied_by names the claim
		add("adversarial", "g3-admission-wrong-kind-satisfied-by",
			"An admission whose satisfied_by names the claim instead of a receipt is rejected: every satisfied_by edge resolves to a receipt (closed edge set, G-3).",
			[]string{"G-3"}, fail("E_MISSING_EDGE"), c, env, "ART-VII")
	}
	// g3-admission-mode-hosted
	{
		c, _, _, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := admissionStmt(cl, []string{r}, true)
		ad["predicate"].(M)["mode"] = "hosted"
		env, _ := c.stamp(ad, principal)
		add("boundary", "g3-admission-mode-hosted",
			"An admission recorded with mode hosted is accepted: the mode enum is the closed three-way set forge|local|hosted (D-07's recorded workaround, question Q1).",
			[]string{"G-3", "G-8"}, ok(""), c, env)
	}

	// ---- G-4: at most one admission per claim ----

	// g4-admissions-of-distinct-claims
	{
		c, i1, a1, cl := baseChain()
		// both claims exist before either admission: the first admission
		// fulfils the intent, and a claim created after that is E_INTENT_CLOSED.
		c2 := c.add(claimStmt(i1, a1, producer(producerA), baseTree, candTreeB, nil), producerA)
		r1 := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		r2 := c.add(receiptStmtFor(c2, candTreeB, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		c.add(admissionStmt(cl, []string{r1}, true), principal)
		env, _ := c.stamp(admissionStmt(c2, []string{r2}, true), principal)
		add("boundary", "g4-admissions-of-distinct-claims",
			"A second claim on the same attempt, separately admitted, is accepted: the at-most-one rule is per claim, not per attempt, intent or tree (G-4).",
			[]string{"G-4"}, ok(""), c, env)
	}
	// g4-re-admission-after-revocation
	{
		c, _, _, cl, r := admittedChain()
		ad := c.head
		ri := c.add(intentStmt("revoke: make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		ra := c.add(attemptStmt(ri, producer(producerA), candTree), producerA)
		revert := claimStmt(ri, ra, producer(producerA), candTree, baseTree, nil)
		revert["predicate"].(M)["reverts"] = cl
		rv := c.add(revert, producerA)
		c.add(revocationStmt(ad, rv), principal)
		env, _ := c.stamp(admissionStmt(cl, []string{r}, true), principal)
		add("adversarial", "g4-re-admission-after-revocation",
			"A second admission of a claim whose original admission was revoked is rejected: revocation does not vacate the original admission, and at most one admission per claim ever (G-4); re-admission goes through a new intent, claim and receipt.",
			[]string{"G-4"}, fail("E_DUPLICATE_ADMISSION"), c, env)
	}

	// ---- G-5: sibling edges are symmetric and same-intent ----

	// g5-sibling-wrong-kind
	{
		c, i1, a1, _ := baseChain()
		s := claimStmt(i1, a1, producer(producerA), baseTree, candTree, nil)
		s["predicate"].(M)["siblings"] = []string{a1} // sibling names an attempt
		env, _ := c.stamp(s, producerA)
		add("adversarial", "g5-sibling-wrong-kind",
			"A claim naming an attempt as its sibling is rejected: sibling edges resolve only to claims (closed edge set, G-5).",
			[]string{"G-5"}, fail("E_MISSING_EDGE"), c, env, "ART-VII")
	}
	// g5-sibling-dangling
	{
		c, i1, a1, _ := baseChain()
		s := claimStmt(i1, a1, producer(producerA), baseTree, candTree, nil)
		s["predicate"].(M)["siblings"] = []string{"sha256:" + sha256Hex("ghost sibling")}
		env, _ := c.stamp(s, producerA)
		add("adversarial", "g5-sibling-dangling",
			"A claim naming a sibling the ledger has never recorded is rejected (G-5).",
			[]string{"G-5"}, fail("E_MISSING_EDGE"), c, env)
	}
	// g5-sibling-chain
	{
		c, i1, _, cl := baseChain()
		a2 := c.add(attemptStmt(i1, producer(producerB), baseTree), producerB)
		b := c.add(claimStmt(i1, a2, producer(producerB), baseTree, candTreeB, []string{cl}), producerB)
		a3 := c.add(attemptStmt(i1, producer(producerA), baseTree), producerA)
		env, _ := c.stamp(claimStmt(i1, a3, producer(producerA), baseTree, otherTree, []string{b}), producerA)
		add("boundary", "g5-sibling-chain",
			"A third claim sibling to the second of an existing sibling pair is accepted: every recorded sibling edge is symmetric and same-intent, pairwise (G-5).",
			[]string{"G-5"}, ok(""), c, env)
	}

	// ---- G-6: the edge graph stays acyclic; dangling edges rejected ----

	// g6-resumes-happy
	{
		c, i1, _, cl := baseChain()
		a2 := attemptStmt(i1, producer(producerB), baseTree)
		a2["predicate"].(M)["resumes"] = cl
		env, _ := c.stamp(a2, producerB)
		add("happy", "g6-resumes-happy",
			"A new attempt resuming an existing claim is accepted: resumes edges resolve to claims (G-6).",
			[]string{"G-6"}, ok(""), c, env)
	}
	// g6-resumes-dangling
	{
		c, i1, _, _ := baseChain()
		a2 := attemptStmt(i1, producer(producerB), baseTree)
		a2["predicate"].(M)["resumes"] = "sha256:" + sha256Hex("no such claim")
		env, _ := c.stamp(a2, producerB)
		add("adversarial", "g6-resumes-dangling",
			"An attempt resuming a claim the ledger has never recorded is rejected (G-6).",
			[]string{"G-6"}, fail("E_MISSING_EDGE"), c, env)
	}
	// g6-supersedes-wrong-kind
	{
		c, i1, a1, _ := baseChain()
		s := claimStmt(i1, a1, producer(producerA), baseTree, candTreeB, nil)
		s["predicate"].(M)["supersedes"] = a1 // supersedes names an attempt
		env, _ := c.stamp(s, producerA)
		add("adversarial", "g6-supersedes-wrong-kind",
			"A claim whose supersedes edge names an attempt is rejected: supersedes resolves only to claims (closed edge set, G-6).",
			[]string{"G-6"}, fail("E_MISSING_EDGE"), c, env, "ART-VII")
	}
	// g6-supersedes-chain
	{
		c, i1, a1, cl := baseChain()
		s2 := claimStmt(i1, a1, producer(producerA), baseTree, candTreeB, nil)
		s2["predicate"].(M)["supersedes"] = cl
		cl2 := c.add(s2, producerA)
		s3 := claimStmt(i1, a1, producer(producerA), baseTree, otherTree, nil)
		s3["predicate"].(M)["supersedes"] = cl2
		env, _ := c.stamp(s3, producerA)
		add("boundary", "g6-supersedes-chain",
			"A claim superseding a claim that itself superseded another is accepted: a supersedes chain of recorded nodes is acyclic by construction (G-6).",
			[]string{"G-6"}, ok(""), c, env)
	}
	// g6-attempt-child-of
	{
		c, i1, a1, _ := baseChain()
		a2 := attemptStmt(i1, producer(producerB), baseTree)
		a2["predicate"].(M)["parent"] = a1
		env, _ := c.stamp(a2, producerB)
		add("happy", "g6-attempt-child-of",
			"An attempt naming an existing attempt as its parent is accepted: child_of edges resolve between attempts (G-6).",
			[]string{"G-6"}, ok(""), c, env)
	}

	// ---- G-7: the chain is unbroken over seeded prefixes ----

	// g7-chain-broken-over-seed
	{
		c := newChain()
		c.add(intentStmt("seed the conformance prefix", []string{"src/**"}, ""), principal)
		s := intentStmt("intend over a stale head", []string{"src/**"}, "")
		s["predicate"].(M)["prev"] = nil // chains onto nothing, as if the seed never happened
		c.keys[principal] = pubB64(principal)
		env := envelopeOver(canon(s), principal)
		add("adversarial", "g7-chain-broken-over-seed",
			"An input whose prev does not name the seeded head is rejected: the chain stays unbroken across the admin-seeded prefix (G-7, NFR-03).",
			[]string{"G-7"}, fail("E_CHAIN_BROKEN"), c, env, "NFR-03")
	}
	// g7-seeded-prefix-extended
	{
		c := newChain()
		first := c.add(intentStmt("seed the conformance prefix", []string{"src/**"}, ""), principal)
		c.add(intentStmt("extend the seeded chain", []string{"src/**"}, ""), principal)
		env, _ := c.stamp(intentStmt("open a child intent", []string{"src/**"}, first), principal)
		add("boundary", "g7-seeded-prefix-extended",
			"An intent chaining onto a two-envelope seeded prefix and naming the seeded genesis as its parent is accepted: chain continuity and edge resolution both cross the seeded boundary (G-7).",
			[]string{"G-7"}, ok(""), c, env, "FR-106")
	}

	// ---- G-8: schemas and fields are closed ----

	// dm-intent-unknown-field
	{
		c := newChain()
		s := intentStmt("make CSV parser streaming", []string{"src/**"}, "")
		s["predicate"].(M)["priority"] = "high"
		env, _ := c.stamp(s, principal)
		add("adversarial", "dm-intent-unknown-field",
			"An intent carrying a field outside its schema is rejected, not preserved: closed fields hold per node kind (G-8, Article XII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-XII")
	}
	// dm-attempt-unknown-field
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["notes"] = "unrecorded"
		env, _ := c.stamp(s, producerA)
		add("adversarial", "dm-attempt-unknown-field",
			"An attempt carrying a field outside its schema is rejected (G-8, Article XII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-XII")
	}
	// dm-receipt-unknown-field
	{
		c, _, _, cl := baseChain()
		r := receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z")
		r["predicate"].(M)["duration_ms"] = 1200
		env, _ := c.stamp(r, verifierCI)
		add("adversarial", "dm-receipt-unknown-field",
			"A receipt carrying a field outside its schema is rejected (G-8, Article XII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-XII")
	}
	// dm-admission-unknown-field
	{
		c, _, _, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := admissionStmt(cl, []string{r}, true)
		ad["predicate"].(M)["tier_override"] = "express"
		env, _ := c.stamp(ad, principal)
		add("adversarial", "dm-admission-unknown-field",
			"An admission carrying a field outside its schema is rejected (G-8, Article XII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-XII")
	}
	// dm-lease-unknown-field
	{
		c := newChain()
		i := c.add(intentStmt("bump schema", []string{"schema.json"}, ""), principal)
		l := leaseStmt(i, "schema.json")
		l["predicate"].(M)["priority"] = 3
		env, _ := c.stamp(l, principal)
		add("adversarial", "dm-lease-unknown-field",
			"A lease carrying a field outside its schema is rejected (G-8, Article XII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-XII")
	}
	// dm-revocation-unknown-field
	{
		c, _, _, cl, _ := admittedChain()
		ad := c.head
		ri := c.add(intentStmt("revoke: make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		ra := c.add(attemptStmt(ri, producer(producerA), candTree), producerA)
		revert := claimStmt(ri, ra, producer(producerA), candTree, baseTree, nil)
		revert["predicate"].(M)["reverts"] = cl
		rv := c.add(revert, producerA)
		rev := revocationStmt(ad, rv)
		rev["predicate"].(M)["irreversible"] = true
		env, _ := c.stamp(rev, principal)
		add("adversarial", "dm-revocation-unknown-field",
			"A revocation carrying a field outside its schema is rejected (G-8, Article XII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-XII")
	}
	// dm-producer-unknown-field
	{
		c, i1, _ := baseAttemptChain()
		p := producer(producerA)
		p["temperature"] = 1 // unknown field, and the encoder's int keeps canon() happy
		env, _ := c.stamp(attemptStmt(i1, p, baseTree), producerA)
		add("adversarial", "dm-producer-unknown-field",
			"A producer object carrying a field outside its schema is rejected: closed fields hold recursively, not just at the top level (G-8, Article XII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-XII")
	}
	// dm-of-unknown-field
	{
		c, _, a1 := baseAttemptChain()
		e := eventStmt("attempt", a1, 0, "jiv", "write", 0)
		e["predicate"].(M)["of"].(M)["seq"] = 0
		env, _ := c.stamp(e, producerA)
		add("adversarial", "dm-of-unknown-field",
			"An event's of object carrying a field outside its schema is rejected (G-8, Article XII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-XII")
	}
	// dm-event-of-kind-claim
	{
		c, _, _, cl := baseChain()
		e := eventStmt("claim", cl, 0, "jiv", "write", 0) // of-kind outside attempt|intent|lease
		env, _ := c.stamp(e, producerA)
		add("adversarial", "dm-event-of-kind-claim",
			"An event of a claim is rejected: the of-edge's kind is the closed set attempt, intent, lease (D-06) — claims carry no action evidence (G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env)
	}
	// dm-event-negative-seq
	{
		c, _, a1 := baseAttemptChain()
		env, _ := c.stamp(eventStmt("attempt", a1, -1, "jiv", "write", 0), producerA)
		add("boundary", "dm-event-negative-seq",
			"An event with a negative sequence number is rejected: event sequences count up from zero (G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env)
	}
	// dm-event-of-kind-mismatch
	{
		c, _, a1, _ := baseChain()
		e := eventStmt("lease", a1, 0, "jiv", "lease.release", 0) // kind lease, id an attempt
		env, _ := c.stamp(e, principal)
		add("adversarial", "dm-event-of-kind-mismatch",
			"A lease event whose of-id names an attempt is rejected: the of-edge's kind names the node kind it must resolve to (G-8).",
			[]string{"G-8"}, fail("E_MISSING_EDGE"), c, env, "ART-VII")
	}
	// dm-event-of-intent-mismatch
	{
		c, _, a1, _ := baseChain()
		e := eventStmt("intent", a1, 0, "jiv", "intent.close", 0) // kind intent, id an attempt
		env, _ := c.stamp(e, principal)
		add("adversarial", "dm-event-of-intent-mismatch",
			"An intent-close event naming an attempt id is rejected: the of-edge must resolve to an intent (G-8).",
			[]string{"G-8"}, fail("E_MISSING_EDGE"), c, env, "ART-VII")
	}
	// dm-producer-host-codex-cloud
	{
		c, i1, _ := baseAttemptChain()
		p := producer(producerA)
		p["host"] = M{"kind": "codex-cloud", "locator": "cloud:task-42"}
		env, _ := c.stamp(attemptStmt(i1, p, baseTree), producerA)
		add("boundary", "dm-producer-host-codex-cloud",
			"An attempt produced on the codex-cloud host kind is accepted at the envelope layer: the host-kind enum is the closed five-kind set (C-1); that no cloud adapter is registered yet is a verb-layer gap (T-61), invisible here.",
			[]string{"G-8"}, ok(""), c, env)
	}
	// dm-producer-host-unknown
	{
		c, i1, _ := baseAttemptChain()
		p := producer(producerA)
		p["host"] = M{"kind": "magic", "locator": "nowhere"}
		env, _ := c.stamp(attemptStmt(i1, p, baseTree), producerA)
		add("adversarial", "dm-producer-host-unknown",
			"An attempt whose producer host kind is outside the closed five-kind set is rejected (G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env)
	}
	// dm-coverage-unknown-value
	{
		c, i1, a1, _ := baseChain()
		s := claimStmt(i1, a1, producer(producerA), baseTree, candTree, nil)
		s["predicate"].(M)["attempt"].(M)["coverage"] = "everything"
		env, _ := c.stamp(s, producerA)
		add("boundary", "dm-coverage-unknown-value",
			"A claim whose coverage is outside the closed set events|partial|tree-only is rejected (G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env)
	}
	// dm-admission-decision-unknown
	{
		c, _, _, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := admissionStmt(cl, []string{r}, true)
		ad["predicate"].(M)["decision"] = "approve"
		env, _ := c.stamp(ad, principal)
		add("boundary", "dm-admission-decision-unknown",
			"An admission whose decision is outside the closed set admit|deny|route is rejected (G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env)
	}
	// dm-identity-pattern
	{
		c := newChain()
		s := intentStmt("make CSV parser streaming", []string{"src/**"}, "")
		s["predicate"].(M)["principal"] = "User Fixture"
		env, _ := c.stamp(s, principal)
		add("boundary", "dm-identity-pattern",
			"An intent whose principal is not a prefixed identity (prefix:local-part) is rejected: identities are pattern-constrained (G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env)
	}
	// dm-intent-footprint-empty
	{
		c := newChain()
		env, _ := c.stamp(intentStmt("make CSV parser streaming", []string{}, ""), principal)
		add("boundary", "dm-intent-footprint-empty",
			"An intent with an empty footprint is rejected: at least one glob (G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env)
	}
	// dm-intent-constraints-freeform
	{
		c := newChain()
		s := intentStmt("make CSV parser streaming", []string{"src/**"}, "")
		s["predicate"].(M)["constraints"] = M{"buffer_size": 8192, "encoding": "utf-8"}
		env, _ := c.stamp(s, principal)
		add("boundary", "dm-intent-constraints-freeform",
			"An intent carrying a free-form constraints object is accepted: constraints is the one open predicate field (FR-101's structured constraints), everything else is closed (G-8).",
			[]string{"G-8", "FR-101"}, ok(""), c, env)
	}
	// dm-non-canonical-payload
	{
		c := newChain()
		s := intentStmt("hold & pin the canonical form", []string{"src/**"}, "")
		nonCanon, _ := json.Marshal(s) // escapes & — not the canonical encoding
		c.keys[principal] = pubB64(principal)
		env := envelopeOver(nonCanon, principal)
		add("adversarial", "dm-non-canonical-payload",
			"An envelope whose payload is valid JSON but not the canonical encoding of its statement (HTML-escaped) is rejected: node ids and signatures bind to canonical bytes only (G-7, G-8).",
			[]string{"G-7", "G-8"}, fail("E_SCHEMA"), c, env)
	}
	// dm-non-json-payload lives in nonstatement/ (f.Dir routes the write):
	// its payload is deliberately not JSON, so it carries no statement for
	// the frozen contract tests' flat corpus walk to read (editing
	// contracts/ would need a freeze tag) while the graph still rejects it.
	{
		c := newChain()
		c.keys[principal] = pubB64(principal)
		env := envelopeOver([]byte("jiv conformance: this payload is not JSON."), principal)
		f := finish(c, "dm-non-json-payload",
			"An envelope whose payload does not parse as JSON is rejected even under a valid signature (G-7, G-8).",
			[]string{"G-7", "G-8"}, fail("E_SCHEMA"), env)
		f.Type = "adversarial"
		f.Requirements = []string{"G-7", "G-8"}
		f.Dir = "nonstatement"
		out = append(out, f)
	}
	// dm-payload-not-statement
	{
		c := newChain()
		c.keys[principal] = pubB64(principal)
		env := envelopeOver(canon(M{"hello": "world"}), principal)
		add("adversarial", "dm-payload-not-statement",
			"An envelope whose payload is canonical JSON but not an in-toto statement is rejected (G-7, G-8).",
			[]string{"G-7", "G-8"}, fail("E_SCHEMA"), c, env)
	}

	// ---- digest kinds (D-20's closed list, ART-VIII) ----

	// dm-digest-kind-sha256
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["tree"] = M{"kind": "sha256", "value": sha256Hex("tree")}
		env, _ := c.stamp(s, producerA)
		add("boundary", "dm-digest-kind-sha256",
			"An attempt whose base tree digest uses the plain sha256 kind is accepted: the digest-kind list is closed but not git-locked (D-20, ART-VIII).",
			[]string{"G-8"}, ok(""), c, env, "ART-VIII", "ART-II")
	}
	// dm-digest-kind-blake3
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["tree"] = M{"kind": "blake3", "value": sha256Hex("tree")}
		env, _ := c.stamp(s, producerA)
		add("boundary", "dm-digest-kind-blake3",
			"An attempt whose base tree digest uses the blake3 kind is accepted (D-20, ART-VIII).",
			[]string{"G-8"}, ok(""), c, env, "ART-VIII", "ART-II")
	}
	// dm-digest-commit-sha1
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["commit"] = M{"kind": "git-commit-sha1", "value": strings.Repeat("c", 40)}
		env, _ := c.stamp(s, producerA)
		add("boundary", "dm-digest-commit-sha1",
			"An attempt whose base commit digest uses the git-commit-sha1 kind is accepted: commit references are digest references, and the workaround kinds stand (D-20, ART-VIII).",
			[]string{"G-8"}, ok(""), c, env, "ART-VIII", "ART-II")
	}
	// dm-digest-commit-sha256
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["commit"] = M{"kind": "git-commit-sha256", "value": sha256Hex("commit")}
		env, _ := c.stamp(s, producerA)
		add("boundary", "dm-digest-commit-sha256",
			"An attempt whose base commit digest uses the git-commit-sha256 kind is accepted: commit references are digest references, and the workaround kinds stand (D-20, ART-VIII).",
			[]string{"G-8"}, ok(""), c, env, "ART-VIII", "ART-II")
	}
	// dm-digest-kind-unknown
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["tree"] = M{"kind": "md5", "value": sha256Hex("tree")}
		env, _ := c.stamp(s, producerA)
		add("adversarial", "dm-digest-kind-unknown",
			"An attempt whose base tree digest uses a kind outside the closed list is rejected (D-20, ART-VIII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-VIII", "ART-II")
	}
	// dm-digest-value-uppercase
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["tree"] = M{"kind": "git-tree-sha1", "value": strings.ToUpper(strings.Repeat("ab", 20))}
		env, _ := c.stamp(s, producerA)
		add("adversarial", "dm-digest-value-uppercase",
			"A digest value in uppercase hex is rejected: digest values are lowercase hex (ART-VIII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-VIII", "ART-II")
	}
	// dm-digest-value-short
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["tree"] = M{"kind": "git-tree-sha1", "value": baseTree[:39]}
		env, _ := c.stamp(s, producerA)
		add("boundary", "dm-digest-value-short",
			"A digest value one hex digit short of the minimum length is rejected (ART-VIII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-VIII", "ART-II")
	}
	// dm-digest-value-long
	{
		c, i1, _ := baseAttemptChain()
		s := attemptStmt(i1, producer(producerA), baseTree)
		s["predicate"].(M)["base"].(M)["tree"] = M{"kind": "git-tree-sha1", "value": strings.Repeat("a", 129)}
		env, _ := c.stamp(s, producerA)
		add("boundary", "dm-digest-value-long",
			"A digest value one hex digit over the maximum length is rejected (ART-VIII).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env, "ART-VIII", "ART-II")
	}

	// ---- NFR-06 size bounds: at-bound accepted, one byte over rejected ----

	// dm-size-event-at-bound
	{
		c, _, a1 := baseAttemptChain()
		env, _ := c.stamp(eventOfSize(a1, a1, 512), producerA)
		add("happy", "dm-size-event-at-bound",
			"An event whose canonical statement is exactly 512 bytes is accepted: NFR-06's event bound is a > limit, not >=.",
			[]string{"G-8"}, ok(""), c, env, "NFR-06")
	}
	// dm-size-event-over-bound
	{
		c, _, a1 := baseAttemptChain()
		env, _ := c.stamp(eventOfSize(a1, a1, 513), producerA)
		add("boundary", "dm-size-event-over-bound",
			"An event one byte over the 512-byte bound is rejected with E_SIZE (NFR-06).",
			[]string{"G-8"}, fail("E_SIZE"), c, env, "NFR-06")
	}
	// dm-size-receipt-at-bound
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptOfSize(cl, cl, verifierCI, 4096), verifierCI)
		add("happy", "dm-size-receipt-at-bound",
			"A receipt whose canonical statement is exactly 4096 bytes is accepted: the receipt bound is a > limit, not >=.",
			[]string{"G-8"}, ok(""), c, env, "NFR-06")
	}
	// dm-size-receipt-over-bound
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptOfSize(cl, cl, verifierCI, 4097), verifierCI)
		add("boundary", "dm-size-receipt-over-bound",
			"A receipt one byte over the 4096-byte bound is rejected with E_SIZE (NFR-06).",
			[]string{"G-8"}, fail("E_SIZE"), c, env, "NFR-06")
	}
	// dm-size-claim-at-bound
	{
		c, i1, a1, _ := baseChain()
		env, _ := c.stamp(claimOfSize(a1, i1, a1, producer(producerA), baseTree, candTree, 65536), producerA)
		add("happy", "dm-size-claim-at-bound",
			"A claim whose canonical statement is exactly 65536 bytes is accepted: the claim bound is a > limit, not >=.",
			[]string{"G-8"}, ok(""), c, env, "NFR-06")
	}
	// dm-size-claim-over-bound
	{
		c, i1, a1, _ := baseChain()
		env, _ := c.stamp(claimOfSize(a1, i1, a1, producer(producerA), baseTree, candTree, 65537), producerA)
		add("boundary", "dm-size-claim-over-bound",
			"A claim one byte over the 65536-byte bound is rejected with E_SIZE (NFR-06).",
			[]string{"G-8"}, fail("E_SIZE"), c, env, "NFR-06")
	}
	// dm-size-intent-goal-at-max
	{
		c := newChain()
		env, _ := c.stamp(intentStmt(strings.Repeat("x", 2000), []string{"src/**"}, ""), principal)
		add("happy", "dm-size-intent-goal-at-max",
			"An intent whose goal is exactly 2000 characters is accepted: the goal bound is a schema maxLength, not a ledger size (FR-101).",
			[]string{"G-8", "FR-101"}, ok(""), c, env)
	}
	// dm-size-intent-goal-over-max
	{
		c := newChain()
		env, _ := c.stamp(intentStmt(strings.Repeat("x", 2001), []string{"src/**"}, ""), principal)
		add("boundary", "dm-size-intent-goal-over-max",
			"An intent whose goal is one character over the 2000-character bound is rejected (FR-101).",
			[]string{"G-8", "FR-101"}, fail("E_SCHEMA"), c, env)
	}

	// ---- state machines: legal and illegal transitions ----

	// sm-intent-close-event
	{
		c, i1, _ := baseAttemptChain()
		env, _ := c.stamp(eventStmt("intent", i1, 0, "jiv", "intent.close", 0), principal)
		add("happy", "sm-intent-close-event",
			"An intent.close state-change event is accepted: closing an intent is a legal transition (D-14's closed state-event set, FR-105).",
			[]string{"G-8"}, ok(""), c, env, "FR-105")
	}
	// sm-intent-fulfilled-then-attempt
	{
		c, i1, _, _, _ := admittedChain()
		env, _ := c.stamp(attemptStmt(i1, producer(producerB), baseTree), producerB)
		add("adversarial", "sm-intent-fulfilled-then-attempt",
			"A new attempt against a fulfilled intent is rejected: a fulfilled intent accepts no new attempts, exactly like a closed one (FR-105).",
			[]string{"G-1"}, fail("E_INTENT_CLOSED"), c, env, "FR-105")
	}
	// sm-child-intent-parent-fulfilled
	{
		c, i1, _, _, _ := admittedChain()
		env, _ := c.stamp(intentStmt("child of a fulfilled intent", []string{"src/**"}, i1), principal)
		add("boundary", "sm-child-intent-parent-fulfilled",
			"A child intent whose parent intent is fulfilled is rejected: a parent's terminal state propagates to its children (FR-106).",
			[]string{"G-6"}, fail("E_PARENT_CLOSED"), c, env, "FR-106")
	}
	// sm-attempt-release-event
	{
		c, _, a1 := baseAttemptChain()
		env, _ := c.stamp(eventStmt("attempt", a1, 0, "jiv", "attempt.release", 0), producerA)
		add("happy", "sm-attempt-release-event",
			"An attempt.release state-change event signed by the attempt's producer is accepted: releasing an attempt is a legal transition (D-14).",
			[]string{"G-8"}, ok(""), c, env)
	}
	// sm-attempt-after-close
	{
		c, i1, _ := baseAttemptChain()
		c.add(eventStmt("intent", i1, 0, "jiv", "intent.close", 0), principal)
		env, _ := c.stamp(attemptStmt(i1, producer(producerA), baseTree), producerA)
		add("adversarial", "sm-attempt-after-close",
			"An attempt against an intent closed by an intent.close event is rejected (FR-105).",
			[]string{"G-1"}, fail("E_INTENT_CLOSED"), c, env, "FR-105")
	}
	// sm-claim-revert-transition
	{
		c, _, _, cl, _ := admittedChain()
		ri := c.add(intentStmt("revoke: make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
		ra := c.add(attemptStmt(ri, producer(producerA), candTree), producerA)
		revert := claimStmt(ri, ra, producer(producerA), candTree, baseTree, nil)
		revert["predicate"].(M)["reverts"] = cl
		env, _ := c.stamp(revert, producerA)
		add("happy", "sm-claim-revert-transition",
			"A revert claim — a claim carrying reverts over an admitted claim — is accepted: the revert transition into the claim's revoked path is legal (FR-601).",
			[]string{"G-6"}, ok(""), c, env, "FR-601")
	}
	// sm-claim-supersede-dangling
	{
		c, i1, a1, _ := baseChain()
		s := claimStmt(i1, a1, producer(producerA), baseTree, candTreeB, nil)
		s["predicate"].(M)["supersedes"] = "sha256:" + sha256Hex("no such claim")
		env, _ := c.stamp(s, producerA)
		add("adversarial", "sm-claim-supersede-dangling",
			"A claim superseding a claim the ledger has never recorded is rejected (G-6).",
			[]string{"G-6"}, fail("E_MISSING_EDGE"), c, env)
	}
	// sm-admission-route-decision
	{
		c, _, _, cl := baseChain()
		r := c.add(receiptStmt(cl, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
		c.add(policyNodeStmt(), secOwner)
		ad := admissionStmt(cl, []string{r}, false)
		pred := ad["predicate"].(M)
		pred["decision"] = "route"
		delete(pred, "produced")
		pred["route"] = M{"role": "human-review"}
		env, _ := c.stamp(ad, principal)
		add("happy", "sm-admission-route-decision",
			"A route decision carrying its route object is accepted: routing to a human is a legal admission decision, recorded without produced state (G-3; the route naming question Q6).",
			[]string{"G-3"}, ok(""), c, env)
	}
	// sm-lease-release-then-regrant
	{
		c := newChain()
		i1 := c.add(intentStmt("hold the schema", []string{"schema.json"}, ""), principal)
		l1 := c.add(leaseStmt(i1, "schema.json"), principal)
		c.add(eventStmt("lease", l1, 0, "jiv", "lease.release", 0), principal)
		i2 := c.add(intentStmt("edit the schema too", []string{"schema.json"}, ""), principal)
		env, _ := c.stamp(leaseStmt(i2, "schema.json"), principal)
		add("happy", "sm-lease-release-then-regrant",
			"After the holder releases the lease, another intent's lease on the same path is accepted: release is the legal transition that frees a path (FR-103).",
			[]string{"G-8"}, ok(""), c, env, "FR-103")
	}
	// sm-lease-expired-regrant
	{
		c := newChain()
		i1 := c.add(intentStmt("hold the schema", []string{"schema.json"}, ""), principal)
		l1 := leaseStmt(i1, "schema.json")
		l1["predicate"].(M)["expires"] = "2026-09-03T10:30:00Z" // before the fixture clock
		c.add(l1, principal)
		i2 := c.add(intentStmt("edit the schema too", []string{"schema.json"}, ""), principal)
		env, _ := c.stamp(leaseStmt(i2, "schema.json"), principal)
		add("boundary", "sm-lease-expired-regrant",
			"After a lease's expiry instant passes, another intent's lease on the same path is accepted: expiry frees a path without a state event (FR-103).",
			[]string{"G-8"}, ok(""), c, env, "FR-103")
	}
	// sm-lease-conflict-active
	{
		c := newChain()
		i1 := c.add(intentStmt("hold the schema", []string{"schema.json"}, ""), principal)
		c.add(leaseStmt(i1, "schema.json"), principal) // expires 14:00, after the clock
		i2 := c.add(intentStmt("edit the schema too", []string{"schema.json"}, ""), principal)
		env, _ := c.stamp(leaseStmt(i2, "schema.json"), principal)
		add("adversarial", "sm-lease-conflict-active",
			"A second intent's lease on a path with an active lease is rejected: at most one active lease per path (FR-103).",
			[]string{"G-8"}, fail("E_LEASE_HELD"), c, env, "FR-103")
	}
	// sm-lease-renewal
	{
		c := newChain()
		i1 := c.add(intentStmt("hold the schema", []string{"schema.json"}, ""), principal)
		l1 := c.add(leaseStmt(i1, "schema.json"), principal)
		l2 := leaseStmt(i1, "schema.json")
		l2["predicate"].(M)["renews"] = l1
		env, _ := c.stamp(l2, principal)
		add("happy", "sm-lease-renewal",
			"A lease renewing the holder's own active lease is accepted: renewal supersedes without a conflict (FR-103).",
			[]string{"G-8"}, ok(""), c, env, "FR-103")
	}
	// sm-lease-break-event
	{
		c := newChain()
		i1 := c.add(intentStmt("hold the schema", []string{"schema.json"}, ""), principal)
		l1 := c.add(leaseStmt(i1, "schema.json"), principal)
		c.add(eventStmt("lease", l1, 0, "jiv", "lease.break", 0), principal)
		i2 := c.add(intentStmt("edit the schema too", []string{"schema.json"}, ""), principal)
		env, _ := c.stamp(leaseStmt(i2, "schema.json"), principal)
		add("boundary", "sm-lease-break-event",
			"After a lease.break event, another intent's lease on the same path is accepted: a security owner's break is the legal transition that frees a held path (FR-103, D-14).",
			[]string{"G-8"}, ok(""), c, env, "FR-103")
	}
	// sm-lease-expire-event
	{
		c := newChain()
		i1 := c.add(intentStmt("hold the schema", []string{"schema.json"}, ""), principal)
		l1 := c.add(leaseStmt(i1, "schema.json"), principal)
		env, _ := c.stamp(eventStmt("lease", l1, 0, "jiv", "lease.expire", 0), principal)
		add("happy", "sm-lease-expire-event",
			"A lease.expire state-change event is accepted: expiry is a recorded transition, not only a clock comparison (D-14).",
			[]string{"G-8"}, ok(""), c, env, "FR-103")
	}
	// sm-receipt-timeout-state
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptStmt(cl, verifierCI, "timeout", "2026-12-02T10:15:00Z"), verifierCI)
		add("happy", "sm-receipt-timeout-state",
			"A receipt whose final state is timeout is accepted: timeout is a legal terminal state, retryable under policy (FR-405's states).",
			[]string{"G-8"}, ok(""), c, env)
	}
	// sm-receipt-permanent-failure
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptStmt(cl, verifierCI, "check-failure", "2026-12-02T10:15:00Z"), verifierCI)
		add("happy", "sm-receipt-permanent-failure",
			"A receipt whose final state is check-failure is accepted: a failed check is recorded, not hidden (FR-405's states).",
			[]string{"G-8"}, ok(""), c, env)
	}
	// sm-receipt-superseded-state
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptStmt(cl, verifierCI, "superseded", "2026-12-02T10:15:00Z"), verifierCI)
		add("happy", "sm-receipt-superseded-state",
			"A receipt whose final state is superseded is accepted: superseded is a recorded terminal state (the edge-case table's stale-check row).",
			[]string{"G-8"}, ok(""), c, env)
	}
	// sm-receipt-state-unknown
	{
		c, _, _, cl := baseChain()
		env, _ := c.stamp(receiptStmt(cl, verifierCI, "passed", "2026-12-02T10:15:00Z"), verifierCI)
		add("adversarial", "sm-receipt-state-unknown",
			"A receipt whose final state is outside the closed eight-state set is rejected (G-8).",
			[]string{"G-8"}, fail("E_SCHEMA"), c, env)
	}

	return out
}
