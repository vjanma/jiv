package host

// The recorded-session replay harness (T-23): every fixture in
// fixtures/claude-code is a recording of the Claude Code hook surface. The
// harness materializes the recorded base tree, replays each hook invocation
// through the real sidecar into the workspace, then grounds the recording by
// re-deriving the candidate tree with real git before running the adapter.
// See fixtures/claude-code/README.md for the format and provenance rules.

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/fixtures"
	"jiv.dev/jiv/internal/gitstore"
)

type sessionResult struct {
	fix       fixtures.SessionFixture
	Workspace string
	Events    []Event
	Gaps      [][2]string
	Coverage  string
	Covered   map[string]bool
	Changed   []string
}

func replaySession(t *testing.T, name string) sessionResult {
	t.Helper()
	fix, err := fixtures.ParseSessionFS(fixtures.ClaudeCodeFS, name)
	if err != nil {
		t.Fatal(err)
	}
	ws := materializeSessionTree(t, fix.Base)
	for _, inv := range fix.Invocations {
		replaySessionInvocation(t, ws, inv)
	}

	// Grounding: the replayed workspace must be the recorded candidate tree,
	// re-derived with real git — a hand-edited recording that drifts from its
	// manifests fails here, not downstream. The sidecar's capture log is
	// bookkeeping, dropped the same way gitstore.Snapshot drops it.
	gitRun(t, ws, "add", "-A")
	gitRun(t, ws, "rm", "--cached", "-r", "-q", "--ignore-unmatch", "--", ".jiv/capture")
	tree := gitRun(t, ws, "write-tree")
	wantCand := strings.TrimPrefix(fix.Candidate.Digest, "git-tree-sha1:")
	if tree != wantCand {
		t.Fatalf("%s: replayed candidate tree %s, recording says %s", name, tree, wantCand)
	}
	g, err := gitstore.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	base, err := g.TreeOf("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	wantBase := strings.TrimPrefix(fix.Base.Digest, "git-tree-sha1:")
	if base.Value != wantBase {
		t.Fatalf("%s: base tree %s, recording says %s", name, base.Value, wantBase)
	}

	a := ClaudeCode{}
	h, err := a.Attach(context.Background(), g, ws, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	events, err := a.Events(h)
	if err != nil {
		t.Fatal(err)
	}
	gaps, err := a.Gaps(h)
	if err != nil {
		t.Fatal(err)
	}
	cand, err := a.Snapshot(h)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := g.ChangedPaths(a.Base(h), cand)
	if err != nil {
		t.Fatal(err)
	}
	digests, err := g.FileDigests(cand)
	if err != nil {
		t.Fatal(err)
	}
	coverage, covered := ClassifyCoverage(events, gaps, changed, digests)
	return sessionResult{
		fix: fix, Workspace: ws, Events: events, Gaps: gaps,
		Coverage: coverage, Covered: covered, Changed: changed,
	}
}

func materializeSessionTree(t *testing.T, tree fixtures.SessionTree) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ws")
	for _, f := range tree.Files {
		p := filepath.Join(dir, f.Path)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(f.Content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "recorded base")
	return dir
}

func replaySessionInvocation(t *testing.T, ws string, inv fixtures.SessionInvocation) {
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
	if len(inv.Payload) == 0 {
		t.Fatalf("hook %q at %s carries no payload", inv.Hook, inv.At)
	}
	t.Setenv("JIV_NOW", inv.At)
	if err := CaptureHook(bytes.NewReader(inv.Payload), ws); err != nil {
		t.Fatalf("replay %s at %s: %v", inv.Hook, inv.At, err)
	}
}

// The gap story: one captured edit, one silent edit during the hook-loss
// window, one resume marker. Coverage is partial, the gap interval is the
// recorded one, and authorship splits agent/unknown per path.
func TestReplayCoverageGap(t *testing.T) {
	res := replaySession(t, "claude-code/coverage-gap.json")
	exp := res.fix.Provenance.Expectations
	if res.Coverage != exp.Coverage {
		t.Fatalf("coverage = %q, recording expects %q", res.Coverage, exp.Coverage)
	}
	if len(res.Gaps) != len(exp.Gaps) || res.Gaps[0] != exp.Gaps[0] {
		t.Fatalf("gaps = %v, recording expects %v", res.Gaps, exp.Gaps)
	}
	if len(res.Events) != 1 {
		t.Fatalf("events = %+v, want the single paired Edit event", res.Events)
	}
	for _, p := range exp.CoveredPaths {
		if !res.Covered[p] {
			t.Fatalf("path %q should be covered by an event link", p)
		}
	}
	for _, p := range exp.UncoveredPaths {
		if res.Covered[p] {
			t.Fatalf("path %q should not be covered", p)
		}
	}
	class := func(p string) string {
		if res.Covered[p] {
			return "agent"
		}
		return "unknown"
	}
	for p, want := range exp.Authorship {
		if got := class(p); got != want {
			t.Fatalf("authorship[%q] = %q, recording expects %q", p, got, want)
		}
	}
	// Drop-at-write through the whole harness, not just the unit level.
	b, err := os.ReadFile(filepath.Join(res.Workspace, ".jiv/capture/events.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	if strings.Contains(log, "SECRET-DO-NOT-PERSIST") || strings.Contains(log, "transcript_path") {
		t.Fatalf("capture log leaked non-allowlisted fields:\n%s", log)
	}
}

func TestReplayFullSession(t *testing.T) {
	res := replaySession(t, "claude-code/full-session.json")
	exp := res.fix.Provenance.Expectations
	if res.Coverage != exp.Coverage || exp.Coverage != "events" {
		t.Fatalf("coverage = %q, recording expects %q", res.Coverage, exp.Coverage)
	}
	if len(res.Gaps) != 0 {
		t.Fatalf("gaps = %v, want none for a fully captured session", res.Gaps)
	}
	if len(res.Events) != 1 || !res.Covered["src/a.py"] {
		t.Fatalf("events = %+v covered = %v", res.Events, res.Covered)
	}
	for p, want := range exp.Authorship {
		got := "unknown"
		if res.Covered[p] {
			got = "agent"
		}
		if got != want {
			t.Fatalf("authorship[%q] = %q, recording expects %q", p, got, want)
		}
	}
}
