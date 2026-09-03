package gitstore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T) (string, *Repo) {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	os.MkdirAll(filepath.Join(dir, "src/parser"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/parser/reader.py"), []byte("line1\nline2\n"), 0o644)
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "initial")
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, r
}

func TestOpenAndTrees(t *testing.T) {
	dir, r := newRepo(t)
	if r.TreeKind() != digest.KindGitTreeSHA1 {
		t.Fatal(r.TreeKind())
	}
	tree, err := r.TreeOf("HEAD")
	if err != nil || tree.Kind != digest.KindGitTreeSHA1 || len(tree.Value) != 40 {
		t.Fatalf("%+v %v", tree, err)
	}
	commit, err := r.CommitOf("HEAD")
	if err != nil || commit.Kind != digest.KindGitCommitSHA1 {
		t.Fatalf("%+v %v", commit, err)
	}
	if commit.Value != run(t, dir, "rev-parse", "HEAD") {
		t.Fatal("commit mismatch")
	}
	eq, err := r.TreeEqualsCommitTree(tree, commit)
	if err != nil || !eq {
		t.Fatalf("tree/commit equality: %v %v", eq, err)
	}
	if _, err := r.TreeOf("nope"); !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("bad rev: %v", err)
	}
}

func TestClaimRefsAndSweep(t *testing.T) {
	dir, r := newRepo(t)
	tree, _ := r.TreeOf("HEAD")
	claimID := "sha256:" + digest.SHA256([]byte("claim")).Value
	ref, err := r.WriteClaimRef(claimID, tree)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ref, "refs/jiv/claims/") {
		t.Fatal(ref)
	}
	got, ok, err := r.ClaimRef(claimID)
	if err != nil || !ok || got != tree {
		t.Fatalf("%+v %v %v", got, ok, err)
	}
	if out := run(t, dir, "for-each-ref", "refs/jiv/claims"); !strings.Contains(out, tree.Value) {
		t.Fatalf("ref not visible to git: %s", out)
	}
	// Default fetch refspecs never touch refs/jiv/*, and the durable line does not reach the ref.
	if out := run(t, dir, "for-each-ref", "refs/heads"); strings.Contains(out, "jiv") {
		t.Fatal("claim ref leaked into refs/heads")
	}
	all, err := r.ListClaimRefs()
	if err != nil || len(all) != 1 || all[claimID] != tree {
		t.Fatalf("%v %v", all, err)
	}
	// Sweep: the caller says which claims are expired (the ledger is the authority, Article I).
	removed, err := r.Sweep(func(id string) bool { return id == claimID })
	if err != nil || len(removed) != 1 {
		t.Fatalf("%v %v", removed, err)
	}
	if _, ok, _ := r.ClaimRef(claimID); ok {
		t.Fatal("ref survived sweep")
	}
	if _, err := r.WriteClaimRef(claimID, digest.Digest{Kind: digest.KindGitTreeSHA1, Value: "0000000000000000000000000000000000000001"}); !errs.Is(err, "E_TREE_EXPIRED") {
		t.Fatalf("writing a ref to a missing tree: %v", err)
	}
}

func TestExportTree(t *testing.T) {
	_, r := newRepo(t)
	tree, _ := r.TreeOf("HEAD")
	out := t.TempDir()
	if err := r.ExportTree(tree, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "src/parser/reader.py"))
	if err != nil || string(b) != "line1\nline2\n" {
		t.Fatalf("%s %v", b, err)
	}
}

func TestBlameAndTrailer(t *testing.T) {
	dir, r := newRepo(t)
	os.WriteFile(filepath.Join(dir, "src/parser/reader.py"), []byte("line1\nchanged\n"), 0o644)
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "change\n\nJiv-Claim: sha256:abc")
	head := run(t, dir, "rev-parse", "HEAD")
	c, err := r.Blame("src/parser/reader.py", 2, "HEAD")
	if err != nil || c != head {
		t.Fatalf("%s %v (want %s)", c, err, head)
	}
	c1, _ := r.Blame("src/parser/reader.py", 1, "HEAD")
	if c1 == head {
		t.Fatal("line 1 should blame the initial commit")
	}
	msg, err := r.CommitMessage(head)
	if err != nil {
		t.Fatal(err)
	}
	if Trailer(msg, "Jiv-Claim") != "sha256:abc" {
		t.Fatalf("trailer: %q", Trailer(msg, "Jiv-Claim"))
	}
	if Trailer("no trailers here\n", "Jiv-Claim") != "" {
		t.Fatal("phantom trailer")
	}
	if _, err := r.Blame("src/parser/reader.py", 99, "HEAD"); err == nil {
		t.Fatal("blame past end of file succeeded")
	}
}

func TestWorktreeSnapshotAndCommit(t *testing.T) {
	dir, r := newRepo(t)
	wt := filepath.Join(filepath.Dir(dir), filepath.Base(dir)+"-wt")
	t.Cleanup(func() { os.RemoveAll(wt) })
	if err := r.AddWorktree(wt, "HEAD"); err != nil {
		t.Fatal(err)
	}
	w, err := OpenWorktree(wt)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := w.TreeOf("HEAD")
	snap, err := w.Snapshot()
	if err != nil || snap != base {
		t.Fatalf("clean snapshot should equal HEAD tree: %+v %+v %v", snap, base, err)
	}
	os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("streaming\n"), 0o644)
	os.WriteFile(filepath.Join(wt, "untracked.txt"), []byte("new\n"), 0o644)
	snap2, err := w.Snapshot()
	if err != nil || snap2 == base {
		t.Fatalf("dirty snapshot: %+v %v", snap2, err)
	}
	// Snapshot must not disturb the user's index.
	if st := run(t, wt, "status", "--porcelain"); !strings.Contains(st, "?? untracked.txt") {
		t.Fatalf("snapshot touched the index: %q", st)
	}
	// The tree is visible from the main repository (shared object store).
	if !r.ObjectExists(snap2.Value) {
		t.Fatal("snapshot tree not in the main repository")
	}
	commit, err := w.CommitTree(snap2, "claim\n\nJiv-Claim: sha256:def\n")
	if err != nil {
		t.Fatal(err)
	}
	if run(t, wt, "rev-parse", "HEAD") != commit.Value {
		t.Fatal("worktree HEAD not moved to the stamped commit")
	}
	if st := run(t, wt, "status", "--porcelain"); st != "" {
		t.Fatalf("worktree dirty after stamp: %q", st)
	}
	eq, _ := r.TreeEqualsCommitTree(snap2, commit)
	if !eq {
		t.Fatal("stamped commit tree differs from snapshot")
	}
	// Fast-forward the durable line (main) to the stamped commit.
	if err := r.FastForward("refs/heads/main", commit); err != nil {
		t.Fatal(err)
	}
	if run(t, dir, "rev-parse", "HEAD") != commit.Value {
		t.Fatal("main not fast-forwarded")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "src/parser/reader.py")); string(b) != "streaming\n" {
		t.Fatal("main worktree not updated on fast-forward")
	}
	changed, err := r.ChangedPaths(base, snap2)
	if err != nil || len(changed) != 2 {
		t.Fatalf("changed paths %v %v", changed, err)
	}
	_ = time.Now
}
