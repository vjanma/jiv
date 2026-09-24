package verbs

// The claude-code adapter through the real verbs (T-23): recorded sessions
// from fixtures/claude-code replayed into a linked worktree of the ledger's
// repository — sidecar capture, adopt, claim — asserting the coverage class,
// gap intervals and per-path authorship the spec requires (FR-204, FR-304,
// Article XII).

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"jiv.dev/jiv/fixtures"
	"jiv.dev/jiv/internal/host"
	"jiv.dev/jiv/internal/repo"
)

func newHarnessIn(t *testing.T, dir string) *harness {
	t.Helper()
	t.Setenv("JIV_PRINCIPAL", "user:vj@example.com")
	r, _, err := repo.Init(dir, repo.InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return &harness{t: t, dir: dir, repo: r}
}

func materializeBase(t *testing.T, tree fixtures.SessionTree) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	for _, f := range tree.Files {
		p := filepath.Join(dir, f.Path)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(f.Content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "recorded base")
	return dir
}

func replayInvocation(t *testing.T, ws string, inv fixtures.SessionInvocation) {
	t.Helper()
	if inv.Apply != nil {
		p := filepath.Join(ws, inv.Apply.Path)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(inv.Apply.Content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if inv.Hook == "" {
		return // the tool effect with no hook delivery: exactly the gap
	}
	t.Setenv("JIV_NOW", inv.At)
	if err := host.CaptureHook(bytes.NewReader(inv.Payload), ws); err != nil {
		t.Fatalf("replay %s at %s: %v", inv.Hook, inv.At, err)
	}
}

// replayClaim runs the whole M1 slice over one recorded session: ledger in
// the recorded base repository, workspace as a linked worktree, adopt where
// the recording places it, claim at the end.
func replayClaim(t *testing.T, name string) (*harness, fixtures.SessionFixture, map[string]any, map[string]any) {
	t.Helper()
	fix, err := fixtures.ParseSessionFS(fixtures.ClaudeCodeFS, name)
	if err != nil {
		t.Fatal(err)
	}
	repoDir := materializeBase(t, fix.Base)
	h := newHarnessIn(t, repoDir)
	ws := filepath.Join(filepath.Dir(repoDir), "ws-cc")
	git(t, repoDir, "worktree", "add", "--detach", ws, "HEAD")

	intent := h.must("intend", IntendIn{Goal: "recorded session " + fix.Session.ID, Footprint: []string{"src/**"}})
	I := intent["intent"].(string)

	adopt := map[string]any(nil)
	adoptAt := len(fix.Invocations)
	if fix.AdoptAfter != nil {
		adoptAt = *fix.AdoptAfter + 1
	}
	for i, inv := range fix.Invocations {
		if i == adoptAt {
			adopt = h.must("adopt", AdoptIn{Host: "claude-code", Locator: ws, Intent: I})
		}
		replayInvocation(t, ws, inv)
	}
	if adopt == nil {
		adopt = h.must("adopt", AdoptIn{Host: "claude-code", Locator: ws, Intent: I})
	}
	claim := h.must("claim", ClaimIn{Attempt: adopt["attempt"].(string), Fulfills: true, Rationale: "synthetic recorded session"})
	return h, fix, adopt, claim
}

func claimNodeAttempt(t *testing.T, h *harness, claimID string) map[string]any {
	t.Helper()
	node, err := h.repo.Graph.Get(context.Background(), claimID)
	if err != nil {
		t.Fatal(err)
	}
	pred, ok := node.Pred()["attempt"].(map[string]any)
	if !ok {
		t.Fatalf("claim %s predicate has no attempt: %v", claimID, node.Pred())
	}
	return pred
}

func TestClaudeCodeClaimCoverageGap(t *testing.T) {
	h, fix, adopt, claim := replayClaim(t, "claude-code/coverage-gap.json")
	exp := fix.Provenance.Expectations

	// Adopt ran before any tool event: its capture state is tree-only.
	if adopt["coverage"] != "tree-only" {
		t.Fatalf("adopt coverage = %v, want tree-only", adopt["coverage"])
	}

	if claim["coverage"] != exp.Coverage {
		t.Fatalf("claim coverage = %v, recording expects %q", claim["coverage"], exp.Coverage)
	}
	if claim["authorship"] != "mixed (partial)" {
		t.Fatalf("authorship = %v, want mixed (partial)", claim["authorship"])
	}

	// The ledger record carries the gap intervals: the frozen OpenAPI keeps
	// the claim output to its recorded shape, the node is the record.
	pred := claimNodeAttempt(t, h, claim["claim"].(string))
	if pred["coverage"] != "partial" {
		t.Fatalf("node attempt coverage = %v", pred["coverage"])
	}
	rawGaps, ok := pred["gaps"].([]any)
	if !ok || len(rawGaps) != len(exp.Gaps) {
		t.Fatalf("node attempt gaps = %v, want %v", pred["gaps"], exp.Gaps)
	}
	interval, ok := rawGaps[0].([]any)
	if !ok || len(interval) != 2 || interval[0] != exp.Gaps[0][0] || interval[1] != exp.Gaps[0][1] {
		t.Fatalf("node gap interval = %v, want %v", interval, exp.Gaps[0])
	}
}

func TestClaudeCodeClaimFullSession(t *testing.T) {
	h, fix, _, claim := replayClaim(t, "claude-code/full-session.json")
	exp := fix.Provenance.Expectations
	if claim["coverage"] != "events" {
		t.Fatalf("claim coverage = %v, recording expects %q", claim["coverage"], exp.Coverage)
	}
	if claim["authorship"] != "agent (events)" {
		t.Fatalf("authorship = %v, want agent (events)", claim["authorship"])
	}
	pred := claimNodeAttempt(t, h, claim["claim"].(string))
	if _, has := pred["gaps"]; has {
		t.Fatalf("fully captured session wrote gaps: %v", pred["gaps"])
	}
}

// Adopt reports the capture state it binds: after a captured edit and with
// no gap, that is events.
func TestClaudeCodeAdoptCoverage(t *testing.T) {
	fix, err := fixtures.ParseSessionFS(fixtures.ClaudeCodeFS, "claude-code/full-session.json")
	if err != nil {
		t.Fatal(err)
	}
	repoDir := materializeBase(t, fix.Base)
	h := newHarnessIn(t, repoDir)
	ws := filepath.Join(filepath.Dir(repoDir), "ws-cc")
	git(t, repoDir, "worktree", "add", "--detach", ws, "HEAD")
	intent := h.must("intend", IntendIn{Goal: "adopt after the edit", Footprint: []string{"src/**"}})
	for _, inv := range fix.Invocations {
		replayInvocation(t, ws, inv)
	}
	adopt := h.must("adopt", AdoptIn{Host: "claude-code", Locator: ws, Intent: intent["intent"].(string)})
	if adopt["coverage"] != "events" {
		t.Fatalf("adopt coverage = %v, want events", adopt["coverage"])
	}
}
