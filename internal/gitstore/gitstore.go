// Package gitstore is the git content-store adapter (T-15, FR-303,
// Article II, Article VIII). jiv owns no source bytes: candidate trees are
// git tree objects, referenced from the ledger by {kind, value} digests and
// kept alive under refs/jiv/claims/<id> until the ledger says they expire.
//
// Refs are read and written with go-git; tree writes, archive, blame,
// commit-tree and fast-forward shell out to the git binary (D-21).
package gitstore

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
)

// ClaimRefPrefix is where candidate trees live.
const ClaimRefPrefix = "refs/jiv/claims/"

// Repo is an opened git repository (the main worktree or a linked worktree).
type Repo struct {
	Dir    string // top level of this worktree
	GitDir string // the common git dir (shared object store)
	format string // sha1 or sha256
}

// Open opens the repository containing dir.
func Open(dir string) (*Repo, error) {
	top, err := gitOut(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "not a git repository", dir,
			"jiv keeps trees in the repository's git object store (Article II)", "cd into a git repository, or pass --locator <path-to-worktree>")
	}
	common, err := gitOut(top, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, errs.Wrap(err, "E_HOST_UNREACHABLE", "cannot resolve git dir", "")
	}
	format, err := gitOut(top, "rev-parse", "--show-object-format")
	if err != nil {
		format = "sha1"
	}
	return &Repo{Dir: top, GitDir: common, format: format}, nil
}

// OpenWorktree opens a linked worktree (same object store as its repository).
func OpenWorktree(dir string) (*Repo, error) { return Open(dir) }

// TreeKind is the digest kind for trees in this repository.
func (r *Repo) TreeKind() string {
	if r.format == "sha256" {
		return digest.KindGitTreeSHA256
	}
	return digest.KindGitTreeSHA1
}

// CommitKind is the digest kind for commits in this repository.
func (r *Repo) CommitKind() string {
	if r.format == "sha256" {
		return digest.KindGitCommitSHA256
	}
	return digest.KindGitCommitSHA1
}

// Git runs git in the repository and returns trimmed stdout.
func (r *Repo) Git(args ...string) (string, error) { return gitOut(r.Dir, args...) }

