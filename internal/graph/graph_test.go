package graph

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"jiv.dev/jiv/conformance"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/sign"
)

// The conformance suite is the primary test for T-12 (SC-06, Article IX).
func TestConformance(t *testing.T) {
	conformance.RunAll(t, FixtureChecker{})
}

func newGraph(t *testing.T) (*Graph, *sign.Keystore) {
	t.Helper()
	store, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ks, _ := sign.OpenKeystore(filepath.Join(t.TempDir(), "keys"))
	g, err := Open(store, Options{Keys: ks, Now: func() time.Time { return time.Date(2026, 9, 3, 12, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	return g, ks
}

func signer(t *testing.T, ks *sign.Keystore, id string) sign.Signer {
	t.Helper()
	s, err := ks.SignerFor(id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestWriteAndIndexes(t *testing.T) {
	ctx := context.Background()
	g, ks := newGraph(t)
	principal := signer(t, ks, "user:vj@example.com")
	agent := signer(t, ks, "agent:test/1")
	goal := digest.SHA256([]byte("goal"))
	intent, err := g.Write(ctx, principal, "intent", []map[string]any{SubjectOf("goal", goal)}, map[string]any{
		"goal": "goal", "footprint": []string{"src/**"}, "external": []string{}, "principal": "user:vj@example.com", "created": "2026-09-03T10:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := g.IntentState(ctx, intent.ID); st != "open" {
		t.Fatal(st)
	}
	base := digest.Digest{Kind: digest.KindGitTreeSHA1, Value: "1111111111111111111111111111111111111111"}
	cand := digest.Digest{Kind: digest.KindGitTreeSHA1, Value: "2222222222222222222222222222222222222222"}
	producer := map[string]any{"agent_id": "agent:test/1", "principal": "user:vj@example.com", "delegation": []string{}, "host": map[string]any{"kind": "git-worktree", "locator": "wt"}}
	attempt, err := g.Write(ctx, agent, "attempt", []map[string]any{SubjectOf("base", base)}, map[string]any{
		"intent": intent.ID, "producer": producer, "base": map[string]any{"tree": base}, "created": "2026-09-03T10:01:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	claimPred := func() map[string]any {
		return map[string]any{
			"intent":     map[string]any{"id": intent.ID, "goal_digest": goal, "footprint": []string{"src/**"}, "external": []string{}},
			"base":       map[string]any{"tree": base},
			"producer":   producer,
			"attempt":    map[string]any{"id": attempt.ID, "coverage": "tree-only"},
			"authorship": []map[string]any{{"path": "src/a.go", "hunks": []map[string]any{{"range": []int{1, 3}, "class": "unknown"}}}},
			"rationale":  []any{}, "siblings": []string{}, "fulfills": true, "created": "2026-09-03T10:02:00Z",
		}
	}
	claim, err := g.Write(ctx, agent, "claim", []map[string]any{SubjectOf("candidate", cand)}, claimPred())
	if err != nil {
		t.Fatal(err)
	}
	if paths, _ := g.ClaimsTouching(ctx, "src/a.go"); len(paths) != 1 || paths[0] != claim.ID {
		t.Fatalf("path index: %v", paths)
	}
	if st, _ := g.AttemptState(ctx, attempt.ID); st != "claimed" {
		t.Fatal(st)
	}
	if st, _ := g.ClaimState(ctx, claim.ID); st != "recorded" {
		t.Fatal(st)
	}
	// Same producer, same attempt, a second claim: superseded state derives.
	p2 := claimPred()
	p2["supersedes"] = claim.ID
	p2["created"] = "2026-09-03T10:03:00Z"
	cand2 := digest.Digest{Kind: digest.KindGitTreeSHA1, Value: "3333333333333333333333333333333333333333"}
	claim2, err := g.Write(ctx, agent, "claim", []map[string]any{SubjectOf("candidate", cand2)}, p2)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := g.ClaimState(ctx, claim.ID); st != "superseded" {
		t.Fatal(st)
	}
	// Self-verify is rejected in code (Article IV).
	inputs := []map[string]any{{"name": "candidate", "digest": cand2}}
	memo, _ := MemoKey("ci", "1", inputs)
	receipt := func(verifier string) map[string]any {
		return map[string]any{
			"verifier": map[string]any{"id": verifier, "kind": "ci"},
			"check":    map[string]any{"id": "ci", "version": "1", "tier": 2, "inputs": inputs},
			"memo_key": memo, "policy": map[string]any{"name": "default", "version": 0},
			"executions":  []map[string]any{{"exec_id": "e1", "started": "2026-09-03T10:04:00Z", "ended": "2026-09-03T10:05:00Z", "state": "pass", "evidence": []any{}}},
			"final_state": "pass", "issued": "2026-09-03T10:05:00Z", "expires": "2026-12-03T10:05:00Z", "nonce": "0123456789abcdef0123456789abcdef",
		}
	}
	if _, err := g.Write(ctx, agent, "receipt", []map[string]any{SubjectOfNode("claim", claim2.ID)}, receipt("agent:test/1")); !errs.Is(err, "E_SELF_VERIFY") {
		t.Fatalf("want E_SELF_VERIFY, got %v", err)
	}
	ver := signer(t, ks, "verifier:shell/ci")
	r, err := g.Write(ctx, ver, "receipt", []map[string]any{SubjectOfNode("claim", claim2.ID)}, receipt("verifier:shell/ci"))
	if err != nil {
		t.Fatal(err)
	}
	hit, err := g.MemoHit(ctx, memo)
	if err != nil || hit == nil || hit.ID != r.ID {
		t.Fatalf("memo index: %v %v", hit, err)
	}
	if err := g.Store().Verify(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestOversizeEventRejected(t *testing.T) {
	ctx := context.Background()
	g, ks := newGraph(t)
	principal := signer(t, ks, "user:vj@example.com")
	intent, err := g.Write(ctx, principal, "intent", []map[string]any{SubjectOf("goal", digest.SHA256([]byte("g")))}, map[string]any{
		"goal": "g", "footprint": []string{"src/**"}, "external": []string{}, "principal": "user:vj@example.com", "created": "2026-09-03T10:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 600)
	for i := range big {
		big[i] = 'x'
	}
	_, err = g.Write(ctx, principal, "event", []map[string]any{SubjectOfNode("intent", intent.ID)}, map[string]any{
		"of": map[string]any{"kind": "intent", "id": intent.ID}, "seq": 0, "at": "2026-09-03T10:00:00Z",
		"tool": map[string]any{"name": "jiv"}, "action": "intent.close", "exit": string(big[:60]),
	})
	if err == nil {
		t.Fatal("expected rejection of a long exit string via schema")
	}
}
