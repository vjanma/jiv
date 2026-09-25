// Package chapters holds the generator machinery shared by all chapter
// fixture builders, plus one file per spec chapter (design.go,
// constitution.go, ...). It is deliberately independent of the jiv
// implementation: it imports nothing from internal/, derives its keys from
// fixed seeds, and carries its own canonical JSON encoder (sorted keys,
// integers and strings only, a documented subset of RFC 8785 sufficient for
// fixtures).
//
// Usage: go run ./tools/genfixtures [-out fixtures/conformance]
package chapters

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

func (c *chain) addEnv(stmt M, signer string) (M, string) {
	env, id := c.stamp(stmt, signer)
	c.ledger = append(c.ledger, env)
	c.stmts[id] = stmt
	c.signedBy[id] = signer
	c.head = id
	return env, id
}

func (c *chain) add(stmt M, signer string) string {
	_, id := c.addEnv(stmt, signer)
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
			"base":     M{"tree": treeDigest(base), "commit": M{"kind": "git-commit-sha1", "value": baseCommit}},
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
		"base":     M{"tree": treeDigest(base), "commit": M{"kind": "git-commit-sha1", "value": baseCommit}},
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
	return receiptExecsStmt(claimID, candTree, verifier, []M{stdExec(state)}, expires)
}

// receiptStmtFor is receiptStmt for a claim whose candidate tree differs
// from the baseChain claim's: the receipt's whole-candidate input is the
// subject claim's own candidate (FR-402), so a receipt attests exactly the
// tree its claim names.
func receiptStmtFor(claimID, cand, verifier, state, expires string) M {
	return receiptExecsStmt(claimID, cand, verifier, []M{stdExec(state)}, expires)
}

// receiptExecsStmt is a receipt with a caller-supplied execution list; the
// final state is the last execution's.
func receiptExecsStmt(claimID, cand, verifier string, execs []M, expires string) M {
	inputs := []M{{"name": "candidate", "digest": treeDigest(cand)}}
	memo := sha256Hex("ci" + "1" + string(canon(inputs)))
	return statement("receipt",
		[]M{{"name": "claim", "digest": idDigestSet(claimID)}},
		M{
			"verifier":    M{"id": verifier, "kind": "ci"},
			"check":       M{"id": "ci", "version": "1", "tier": 2, "inputs": inputs},
			"memo_key":    memo,
			"policy":      M{"name": "default", "version": 0},
			"executions":  execs,
			"final_state": execs[len(execs)-1]["state"],
			"issued":      t3,
			"expires":     expires,
			"nonce":       sha256Hex("nonce-" + claimID)[:32],
		})
}

// stdExec is the single execution receiptStmt's fixtures carry.
func stdExec(state string) M {
	return M{
		"exec_id":  "exec-1",
		"started":  t3,
		"ended":    t3,
		"state":    state,
		"evidence": []M{{"kind": "sha256", "value": sha256Hex("log"), "media_type": "text/plain"}},
	}
}

// ciExec is one CI-wrapper execution with its own identity (T-32).
func ciExec(state, execID string) M {
	return M{
		"exec_id":  execID,
		"started":  t3,
		"ended":    t3,
		"state":    state,
		"evidence": []M{{"kind": "sha256", "value": sha256Hex("ci-result-" + execID), "media_type": "text/plain"}},
	}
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
		p["produced"] = M{"commit": M{"kind": "git-commit-sha1", "value": mergeCmt}, "ref": "refs/heads/main", "mover": principal}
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

// fixture is the D-09 shape extended with the requirements[] mapping. The
// mapping is the conformance suite's join between fixtures and the law:
// every fixture names the requirement ids it exercises. fileSet, when
// non-nil, declares a real file set whose git tree digest the generator
// baked into the fixture (the AC-7 self-test recomputes it).
type fixture struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Type         string   `json:"type,omitempty"`
	Requirements []string `json:"requirements"`
	Invariants   []string `json:"invariants"`
	Expect       M        `json:"expect"`
	Keys         M        `json:"keys"`
	Now          string   `json:"now"`
	DurableTree  M        `json:"durable_tree,omitempty"`
	Ledger       []M      `json:"ledger"`
	Input        M        `json:"input,omitempty"`
	// Dir routes the generated file to a subdirectory of the output
	// (generator-side only, never serialized): nonstatement/ holds
	// deliberately non-statement payloads the frozen contract tests'
	// flat corpus walk must not read — they carry no statement to
	// validate there, and editing contracts/ needs a freeze tag.
	Dir string `json:"-"`
	// Invocation is the verb-fixture field (type "verb"): a caller identity
	// plus a verb input, judged in-process — never a ledger envelope.
	Invocation M `json:"invocation,omitempty"`
	// ExpectedFailure declares (suite spec, Decision 2) that the fixture's
	// verdict follows a locked default today's binary cannot produce — an
	// implementation gap reported as expected_failure, never a suite bug.
	ExpectedFailure *expFail `json:"expected_failure,omitempty"`

	fileSet M
}

// expFail is the fixture-level expected-failure declaration: why the locked
// default's verdict is unreachable today and the jiv work that will close
// the gap. Both fields are mandatory (a declared failure without a reason
// is a suite bug in its own right).
type expFail struct {
	Reason string `json:"reason"`
	Task   string `json:"task"`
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

// gitTreeDigest computes the git tree digest a real repository would have
// for a flat file set (single directory level). Tree digests are
// content-addressed, so the value baked into a fixture at generation time
// is the value any conforming implementation must see after materializing
// the same bytes — the AC-7 self-test pins that equality.
func gitTreeDigest(files M) M {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var tree bytes.Buffer
	for _, n := range names {
		content := []byte(files[n].(string))
		blobSum := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(content))), content...))
		tree.WriteString(fmt.Sprintf("100644 %s\x00", n))
		tree.Write(blobSum[:])
	}
	treeBytes := tree.Bytes()
	sum := sha1.Sum(append([]byte(fmt.Sprintf("tree %d\x00", len(treeBytes))), treeBytes...))
	return M{"kind": "git-tree-sha1", "value": hex.EncodeToString(sum[:])}
}