// GitRaw returns stdout as raw bytes: content addressing hashes exactly the
// bytes git stores, with no whitespace normalization (Git's string helper
// trims, which would corrupt every digest).
func (r *Repo) GitRaw(args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// TreeOf resolves rev^{tree}.
func (r *Repo) TreeOf(rev string) (digest.Digest, error) {
	v, err := r.Git("rev-parse", "--verify", "--quiet", rev+"^{tree}")
	if err != nil || v == "" {
		return digest.Digest{}, errs.New("E_HOST_UNREACHABLE", "cannot resolve tree", rev,
			"the revision does not exist in this repository", "jiv adopt --locator <worktree> resolves HEAD there")
	}
	return digest.Digest{Kind: r.TreeKind(), Value: v}, nil
}

// CommitOf resolves rev^{commit}.
func (r *Repo) CommitOf(rev string) (digest.Digest, error) {
	v, err := r.Git("rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil || v == "" {
		return digest.Digest{}, errs.New("E_HOST_UNREACHABLE", "cannot resolve commit", rev, "the revision does not exist in this repository", "")
	}
	return digest.Digest{Kind: r.CommitKind(), Value: v}, nil
}

// ObjectExists reports whether an object id is in the store.
func (r *Repo) ObjectExists(oid string) bool {
	_, err := r.Git("cat-file", "-e", oid)
	return err == nil
}

// TreeEqualsCommitTree checks a commit's tree against a tree digest.
func (r *Repo) TreeEqualsCommitTree(tree, commit digest.Digest) (bool, error) {
	ct, err := r.TreeOf(commit.Value)
	if err != nil {
		return false, err
	}
	return ct == tree, nil
}

// ---- claim refs ----

func refName(claimID string) string {
	return ClaimRefPrefix + strings.TrimPrefix(claimID, "sha256:")
}

func claimIDOf(ref string) string {
	return "sha256:" + strings.TrimPrefix(ref, ClaimRefPrefix)
}

func (r *Repo) gogit() (*git.Repository, error) {
	repo, err := git.PlainOpenWithOptions(r.Dir, &git.PlainOpenOptions{DetectDotGit: false, EnableDotGitCommonDir: true})
	if err != nil {
		return nil, errs.Wrap(err, "E_HOST_UNREACHABLE", "go-git cannot open repository", "")
	}
	return repo, nil
}

// WriteClaimRef points refs/jiv/claims/<id> at the tree (FR-303). The tree
// must already exist in the store; jiv never creates source content.
func (r *Repo) WriteClaimRef(claimID string, tree digest.Digest) (string, error) {
	if tree.Kind != r.TreeKind() {
		return "", errs.New("E_TREE_EXPIRED", "tree digest kind does not match this repository", tree.Kind,
			"this store holds "+r.TreeKind()+" trees (Article VIII)", "")
	}
	if !r.ObjectExists(tree.Value) {
		return "", errs.New("E_TREE_EXPIRED", "tree is not in the content store", tree.String(),
			"jiv references trees; it does not create them (Article II)", "snapshot the workspace first with jiv claim")
	}
	name := refName(claimID)
	if r.format == "sha256" {
		if _, err := r.Git("update-ref", name, tree.Value); err != nil {
			return "", errs.Wrap(err, "E_INTERNAL", "update-ref failed", "")
		}
		return name, nil
	}
	repo, err := r.gogit()
	if err != nil {
		return "", err
	}
	ref := plumbing.NewHashReference(plumbing.ReferenceName(name), plumbing.NewHash(tree.Value))
	if err := repo.Storer.SetReference(ref); err != nil {
		return "", errs.Wrap(err, "E_INTERNAL", "set reference failed", "")
	}
	return name, nil
}

// ClaimRef reads the tree a claim ref points at.
func (r *Repo) ClaimRef(claimID string) (digest.Digest, bool, error) {
	all, err := r.ListClaimRefs()
	if err != nil {
		return digest.Digest{}, false, err
	}
	d, ok := all[claimID]
	return d, ok, nil
}

// ListClaimRefs maps claim ids to their trees.
func (r *Repo) ListClaimRefs() (map[string]digest.Digest, error) {
	out := map[string]digest.Digest{}
	if r.format == "sha256" {
		text, err := r.Git("for-each-ref", "--format=%(refname) %(objectname)", ClaimRefPrefix)
		if err != nil {
			return nil, errs.Wrap(err, "E_INTERNAL", "for-each-ref failed", "")
		}
		for _, line := range strings.Split(text, "\n") {
			f := strings.Fields(line)
			if len(f) == 2 {
				out[claimIDOf(f[0])] = digest.Digest{Kind: r.TreeKind(), Value: f[1]}
			}
		}
		return out, nil
	}
	repo, err := r.gogit()
	if err != nil {
		return nil, err
	}
	iter, err := repo.References()
	if err != nil {
		return nil, errs.Internal(err)
	}
	defer iter.Close()
	_ = iter.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(ref.Name().String(), ClaimRefPrefix) && ref.Type() == plumbing.HashReference {
			out[claimIDOf(ref.Name().String())] = digest.Digest{Kind: r.TreeKind(), Value: ref.Hash().String()}
		}
		return nil
	})
	return out, nil
}

