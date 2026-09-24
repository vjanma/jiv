package admin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/repo"
)

const testPrincipal = "user:admin-test@example.com"

// initRepo bootstraps a git repository with jiv init, optionally
// conformance-marked, and returns its root.
func initRepo(t *testing.T, conformance bool) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init", "-q", "-b", "main")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	r, _, err := repo.Init(dir, repo.InitOptions{Principal: testPrincipal, Conformance: conformance})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// signedStatement canonicalizes an in-toto statement and signs it with the
// identity's local-dev key, returning the DSSE envelope JSON — the shape the
// admin surface consumes.
func signedStatement(t *testing.T, r *repo.Repo, identity, kind string, subject []map[string]any, predicate map[string]any) []byte {
	t.Helper()
	signer, err := r.Signer(identity)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := canon.Value(graph.Statement(kind, subject, predicate))
	if err != nil {
		t.Fatal(err)
	}
	env, err := signer.Sign(raw)
	if err != nil {
		t.Fatal(err)
	}
	return env.Bytes()
}

// intentEnvelope builds a signed intent envelope for the identity; an empty
// prev is a genesis intent, otherwise the predicate names the base node.
func intentEnvelope(t *testing.T, r *repo.Repo, identity, goal, prev string) []byte {
	t.Helper()
	var base any = nil
	if prev != "" {
		base = prev
	}
	return signedStatement(t, r, identity, "intent",
		[]map[string]any{graph.SubjectOf("goal", digest.SHA256([]byte(goal)))},
		map[string]any{
			"goal":      goal,
			"footprint": []any{"src/**"},
			"external":  []any{"db:orders"},
			"principal": identity,
			"created":   r.NowString(),
			"prev":      base,
		})
}

// TestRequireRefusesWithoutMarker is AC-6: the admin surface refuses to run
// outside a conformance-marked repository with a named teaching error, and
// opens once `init --conformance` has created the marker.
func TestRequireRefusesWithoutMarker(t *testing.T) {
	dir := initRepo(t, false)
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := Require(r); err == nil {
		t.Fatal("admin ran without the .jiv/conformance marker")
	} else if !errs.Is(err, "E_CONFORMANCE_REQUIRED") {
		t.Fatalf("want E_CONFORMANCE_REQUIRED, got %v", err)
	}
	r2, out, err := repo.Init(dir, repo.InitOptions{Principal: testPrincipal, Conformance: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	if _, ok := out["conformance"]; !ok {
		t.Fatalf("init output does not report the conformance marker: %v", out)
	}
	if err := Require(r2); err != nil {
		t.Fatalf("admin refused a conformance-marked repo: %v", err)
	}
}

// TestSeedRecordsAuditRows: every seeded node gains an audit row
// {seeded: true, raw: false} naming its node id.
func TestSeedRecordsAuditRows(t *testing.T) {
	dir := initRepo(t, true)
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := context.Background()
	first, err := AppendEnvelope(ctx, r, intentEnvelope(t, r, testPrincipal, "parent goal", ""), false)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Seeded || first.Raw || first.Kind != "intent" || !digest.IsNodeID(first.NodeID) {
		t.Fatalf("first seed result: %+v", first)
	}
	// The second seed chains to the first — continuity is part of the
	// default mode's contract.
	second, err := AppendEnvelope(ctx, r, intentEnvelope(t, r, testPrincipal, "child goal", first.NodeID), false)
	if err != nil {
		t.Fatal(err)
	}
	if second.NodeID == first.NodeID {
		t.Fatal("two different intents produced the same node id")
	}
	for _, id := range []string{first.NodeID, second.NodeID} {
		var n int
		if err := r.Ledger.DB().QueryRow(`SELECT COUNT(1) FROM admin_seeds WHERE node_id = ? AND seeded = 1 AND raw = 0`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("want exactly one {seeded, raw:false} audit row for %s, got %d", id, n)
		}
	}
}

// TestRawSeedConstructsCorruptState proves the --raw path: a node appended
// without validation whose prev names no node makes the ledger refuse to
// open on the next pass, reporting the first bad sequence (NFR-02's
// corruption-injection convention, QUESTIONS.md Q10). The raw seed is
// itself marked raw in the audit table.
func TestRawSeedConstructsCorruptState(t *testing.T) {
	dir := initRepo(t, true)
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := context.Background()
	if _, err := AppendEnvelope(ctx, r, intentEnvelope(t, r, testPrincipal, "parent goal", ""), false); err != nil {
		t.Fatal(err)
	}
	raw := signedStatement(t, r, testPrincipal, "intent",
		[]map[string]any{graph.SubjectOf("goal", digest.SHA256([]byte("orphan")))},
		map[string]any{
			"goal":      "orphan",
			"footprint": []any{"src/**"},
			"external":  []any{"db:orders"},
			"principal": testPrincipal,
			"created":   r.NowString(),
			"prev":      "sha256:" + strings.Repeat("beef", 16),
		})
	res, err := AppendEnvelope(ctx, r, raw, true)
	if err != nil {
		t.Fatalf("raw seed refused: %v", err)
	}
	if !res.Raw || !res.Seeded {
		t.Fatalf("raw seed result not marked {seeded, raw}: %+v", res)
	}
	var n int
	if err := r.Ledger.DB().QueryRow(`SELECT COUNT(1) FROM admin_seeds WHERE raw = 1 AND seeded = 1`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("want 1 raw audit row, got %d", n)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = repo.Open(dir)
	if !errs.Is(err, "E_CORRUPT") {
		t.Fatalf("want E_CORRUPT on reopen, got %v", err)
	}
	if !strings.Contains(err.Error(), "first bad sequence 2") {
		t.Fatalf("corruption does not name the first bad sequence: %v", err)
	}
}

// TestNormalVerbsDoNotTouchAdminPath: the graph write path every verb takes
// records no admin_seeds rows; only the admin surface does.
func TestNormalVerbsDoNotTouchAdminPath(t *testing.T) {
	dir := initRepo(t, true)
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := context.Background()
	if _, err := AppendEnvelope(ctx, r, intentEnvelope(t, r, testPrincipal, "parent goal", ""), false); err != nil {
		t.Fatal(err)
	}
	auditCount := func() int {
		t.Helper()
		var n int
		if err := r.Ledger.DB().QueryRow(`SELECT COUNT(1) FROM admin_seeds`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := auditCount(); n != 1 {
		t.Fatalf("want 1 audit row after seeding, got %d", n)
	}
	signer, err := r.Signer(testPrincipal)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Graph.Write(ctx, signer, "intent",
		[]map[string]any{graph.SubjectOf("goal", digest.SHA256([]byte("verb goal")))},
		map[string]any{"goal": "verb goal", "footprint": []any{"src/**"}, "external": []any{"db:orders"}, "principal": testPrincipal, "created": r.NowString()}); err != nil {
		t.Fatal(err)
	}
	if n := auditCount(); n != 1 {
		t.Fatalf("normal verb path wrote admin audit rows: %d", n)
	}
}
