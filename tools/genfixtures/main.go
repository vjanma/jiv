// genfixtures writes the golden conformance fixtures (T-03, Article IX).
//
// It is deliberately independent of the jiv implementation: it imports
// nothing from internal/, derives its keys from fixed seeds, and carries its
// own canonical JSON encoder (sorted keys, integers and strings only, which
// is all the fixtures use). Fixtures describe what a conforming
// implementation must accept or reject; they are never copied from
// implementation output.
//
// Usage: go run ./tools/genfixtures [-out fixtures/conformance]
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

type M = map[string]any

// ---- canonical encoding (subset of RFC 8785 sufficient for fixtures) ----

func canon(v any) []byte {
	var b bytes.Buffer
	writeCanon(&b, v)
	return b.Bytes()
}

func writeCanon(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int:
		b.WriteString(strconv.Itoa(x))
	case string:
		enc := json.NewEncoder(b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(x)
		b.Truncate(b.Len() - 1) // drop trailing newline
	case []string:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanon(b, e)
		}
		b.WriteByte(']')
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanon(b, e)
		}
		b.WriteByte(']')
	case []M:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanon(b, e)
		}
		b.WriteByte(']')
	case M:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys) // fixture keys are ASCII, so byte order equals UTF-16 order
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanon(b, k)
			b.WriteByte(':')
			writeCanon(b, x[k])
		}
		b.WriteByte('}')
	default:
		panic(fmt.Sprintf("canon: unsupported type %T", v))
	}
}

// ---- keys and signing ----

func keyFor(identity string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("jiv-fixture-key:" + identity))
	return ed25519.NewKeyFromSeed(seed[:])
}

func pubB64(identity string) string {
	return base64.StdEncoding.EncodeToString(keyFor(identity).Public().(ed25519.PublicKey))
}

const payloadType = "application/vnd.in-toto+json"

func pae(t string, p []byte) []byte {
	return []byte(fmt.Sprintf("DSSEv1 %d %s %d %s", len(t), t, len(p), p))
}

func envelopeOver(payload []byte, signers ...string) M {
	sigs := []M{}
	for _, s := range signers {
		sig := ed25519.Sign(keyFor(s), pae(payloadType, payload))
		sigs = append(sigs, M{"keyid": s, "sig": base64.StdEncoding.EncodeToString(sig)})
	}
	return M{
		"payloadType": payloadType,
		"payload":     base64.StdEncoding.EncodeToString(payload),
		"signatures":  sigs,
	}
}