// DeleteClaimRef removes a claim ref. The tree becomes unreachable and git
// gc may collect it; the ledger record of the claim remains (FR-507).
func (r *Repo) DeleteClaimRef(claimID string) error {
	name := refName(claimID)
	if r.format == "sha256" {
		_, err := r.Git("update-ref", "-d", name)
		return errs.Wrap(err, "E_INTERNAL", "update-ref -d failed", "")
	}
	repo, err := r.gogit()
	if err != nil {
		return err
	}
	if err := repo.Storer.RemoveReference(plumbing.ReferenceName(name)); err != nil {
		return errs.Wrap(err, "E_INTERNAL", "remove reference failed", "")
	}
	return nil
}

// Sweep deletes every claim ref for which expired(claimID) is true and
// returns the ids removed. The ledger decides expiry (Article I); this
// adapter only acts on it.
func (r *Repo) Sweep(expired func(claimID string) bool) ([]string, error) {
	all, err := r.ListClaimRefs()
	if err != nil {
		return nil, err
	}
	var removed []string
	for id := range all {
		if expired(id) {
			if err := r.DeleteClaimRef(id); err != nil {
				return removed, err
			}
			removed = append(removed, id)
		}
	}
	sort.Strings(removed)
	return removed, nil
}

// ExportTree materializes a tree into dir (git archive | tar).
func (r *Repo) ExportTree(tree digest.Digest, dir string) error {
	if !r.ObjectExists(tree.Value) {
		return errs.New("E_TREE_EXPIRED", "tree is no longer in the content store", tree.String(),
			"its claim ref expired or was swept; the claim record still exists (FR-303)", "jiv why <claim> still answers from the record")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errs.Internal(err)
	}
	archive := exec.Command("git", "archive", "--format=tar", tree.Value)
	archive.Dir = r.Dir
	untar := exec.Command("tar", "-x", "-C", dir)
	pipe, err := archive.StdoutPipe()
	if err != nil {
		return errs.Internal(err)
	}
	untar.Stdin = pipe
	var stderr bytes.Buffer
	archive.Stderr, untar.Stderr = &stderr, &stderr
	if err := archive.Start(); err != nil {
		return errs.Internal(err)
	}
	if err := untar.Run(); err != nil {
		return errs.Wrap(fmt.Errorf("%v: %s", err, stderr.String()), "E_INTERNAL", "export failed", "")
	}
	if err := archive.Wait(); err != nil {
		return errs.Wrap(fmt.Errorf("%v: %s", err, stderr.String()), "E_INTERNAL", "git archive failed", "")
	}
	return nil
}

// ChangedPaths lists paths that differ between two trees.
func (r *Repo) ChangedPaths(base, cand digest.Digest) ([]string, error) {
	out, err := r.Git("diff-tree", "-r", "--name-only", "--no-commit-id", base.Value, cand.Value)
	if err != nil {
		return nil, errs.Wrap(err, "E_INTERNAL", "diff-tree failed", "")
	}
	var paths []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			paths = append(paths, l)
		}
	}
	return paths, nil
}

// Hunk is a changed line range in the candidate side of a diff.
type Hunk struct {
	Path       string
	Start, End int // 1-based inclusive lines in the candidate; End < Start for pure deletions
	Added      int
	Removed    int
}

// Hunks lists changed ranges between two trees, per path, from unified diff headers.
func (r *Repo) Hunks(base, cand digest.Digest) ([]Hunk, error) {
	out, err := r.Git("diff-tree", "-r", "-p", "--unified=0", "--no-color", base.Value, cand.Value)
	if err != nil {
		return nil, errs.Wrap(err, "E_INTERNAL", "diff-tree failed", "")
	}
	var hunks []Hunk
	var path string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "+++ "):
			path = strings.TrimPrefix(strings.TrimPrefix(line, "+++ "), "b/")
			if path == "/dev/null" {
				path = ""
			}
		case strings.HasPrefix(line, "--- ") && path == "":
			// deletion: keep the a/ path
		case strings.HasPrefix(line, "@@"):
			// @@ -a,b +c,d @@
			f := strings.Fields(line)
			if len(f) < 3 {
				continue
			}
			oldStart, oldN := parseRange(f[1][1:])
			newStart, newN := parseRange(f[2][1:])
			_ = oldStart
			h := Hunk{Path: path, Start: newStart, End: newStart + newN - 1, Added: newN, Removed: oldN}
			if newN == 0 {
				h.End = newStart - 1
			}
			if h.Path == "" {
				h.Path = lastDeletedPath(out, line)
			}
			hunks = append(hunks, h)
		}
	}
	return hunks, nil
}

