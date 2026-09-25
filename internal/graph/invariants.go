package graph

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
)

// stateEvents is the closed set of state-change actions (D-14).
var stateEvents = map[string]map[string]bool{
	"intent":  {"intent.close": true},
	"attempt": {"attempt.release": true},
	"lease":   {"lease.release": true, "lease.expire": true, "lease.break": true},
}

type extraIndex func(tx *sql.Tx, seq int64) error

func noExtra(*sql.Tx, int64) error { return nil }

// checkInvariants applies the per-kind rules (G-1..G-6, FR-105, FR-206,
// FR-305, FR-404, FR-504) and returns the edges and path index entries to
// record. It reads the ledger but writes nothing.
func (g *Graph) checkInvariants(ctx context.Context, n *Node) ([]edge, []string, extraIndex, error) {
	p := n.Predicate
	var edges []edge
	var paths []string
	extra := extraIndex(noExtra)
	add := func(rel, dst string) { edges = append(edges, edge{n.ID, rel, dst}) }

	switch n.Kind {
	case "intent":
		if !signedBy(n, p.str("principal")) {
			return nil, nil, nil, badSigner(n, p.str("principal"))
		}
		if parent := p.str("parent"); parent != "" {
			pn, err := g.getKind(ctx, parent, "intent", "child_of", n.ID)
			if err != nil {
				return nil, nil, nil, err
			}
			if st, _ := g.IntentState(ctx, pn.ID); st != "open" {
				return nil, nil, nil, errs.New("E_PARENT_CLOSED", "parent intent is not open", parent+" is "+st,
					"a child intent serves an open parent (FR-106)", "register the child under an open intent or omit --parent")
			}
			add("child_of", parent)
		}
		paths = append(paths, p.strs("footprint")...)

	case "attempt":
		prod := p.obj("producer")
		if !signedBy(n, prod.str("agent_id")) {
			return nil, nil, nil, badSigner(n, prod.str("agent_id"))
		}
		intent := p.str("intent")
		if _, err := g.getKind(ctx, intent, "intent", "serves", n.ID); err != nil {
			return nil, nil, nil, err
		}
		if err := g.requireIntentOpen(ctx, intent); err != nil {
			return nil, nil, nil, err
		}
		add("serves", intent)
		if parent := p.str("parent"); parent != "" {
			if _, err := g.getKind(ctx, parent, "attempt", "child_of", n.ID); err != nil {
				return nil, nil, nil, err
			}
			add("child_of", parent)
		}
		if r := p.str("resumes"); r != "" {
			if _, err := g.getKind(ctx, r, "claim", "resumes", n.ID); err != nil {
				return nil, nil, nil, err
			}
			add("resumes", r)
		}
		extra = identityIndex(n.ID, "producer", prod.str("agent_id"), "principal", prod.str("principal"))

	case "event":
		of := p.obj("of")
		target, err := g.getKind(ctx, of.str("id"), of.str("kind"), "of", n.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		if of.str("kind") == "attempt" {
			if want := target.Predicate.obj("producer").str("agent_id"); !signedBy(n, want) && !signedBy(n, target.Predicate.obj("producer").str("principal")) {
				return nil, nil, nil, badSigner(n, want)
			}
		} else if !stateEvents[of.str("kind")][p.str("action")] {
			return nil, nil, nil, errs.New("E_SCHEMA", "unknown state-change action", p.str("action"),
				"state changes are a closed set per entity (state machines; D-14)",
				"one of intent.close, attempt.release, lease.release, lease.expire, lease.break")
		}
		add("of", of.str("id"))

	case "claim":
		prod := p.obj("producer")
		if !signedBy(n, prod.str("agent_id")) {
			return nil, nil, nil, badSigner(n, prod.str("agent_id"))
		}
		attemptID := p.obj("attempt").str("id")
		att, err := g.getKind(ctx, attemptID, "attempt", "from", n.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		intentID := p.obj("intent").str("id")
		if _, err := g.getKind(ctx, intentID, "intent", "serves", n.ID); err != nil {
			return nil, nil, nil, err
		}
		if att.Predicate.str("intent") != intentID {
			return nil, nil, nil, errs.New("E_MISSING_EDGE", "claim's intent differs from its attempt's intent",
				fmt.Sprintf("claim serves %s, attempt serves %s", intentID, att.Predicate.str("intent")),
				"a claim has exactly one serves edge and it is the attempt's (G-1)", "claim against the attempt's intent")
		}
		if err := g.requireIntentOpen(ctx, intentID); err != nil {
			return nil, nil, nil, err
		}
		if want := att.Predicate.obj("producer").str("agent_id"); want != prod.str("agent_id") {
			return nil, nil, nil, errs.New("E_PRODUCER_MISMATCH", "claim producer is not the attempt's producer",
				fmt.Sprintf("claim by %s, attempt by %s", prod.str("agent_id"), want),
				"exactly one producer writes to an attempt; a second producer opens a child attempt with an immutable base (FR-206)",
				"jiv adopt --host <kind> --locator <path> --intent <id> --parent "+attemptID)
		}
		bk, bv := p.obj("base").digestOf("tree")
		cand, err := n.SubjectDigest()
		if err != nil {
			return nil, nil, nil, errs.New("E_SCHEMA", "candidate subject digest malformed", err.Error(), "", "")
		}
		if cand.Kind == bk && cand.Value == bv {
			return nil, nil, nil, errs.New("E_EMPTY_CLAIM", "candidate tree equals base tree",
				cand.String(), "a claim records a change; an identical tree is not one (FR-305, G-1)",
				"make a change in the attempt's workspace, then jiv claim again")
		}
		add("from", attemptID)
		add("serves", intentID)
		for _, sib := range p.strs("siblings") {
			sn, err := g.getKind(ctx, sib, "claim", "sibling_of", n.ID)
			if err != nil {
				return nil, nil, nil, err
			}
			if sn.Predicate.obj("intent").str("id") != intentID {
				return nil, nil, nil, errs.New("E_SIBLING_INTENT", "sibling serves a different intent",
					fmt.Sprintf("%s serves %s, this claim serves %s", sib, sn.Predicate.obj("intent").str("id"), intentID),
					"sibling_of is only between claims with the same serves target (G-5)", "list only claims for the same intent as siblings")
			}
			add("sibling_of", sib)
			edges = append(edges, edge{sib, "sibling_of", n.ID}) // symmetric (D-12)
		}
		for _, rel := range []string{"supersedes", "reverts"} {
			if t := p.str(rel); t != "" {
				if _, err := g.getKind(ctx, t, "claim", rel, n.ID); err != nil {
					return nil, nil, nil, err
				}
				add(rel, t)
			}
		}
		for _, a := range p.objs("authorship") {
			paths = append(paths, a.str("path"))
		}
		extra = identityIndex(n.ID, "producer", prod.str("agent_id"), "principal", prod.str("principal"))

	case "receipt":
		ver := p.obj("verifier")
		if !signedBy(n, ver.str("id")) {
			return nil, nil, nil, badSigner(n, ver.str("id"))
		}
		claimID := n.SubjectNodeID()
		cl, err := g.getKind(ctx, claimID, "claim", "attests", n.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		if producer := cl.Predicate.obj("producer").str("agent_id"); producer == ver.str("id") {
			return nil, nil, nil, errs.New("E_SELF_VERIFY", "verifier identity equals the claim's producer identity",
				ver.str("id"), "no producer verifies its own work; this is Article IV, enforced in code, not policy (FR-404, G-2)",
				"run the check under a verifier identity, for example jiv verify "+claimID+" (jiv signs receipts as verifier:shell/<check>)")
		}
		if err := checkMemoKey(p); err != nil {
			return nil, nil, nil, err
		}
		if err := checkWholeCandidateInput(p, cl); err != nil {
			return nil, nil, nil, err
		}
		add("attests", claimID)
		pol := p.obj("policy")
		if pid, _ := g.PolicyNode(ctx, pol.str("name"), int(pol.num("version"))); pid != "" {
			add("under", pid)
		}
		memoKey, final := p.str("memo_key"), p.str("final_state")
		extra = func(tx *sql.Tx, seq int64) error {
			if _, err := tx.Exec(`INSERT INTO memo (memo_key, receipt_id, final_state, claim_id, seq) VALUES (?, ?, ?, ?, ?)`, memoKey, n.ID, final, claimID, seq); err != nil {
				return errs.Internal(err)
			}
			return identityIndex(n.ID, "verifier", ver.str("id"), "", "")(tx, seq)
		}

	case "admission":
		claimID := n.SubjectNodeID()
		cl, err := g.getKind(ctx, claimID, "claim", "admits", n.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		pol := p.obj("policy")
		pid, err := g.PolicyNode(ctx, pol.str("name"), int(pol.num("version")))
		if err != nil {
			return nil, nil, nil, err
		}
		if pid == "" {
			return nil, nil, nil, errs.New("E_MISSING_EDGE", "admission cites a policy the ledger has not recorded",
				fmt.Sprintf("%s@%d", pol.str("name"), int(pol.num("version"))),
				"every admission cites a policy that was current at admission time (G-3)", "record the policy node before admitting")
		}
		add("under", pid)
		for _, rid := range p.strs("satisfied_by") {
			r, err := g.getKind(ctx, rid, "receipt", "satisfied_by", n.ID)
			if err != nil {
				return nil, nil, nil, err
			}
			if r.SubjectNodeID() != claimID {
				return nil, nil, nil, errs.New("E_RECEIPT_MISMATCH", "a satisfying receipt attests a different claim",
					fmt.Sprintf("receipt %s attests %s, admission is for %s", rid, r.SubjectNodeID(), claimID),
					"every receipt in satisfied_by attests the admitted claim (G-3)", "cite only receipts whose subject is this claim")
			}
			add("satisfied_by", rid)
		}
		if p.str("decision") == "admit" {
			if prior, _ := g.AdmissionFor(ctx, claimID); prior != nil {
				return nil, nil, nil, errs.New("E_DUPLICATE_ADMISSION", "claim already admitted", prior.ID,
					"at most one admission per claim (G-4)", "jiv why "+claimID+" shows the existing admission")
			}
			if g.dur != nil {
				dt, ok, err := g.dur(ctx)
				if err != nil {
					return nil, nil, nil, err
				}
				bk, bv := cl.Predicate.obj("base").digestOf("tree")
				if ok && (dt.Kind != bk || dt.Value != bv) {
					return nil, nil, nil, errs.New("E_STALE", "claim's base tree is not the durable line's tree",
						fmt.Sprintf("base %s:%s, durable %s", bk, bv, dt.String()),
						"verification is bound to the base; when the durable line moves the claim is stale and must be rebased and re-verified for checks whose inputs changed (FR-504, C-5)",
						"jiv adopt --from-claim "+claimID+" onto the current base, then claim and verify again")
				}
			}
		}
		add("admits", claimID)

	case "revocation":
		admID := n.SubjectNodeID()
		if _, err := g.getKind(ctx, admID, "admission", "revokes", n.ID); err != nil {
			return nil, nil, nil, err
		}
		via, err := g.getKind(ctx, p.str("via"), "claim", "via", n.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		if via.Predicate.str("reverts") == "" {
			return nil, nil, nil, errs.New("E_MISSING_EDGE", "revocation's via claim carries no reverts edge", via.ID,
				"a revocation reverses an admission through a revert claim (FR-601)", "")
		}
		add("revokes", admID)
		add("via", via.ID)

	case "lease":
		holder := p.str("holder")
		if _, err := g.getKind(ctx, holder, "intent", "held_by", n.ID); err != nil {
			return nil, nil, nil, err
		}
		if err := g.requireIntentOpen(ctx, holder); err != nil {
			return nil, nil, nil, err
		}
		if cur, _ := g.ActiveLease(ctx, p.str("path")); cur != nil && cur.Predicate.str("holder") != holder {
			return nil, nil, nil, errs.New("E_LEASE_HELD", "path is leased by another intent",
				fmt.Sprintf("%s held by %s until %s", p.str("path"), cur.Predicate.str("holder"), cur.Predicate.str("expires")),
				"at most one active lease per path (FR-103)", "wait for expiry, ask the holder to release, or have a security owner break it").
				With(map[string]any{"holder": cur.Predicate.str("holder"), "expires": cur.Predicate.str("expires"), "lease": cur.ID})
		}
		if r := p.str("renews"); r != "" {
			if _, err := g.getKind(ctx, r, "lease", "renews", n.ID); err != nil {
				return nil, nil, nil, err
			}
			add("renews", r)
		}
		add("held_by", holder)
		paths = append(paths, p.str("path"))

	case "policy-node":
		doc := p.obj("policy")
		if !signedBy(n, doc.str("signed_by")) {
			return nil, nil, nil, badSigner(n, doc.str("signed_by"))
		}
		if s := p.str("supersedes"); s != "" {
			if _, err := g.getKind(ctx, s, "policy-node", "supersedes", n.ID); err != nil {
				return nil, nil, nil, err
			}
			add("supersedes", s)
		}
		name, version := doc.str("name"), int(doc.num("version"))
		extra = func(tx *sql.Tx, seq int64) error {
			_, err := tx.Exec(`INSERT INTO policies (node_id, name, version, seq) VALUES (?, ?, ?, ?)`, n.ID, name, version, seq)
			if err != nil {
				return errs.Internal(err)
			}
			return nil
		}

	case "audit":
		for _, id := range p.strs("nodes") {
			add("queried", id)
		}
	}
	return edges, paths, extra, nil
}

func identityIndex(nodeID, role1, id1, role2, id2 string) extraIndex {
	return func(tx *sql.Tx, seq int64) error {
		for _, pair := range [][2]string{{role1, id1}, {role2, id2}} {
			if pair[0] == "" || pair[1] == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO identities (node_id, role, identity) VALUES (?, ?, ?)`, nodeID, pair[0], pair[1]); err != nil {
				return errs.Internal(err)
			}
		}
		return nil
	}
}

func (g *Graph) requireIntentOpen(ctx context.Context, intentID string) error {
	st, err := g.IntentState(ctx, intentID)
	if err != nil {
		return err
	}
	if st != "open" {
		return errs.New("E_INTENT_CLOSED", "intent is not open", intentID+" is "+st,
			"a closed or fulfilled intent accepts no new attempts or claims (FR-105)",
			"jiv intend \"<goal>\" --footprint <glob> to open a new intent")
	}
	return nil
}

// MemoKey computes sha256(check.id || check.version || JCS(inputs)) (receipt-v0).
func MemoKey(checkID, version string, inputs any) (string, error) {
	c, err := canon.Value(inputs)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256([]byte(checkID + version + string(c)))
	return hex.EncodeToString(h[:]), nil
}

func checkMemoKey(p jm) error {
	chk := p.obj("check")
	want, err := MemoKey(chk.str("id"), chk.str("version"), chk["inputs"])
	if err != nil {
		return errs.Internal(err)
	}
	if want != p.str("memo_key") {
		return errs.New("E_SCHEMA", "receipt memo_key does not match its check inputs",
			fmt.Sprintf("memo_key %s, computed %s", p.str("memo_key"), want),
			"memo_key = sha256(check.id || check.version || canonical(inputs)) so receipts are shared by content (FR-402)", "")
	}
	return nil
}

// checkWholeCandidateInput enforces the FR-402 whole-candidate invariant: a
// receipt whose declared inputs carry the whole candidate tree attests
// exactly its subject claim's candidate tree. A stale receipt — the shape a
// base move would otherwise reuse silently — is refused at the ledger.
func checkWholeCandidateInput(p jm, cl *Node) error {
	for _, in := range p.obj("check").objs("inputs") {
		if in.str("name") != "candidate" {
			continue
		}
		want, err := cl.SubjectDigest()
		if err != nil {
			return errs.Internal(err)
		}
		d := in.obj("digest")
		got := digest.Digest{Kind: d.str("kind"), Value: d.str("value")}
		if got != want {
			return errs.New("E_RECEIPT_MISMATCH", "receipt's whole-candidate input does not match its subject claim's candidate tree",
				fmt.Sprintf("receipt candidate %s, claim candidate %s", got, want),
				"a receipt attesting the whole candidate tree names exactly one candidate (FR-402); a base move changes the tree, so the old receipt cannot attest the rebased claim",
				"re-run jiv verify on the superseding claim so checks whose inputs changed produce fresh receipts")
		}
	}
	return nil
}

// ReceiptStatus renders a receipt's final state with the expiry overlay (FR-408).
func (g *Graph) ReceiptStatus(n *Node) string {
	st := n.Predicate.str("final_state")
	if exp, err := time.Parse(time.RFC3339Nano, n.Predicate.str("expires")); err == nil && !g.now().Before(exp) {
		return st + "; evidence expired"
	}
	return st
}
