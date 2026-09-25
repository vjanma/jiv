// Package host is the host adapter contract (T-22, FR-201, FR-202,
// FR-204, FR-205) and the git-worktree adapter. Adapters are the only
// components that know a host exists; the core sees trees and
// allowlisted events.
package host

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
)

// Link is an allowlisted reference to content an action produced.
type Link struct {
	Kind   string        `json:"kind"`
	Digest digest.Digest `json:"digest"`
}

// Event is allowlisted action evidence (Article XII): tool identity,
// timing, action, exit state and links. Nothing else.
type Event struct {
	Seq         int    `json:"seq"`
	At          string `json:"at"`
	Tool        string `json:"tool"`
	ToolVersion string `json:"tool_version,omitempty"`
	Action      string `json:"action"`
	Exit        any    `json:"exit"`
	Links       []Link `json:"links,omitempty"`
}

// Handle is an attached attempt.
type Handle struct {
	Kind       string
	Locator    string
	Base       digest.Digest
	BaseCommit digest.Digest
	wt         *gitstore.Repo
}

// Adapter is the host adapter contract from the specification.
type Adapter interface {
	Kind() string
	Attach(ctx context.Context, repo *gitstore.Repo, locator, baseRev string) (*Handle, error)
	Base(h *Handle) digest.Digest
	Snapshot(h *Handle) (digest.Digest, error)
	Events(h *Handle) ([]Event, error)
	Materialize(repo *gitstore.Repo, tree digest.Digest, locator string) (string, error)
	Release(h *Handle) error
}

var adapters = map[string]Adapter{}

// Register adds an adapter.
func Register(a Adapter) { adapters[a.Kind()] = a }

// Kinds lists registered adapter kinds.
func Kinds() []string {
	var out []string
	for k := range adapters {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Get returns the adapter for a kind.
func Get(kind string) (Adapter, error) {
	a, ok := adapters[kind]
	if !ok {
		return nil, errs.New("E_HOST_UNREACHABLE", "no adapter for host kind", kind,
			"this build has adapters for: "+strings.Join(Kinds(), ", "),
			"jiv adopt --host git-worktree --locator ../wt-a --intent <id>")
	}
	return a, nil
}

// RationaleExtractor is an optional adapter capability (C-4): the host can
// supply the task's final assistant message, which the claim verb records
// as a second, labelled rationale entry (source "adapter-extracted").
// Discovered by type assertion; the seven-method Adapter contract stays
// closed.
type RationaleExtractor interface {
	RationaleText(h *Handle) (string, bool)
}

// TreeMaterializer is an optional adapter capability (T-53, FR-205): the
// adapter can provision a workspace directly from a content-store tree and
// return a handle whose base is exactly that tree — the attempt a host
// materializes for a resumed claim bases on a tree, never on a commit.
// Discovered by type assertion like RationaleExtractor; the seven-method
// Adapter contract stays closed.
type TreeMaterializer interface {
	MaterializeHandle(repo *gitstore.Repo, tree digest.Digest, locator string) (*Handle, error)
}

// NewHandle builds a Handle for adapters that provision their own
// workspace: a cloud adapter localizes vendor trees into the repository's
// object store and materializes a worktree the stamping and admission
// paths expect. wt may be nil when the adapter has no workspace.
func NewHandle(kind, locator string, base, baseCommit digest.Digest, wt *gitstore.Repo) *Handle {
	return &Handle{Kind: kind, Locator: locator, Base: base, BaseCommit: baseCommit, wt: wt}
}

func init() { Register(GitWorktree{}) }

// GitWorktree attaches to a git worktree that shares the repository's
// object store. It polls nothing tonight: events() is empty, so claims
// made from it have coverage tree-only and authorship unknown (FR-204).
type GitWorktree struct{}

// Kind is git-worktree.
func (GitWorktree) Kind() string { return "git-worktree" }

// Attach validates the locator, creating a detached worktree from baseRev
// when the path does not exist, and returns the base tree.
func (GitWorktree) Attach(ctx context.Context, repo *gitstore.Repo, locator, baseRev string) (*Handle, error) {
	abs := locator
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(repo.Dir, locator)
	}
	abs = filepath.Clean(abs)
	if _, err := os.Stat(abs); os.IsNotExist(err) {
		if err := repo.AddWorktree(abs, baseRev); err != nil {
			return nil, err
		}
	}
	wt, err := gitstore.OpenWorktree(abs)
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "locator is not a git worktree", abs,
			"the git-worktree adapter needs a checkout that shares this repository's object store", "git worktree add --detach "+locator+" HEAD")
	}
	if wt.GitDir != repo.GitDir {
		return nil, errs.New("E_HOST_UNREACHABLE", "worktree does not share this repository's object store", abs,
			fmt.Sprintf("its git dir is %s, the repository's is %s; trees written there would not be visible here (Article II)", wt.GitDir, repo.GitDir),
			"use a linked worktree: git worktree add --detach "+locator+" HEAD")
	}
	base, err := wt.TreeOf("HEAD")
	if err != nil {
		return nil, err
	}
	commit, _ := wt.CommitOf("HEAD")
	return &Handle{Kind: "git-worktree", Locator: locator, Base: base, BaseCommit: commit, wt: wt}, nil
}