func lastDeletedPath(diff, upTo string) string {
	idx := strings.Index(diff, upTo)
	if idx < 0 {
		return ""
	}
	before := diff[:idx]
	i := strings.LastIndex(before, "--- a/")
	if i < 0 {
		return ""
	}
	rest := before[i+len("--- a/"):]
	if j := strings.Index(rest, "\n"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func parseRange(s string) (start, n int) {
	n = 1
	if i := strings.Index(s, ","); i >= 0 {
		n, _ = strconv.Atoi(s[i+1:])
		s = s[:i]
	}
	start, _ = strconv.Atoi(s)
	return
}

// ---- worktrees, snapshots, commits ----

// AddWorktree creates a detached linked worktree at path from rev.
func (r *Repo) AddWorktree(path, rev string) error {
	if _, err := r.Git("worktree", "add", "--detach", path, rev); err != nil {
		return errs.Wrap(err, "E_HOST_UNREACHABLE", "cannot create worktree", "jiv adopt --host git-worktree --locator <new-path>")
	}
	return nil
}

// Snapshot writes the worktree's current files (tracked and untracked,
// honoring .gitignore) as a tree object without touching the user's index.
func (r *Repo) Snapshot() (digest.Digest, error) {
	tmp, err := os.CreateTemp("", "jiv-index-*")
	if err != nil {
		return digest.Digest{}, errs.Internal(err)
	}
	tmp.Close()
	os.Remove(tmp.Name())
	defer os.Remove(tmp.Name())
	env := append(os.Environ(), "GIT_INDEX_FILE="+tmp.Name())
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = r.Dir
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
		}
		return strings.TrimSpace(stdout.String()), nil
	}
	if _, err := run("read-tree", "HEAD"); err != nil {
		// Empty repository: start from an empty index.
		if _, err2 := run("read-tree", "--empty"); err2 != nil {
			return digest.Digest{}, errs.Wrap(err, "E_HOST_UNREACHABLE", "cannot read HEAD tree", "")
		}
	}
	if _, err := run("add", "-A", "--", "."); err != nil {
		return digest.Digest{}, errs.Wrap(err, "E_HOST_UNREACHABLE", "cannot stage snapshot", "")
	}
	// Never let hook-capture sidecar state into a candidate tree: the
	// capture log is jiv's own bookkeeping (Article XII), not evidence —
	// staged above, dropped here, and scoped to the temporary index so the
	// workspace itself is untouched. After add -A, so the entries actually
	// exist to remove; --ignore-unmatch keeps that true when they don't.
	// Deliberately unchecked: failure here leaves the bookkeeping in the
	// tree, which the tests pin down.
	_, _ = run("rm", "--cached", "-r", "-q", "--ignore-unmatch", "--", ".jiv/capture")
	tree, err := run("write-tree")
	if err != nil {
		return digest.Digest{}, errs.Wrap(err, "E_HOST_UNREACHABLE", "cannot write tree", "")
	}
	return digest.Digest{Kind: r.TreeKind(), Value: tree}, nil
}