func nodeID(stmt M) string {
	sum := sha256.Sum256(canon(stmt))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func idDigestSet(id string) M { return M{"sha256": id[len("sha256:"):]} }

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ---- chain builder ----

type chain struct {
	head     string
	ledger   []M
	stmts    map[string]M
	keys     map[string]string
	signedBy map[string]string
}

func newChain() *chain {
	return &chain{stmts: map[string]M{}, keys: map[string]string{}, signedBy: map[string]string{}}
}

func (c *chain) prev() any {
	if c.head == "" {
		return nil
	}
	return c.head
}

// stamp sets prev and returns the envelope and id without appending.
func (c *chain) stamp(stmt M, signer string) (M, string) {
	stmt["predicate"].(M)["prev"] = c.prev()
	id := nodeID(stmt)
	c.keys[signer] = pubB64(signer)
	return envelopeOver(canon(stmt), signer), id
}

func (c *chain) add(stmt M, signer string) string {
	env, id := c.stamp(stmt, signer)
	c.ledger = append(c.ledger, env)
	c.stmts[id] = stmt
	c.signedBy[id] = signer
	c.head = id
	return id
}

// ---- identities and constants ----

const (
	principal  = "user:fixture@jiv.dev"
	producerA  = "agent:fixture/producer-a"
	producerB  = "agent:fixture/producer-b"
	verifierCI = "verifier:fixture/ci"
	secOwner   = "role:security-owner"
	now        = "2026-09-03T12:00:00Z"
	t0         = "2026-09-03T10:00:00Z"
	t1         = "2026-09-03T10:05:00Z"
	t2         = "2026-09-03T10:10:00Z"
	t3         = "2026-09-03T10:15:00Z"
	t4         = "2026-09-03T10:20:00Z"
	t5         = "2026-09-03T10:25:00Z"
	baseTree   = "1111111111111111111111111111111111111111"
	candTree   = "2222222222222222222222222222222222222222"
	candTreeB  = "3333333333333333333333333333333333333333"
	otherTree  = "4444444444444444444444444444444444444444"
	baseCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	mergeCmt   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func treeDigest(v string) M { return M{"kind": "git-tree-sha1", "value": v} }

func statement(kind string, subject []M, predicate M) M {
	return M{
		"_type":         "https://in-toto.io/Statement/v1",
		"subject":       subject,
		"predicateType": "https://jiv.dev/" + kind + "/v0",
		"predicate":     predicate,
	}
}

func producer(agent string) M {
	return M{
		"agent_id":       agent,
		"model_asserted": M{"family": "fixture-family-a", "id": "fixture-model-a", "version": "1"},
		"principal":      principal,
		"delegation":     []string{},
		"host":           M{"kind": "git-worktree", "locator": "../wt-a"},
	}
}

func intentStmt(goal string, footprint []string, parent string) M {
	p := M{
		"goal":      goal,
		"footprint": footprint,
		"external":  []string{"db:orders"},
		"principal": principal,
		"created":   t0,
	}
	if parent != "" {
		p["parent"] = parent
	}
	return statement("intent", []M{{"name": "goal", "digest": M{"sha256": sha256Hex(goal)}}}, p)
}

func attemptStmt(intentID string, prod M, base string) M {
	return statement("attempt",
		[]M{{"name": "base", "digest": M{"git-tree-sha1": base}}},
		M{
			"intent":   intentID,
			"producer": prod,
			"base":     M{"tree": treeDigest(base), "commit": M{"kind": "sha256", "value": sha256Hex(baseCommit)}},
			"created":  t1,
		})
}

func claimStmt(intentID, attemptID string, prod M, base, cand string, siblings []string) M {
	p := M{
		"intent": M{
			"id":          intentID,
			"goal_digest": M{"kind": "sha256", "value": sha256Hex("make CSV parser streaming")},
			"footprint":   []string{"src/parser/**"},
			"external":    []string{"db:orders"},
		},
		"base":     M{"tree": treeDigest(base), "commit": M{"kind": "sha256", "value": sha256Hex(baseCommit)}},
		"producer": prod,
		"attempt":  M{"id": attemptID, "coverage": "tree-only"},
		"authorship": []M{{
			"path":  "src/parser/reader.py",
			"hunks": []M{{"range": []any{1, 40}, "class": "unknown"}},
		}},
		"rationale": []M{{"kind": "assertion", "source": "producer-supplied", "blob": M{"kind": "sha256", "value": sha256Hex("rationale")}}},
		"siblings":  siblings,
		"fulfills":  true,
		"created":   t2,
	}
	if siblings == nil {
		p["siblings"] = []string{}
	}
	return statement("claim", []M{{"name": "candidate", "digest": M{"git-tree-sha1": cand}}}, p)
}

func receiptStmt(claimID, verifier, state, expires string) M {
	inputs := []M{{"name": "candidate", "digest": treeDigest(candTree)}}
	memo := sha256Hex("ci" + "1" + string(canon(inputs)))
	return statement("receipt",
		[]M{{"name": "claim", "digest": idDigestSet(claimID)}},
		M{
			"verifier": M{"id": verifier, "kind": "ci"},
			"check":    M{"id": "ci", "version": "1", "tier": 2, "inputs": inputs},
			"memo_key": memo,
			"policy":   M{"name": "default", "version": 0},
			"executions": []M{{
				"exec_id":  "exec-1",
				"started":  t3,
				"ended":    t3,
				"state":    state,
				"evidence": []M{{"kind": "sha256", "value": sha256Hex("log"), "media_type": "text/plain"}},
			}},
			"final_state": state,
			"issued":      t3,
			"expires":     expires,
			"nonce":       sha256Hex("nonce-" + claimID)[:32],
		})
}

func admissionStmt(claimID string, receipts []string, produced bool) M {
	p := M{
		"policy":       M{"name": "default", "version": 0, "tier": "standard"},
		"satisfied_by": receipts,
		"decision":     "admit",
		"mode":         "local",
		"created":      t4,
	}
	if produced {
		p["produced"] = M{"commit": M{"kind": "sha256", "value": sha256Hex(mergeCmt)}, "ref": "refs/heads/main", "mover": principal}
	}
	return statement("admission", []M{{"name": "claim", "digest": idDigestSet(claimID)}}, p)
}

func policyDoc() M {
	return M{
		"name": "default", "version": 0, "signed_by": secOwner,
		"tiers": []M{{
			"name":                      "standard",
			"require_check":             []M{{"check": "ci", "tier_cost": 2}},
			"require_distinct_verifier": M{"dimension": "identity"},
		}},
		"retry":  M{"max_inconclusive": 2},
		"expiry": M{"claim_tree_ttl": "30d", "evidence_ttl": "90d", "advice_lookback": "180d"},
	}
}

func policyNodeStmt() M {
	doc := policyDoc()
	return statement("policy",
		[]M{{"name": "policy", "digest": M{"sha256": hex.EncodeToString(sha256Of(canon(doc)))}}},
		M{"policy": doc, "created": t0})
}

func sha256Of(b []byte) []byte { s := sha256.Sum256(b); return s[:] }

func leaseStmt(intentID, path string) M {
	return statement("lease",
		[]M{{"name": "path", "digest": M{"sha256": sha256Hex(path)}}},
		M{"path_class": "**/schema.json", "path": path, "holder": intentID, "granted": t1, "expires": "2026-09-03T14:00:00Z"})
}

func eventStmt(kind, id string, seq int, tool, action string, exit any) M {
	return statement("event",
		[]M{{"name": kind, "digest": idDigestSet(id)}},
		M{"of": M{"kind": kind, "id": id}, "seq": seq, "at": t1, "tool": M{"name": tool}, "action": action, "exit": exit})
}

func revocationStmt(admissionID, revertClaimID string) M {
	return statement("revocation",
		[]M{{"name": "admission", "digest": idDigestSet(admissionID)}},
		M{
			"via":     revertClaimID,
			"reason":  "regression in production",
			"scope":   M{"covered": []string{"repository_filesystem"}, "excluded": []string{"db:orders"}, "unknown_external_effects": true},
			"created": t5,
		})
}

func auditStmt(target string, nodes []string) M {
	return statement("audit",
		[]M{{"name": "target", "digest": M{"sha256": sha256Hex(target)}}},
		M{"caller": principal, "target": target, "nodes": nodes, "at": t5, "result": M{"kind": "sha256", "value": sha256Hex("result")}})
}

// ---- fixtures ----

type fixture struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Invariants  []string `json:"invariants"`
	Expect      M        `json:"expect"`
	Keys        M        `json:"keys"`
	Now         string   `json:"now"`
	DurableTree M        `json:"durable_tree,omitempty"`
	Ledger      []M      `json:"ledger"`
	Input       M        `json:"input"`
}

func ok(status string) M {
	m := M{"ok": true}
	if status != "" {
		m["status"] = status
	}
	return m
}
func fail(code string) M { return M{"ok": false, "error": code} }

func finish(c *chain, name, desc string, inv []string, expect M, input M) fixture {
	keys := M{}
	for k, v := range c.keys {
		keys[k] = v
	}
	return fixture{Name: name, Description: desc, Invariants: inv, Expect: expect, Keys: keys, Now: now,
		DurableTree: treeDigest(baseTree), Ledger: c.ledger, Input: input}
}

// baseChain builds intent, attempt, claim and returns the chain plus ids.
func baseChain() (c *chain, intentID, attemptID, claimID string) {
	c = newChain()
	intentID = c.add(intentStmt("make CSV parser streaming", []string{"src/parser/**"}, ""), principal)
	attemptID = c.add(attemptStmt(intentID, producer(producerA), baseTree), producerA)
	claimID = c.add(claimStmt(intentID, attemptID, producer(producerA), baseTree, candTree, nil), producerA)
	return
}

func all() []fixture {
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
		r2 := c.add(receiptStmt(cl2, verifierCI, "pass", "2026-12-02T10:15:00Z"), verifierCI)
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

func main() {
	out := flag.String("out", "fixtures/conformance", "output directory")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		panic(err)
	}
	names := map[string]bool{}
	for _, f := range all() {
		if names[f.Name] {
			panic("duplicate fixture name " + f.Name)
		}
		names[f.Name] = true
		b, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile(filepath.Join(*out, f.Name+".json"), append(b, '\n'), 0o644); err != nil {
			panic(err)
		}
	}
	fmt.Printf("wrote %d fixtures to %s\n", len(names), *out)
}