// Base returns the base tree.
func (GitWorktree) Base(h *Handle) digest.Digest { return h.Base }

// Snapshot writes the worktree's current state as a tree.
func (GitWorktree) Snapshot(h *Handle) (digest.Digest, error) { return h.wt.Snapshot() }

// Events returns no events: a plain worktree has no hook stream (FR-204).
func (GitWorktree) Events(h *Handle) ([]Event, error) { return nil, nil }

// Materialize checks a tree out into a new detached worktree at locator.
func (GitWorktree) Materialize(repo *gitstore.Repo, tree digest.Digest, locator string) (string, error) {
	if !repo.ObjectExists(tree.Value) {
		return "", errs.New("E_TREE_EXPIRED", "tree is no longer in the content store", tree.String(),
			"its claim ref expired (FR-303)", "")
	}
	commit, err := repo.Git("commit-tree", tree.Value, "-m", "jiv materialize "+tree.String())
	if err != nil {
		return "", errs.Wrap(err, "E_INTERNAL", "commit-tree failed", "")
	}
	abs := locator
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(repo.Dir, locator)
	}
	if err := repo.AddWorktree(abs, commit); err != nil {
		return "", err
	}
	return abs, nil
}

// MaterializeHandle is the TreeMaterializer capability (T-53, FR-205):
// provision the workspace (Materialize) and bind the handle whose base is
// the materialized tree itself. The scaffolding commit-tree that checks the
// tree out is an implementation detail of the checkout and is never
// recorded: base.commit stays zero.
func (GitWorktree) MaterializeHandle(repo *gitstore.Repo, tree digest.Digest, locator string) (*Handle, error) {
	abs, err := GitWorktree{}.Materialize(repo, tree, locator)
	if err != nil {
		return nil, err
	}
	wt, err := gitstore.OpenWorktree(abs)
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "materialized workspace is not a git worktree", abs,
			"the git-worktree adapter needs a checkout that shares this repository's object store", "git worktree add --detach "+locator+" HEAD")
	}
	if wt.GitDir != repo.GitDir {
		return nil, errs.New("E_HOST_UNREACHABLE", "worktree does not share this repository's object store", abs,
			fmt.Sprintf("its git dir is %s, the repository's is %s; trees written there would not be visible here (Article II)", wt.GitDir, repo.GitDir),
			"use a linked worktree: git worktree add --detach "+locator+" HEAD")
	}
	return NewHandle("git-worktree", locator, tree, digest.Digest{}, wt), nil
}

// Release does nothing to the worktree; the attempt's release is a ledger event.
func (GitWorktree) Release(h *Handle) error { return nil }

// Worktree exposes the attached worktree for stamping.
func (h *Handle) Worktree() *gitstore.Repo { return h.wt }