// FileDigests returns a sha256 content digest for every file in a tree,
// keyed by path. Capture event links carry the same digest, which is how
// claim-time authorship matches captured tool actions to candidate content.
func (r *Repo) FileDigests(tree digest.Digest) (map[string]digest.Digest, error) {
	out := map[string]digest.Digest{}
	s, err := r.Git("ls-tree", "-r", "-z", tree.Value)
	if err != nil {
		return nil, err
	}
	for _, entry := range strings.Split(s, "\x00") {
		if entry == "" {
			continue
		}
		tab := strings.Index(entry, "\t")
		if tab < 0 {
			return nil, errs.Internal(fmt.Errorf("git ls-tree: malformed entry %q", entry))
		}
		meta := strings.Fields(entry[:tab])
		if len(meta) != 3 || meta[1] != "blob" {
			continue
		}
		content, err := r.GitRaw("cat-file", "blob", meta[2])
		if err != nil {
			return nil, err
		}
		out[entry[tab+1:]] = digest.SHA256([]byte(content))
	}
	return out, nil
}

// CommitTree creates a commit of tree on top of HEAD with message, moves
// HEAD to it, and syncs the index and working tree to it. Used by
// claim --stamp so the commit carries the Jiv-Claim trailer.
func (r *Repo) CommitTree(tree digest.Digest, message string) (digest.Digest, error) {
	args := []string{"commit-tree", tree.Value, "-m", message}
	if head, err := r.Git("rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil && head != "" {
		args = append(args, "-p", head)
	}
	commit, err := r.Git(args...)
	if err != nil {
		return digest.Digest{}, errs.Wrap(err, "E_INTERNAL", "commit-tree failed", "")
	}
	if _, err := r.Git("update-ref", "HEAD", commit); err != nil {
		return digest.Digest{}, errs.Wrap(err, "E_INTERNAL", "update-ref HEAD failed", "")
	}
	if _, err := r.Git("reset", "-q", "--mixed", "HEAD"); err != nil {
		return digest.Digest{}, errs.Wrap(err, "E_INTERNAL", "reset failed", "")
	}
	return digest.Digest{Kind: r.CommitKind(), Value: commit}, nil
}

// IsAncestor reports whether a is an ancestor of b.
func (r *Repo) IsAncestor(a, b string) bool {
	_, err := r.Git("merge-base", "--is-ancestor", a, b)
	return err == nil
}

// CurrentBranchRef returns the checked-out branch ref, or "" when detached.
func (r *Repo) CurrentBranchRef() string {
	ref, err := r.Git("symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return ""
	}
	return ref
}

// FastForward moves ref to commit if commit descends from it. When ref is
// checked out in this worktree, the working tree is updated too.
func (r *Repo) FastForward(ref string, commit digest.Digest) error {
	cur, err := r.Git("rev-parse", "--verify", "--quiet", ref)
	if err != nil || cur == "" {
		return errs.New("E_STALE", "durable ref does not exist", ref, "the durable line must exist before admission", "")
	}
	if !r.IsAncestor(cur, commit.Value) {
		return errs.New("E_STALE", "commit does not descend from the durable line", fmt.Sprintf("%s is at %s", ref, cur),
			"admission fast-forwards only; a moved base means the claim is stale (FR-504)", "rebase the attempt onto the current base and claim again")
	}
	if r.CurrentBranchRef() == ref {
		if st, _ := r.Git("status", "--porcelain", "--untracked-files=no"); st != "" {
			return errs.New("E_STALE", "durable worktree has uncommitted changes", r.Dir,
				"fast-forwarding would clobber them", "commit or stash the changes in the main worktree, then admit again")
		}
		if _, err := r.Git("merge", "--ff-only", "-q", commit.Value); err != nil {
			return errs.Wrap(err, "E_STALE", "fast-forward failed", "")
		}
		return nil
	}
	if _, err := r.Git("update-ref", ref, commit.Value, cur); err != nil {
		return errs.Wrap(err, "E_STALE", "update-ref failed", "")
	}
	return nil
}

// RebaseOnto rebases the worktree's HEAD commits onto ref (FR-504's rebased
// admission). The workspace must have no uncommitted tracked changes; a
// replay that cannot merge is aborted so the workspace stays as it was, and
// the failure is named (fail closed, Article VII).
func (r *Repo) RebaseOnto(ref string) error {
	if st, err := r.Git("status", "--porcelain", "--untracked-files=no"); err != nil {
		return errs.Wrap(err, "E_STALE", "cannot read the workspace status", "")
	} else if st != "" {
		return errs.New("E_STALE", "attempt workspace has uncommitted tracked changes", r.Dir,
			"the rebased admission (FR-504) replays committed work only; uncommitted changes would be silently dropped",
			"commit the workspace changes and claim, or claim with --stamp, then admit again")
	}
	if _, err := r.Git("rebase", "--quiet", ref); err != nil {
		cause := err.Error()
		if _, abortErr := r.Git("rebase", "--abort"); abortErr != nil {
			return errs.Wrap(err, "E_STALE", "rebase failed and the abort failed; the workspace is mid-rebase", "resolve the workspace by hand, then claim and admit again")
		}
		return errs.New("E_STALE", "the attempt's change does not replay onto the durable line", ref+" — "+cause,
			"jiv cannot resolve the replay and fails closed (FR-504, C-5); the claim stays stale and nothing is admitted",
			"rebase the attempt workspace by hand, resolve, commit, claim again, then admit")
	}
	return nil
}

// AmendMessage rewrites the HEAD commit's message and returns the new commit.
// The rebased admission uses it to restamp the rebased commit with the
// superseding claim's trailer, so the durable line keeps carrying the claim
// id it names (decided C-7).
func (r *Repo) AmendMessage(message string) (digest.Digest, error) {
	if _, err := r.Git("commit", "--amend", "--quiet", "-m", message); err != nil {
		return digest.Digest{}, errs.Wrap(err, "E_INTERNAL", "cannot restamp the rebased commit", "")
	}
	return r.CommitOf("HEAD")
}

// Blame returns the commit that last touched line of path at rev.
func (r *Repo) Blame(path string, line int, rev string) (string, error) {
	out, err := r.Git("blame", "-l", "-L", fmt.Sprintf("%d,%d", line, line), "--porcelain", rev, "--", path)
	if err != nil {
		return "", errs.New("E_NOT_FOUND", "cannot blame line", fmt.Sprintf("%s:%d at %s", path, line, rev),
			"the path or line does not exist at that revision", "jiv why <path>:<line>")
	}
	first := strings.Fields(strings.SplitN(out, "\n", 2)[0])
	if len(first) == 0 {
		return "", errs.New("E_NOT_FOUND", "blame returned nothing", path, "", "")
	}
	return first[0], nil
}

// CommitMessage returns the full message of a commit.
func (r *Repo) CommitMessage(commit string) (string, error) {
	out, err := r.Git("log", "-1", "--format=%B", commit)
	if err != nil {
		return "", errs.Wrap(err, "E_NOT_FOUND", "no such commit", "")
	}
	return out, nil
}

// Trailer extracts a git trailer value (Key: value) from a commit message.
func Trailer(message, key string) string {
	lines := strings.Split(strings.TrimRight(message, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			if i == len(lines)-1 {
				continue
			}
			break
		}
		if k, v, ok := strings.Cut(l, ":"); ok && strings.EqualFold(strings.TrimSpace(k), key) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ManifestFiles are dependency manifests for the classifier (policy-v0 semantics).
var ManifestFiles = []string{"go.mod", "go.sum", "package.json", "package-lock.json", "yarn.lock", "pnpm-lock.yaml",
	"requirements.txt", "Pipfile", "Pipfile.lock", "pyproject.toml", "Cargo.toml", "Cargo.lock", "Gemfile", "Gemfile.lock", "pom.xml"}

// IsManifest reports whether a path is a dependency manifest.
func IsManifest(path string) bool {
	base := filepath.Base(path)
	for _, m := range ManifestFiles {
		if base == m {
			return true
		}
	}
	return strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt") || strings.HasPrefix(base, "build.gradle")
}
