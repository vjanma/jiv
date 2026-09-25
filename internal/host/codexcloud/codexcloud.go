// Package codexcloud is the third host adapter (T-61, C-1): Codex cloud
// tasks. A cloud run becomes evidence the way any other attempt does: the
// adapter resolves the task through a TaskSource, localizes the vendor's
// base and candidate trees into the repository's own git object store (jiv
// owns no bytes outside it — Article II), and lets the existing claim,
// stamp, verify, and admit verbs run unchanged.
//
// Three vendor surfaces sit behind the TaskSource boundary, keyed by
// locator scheme codex://<surface>/<owner>/<name>/<task>:
//
//   - agents-api — hosted Agents API sessions (public beta, Sep 2026).
//     Per-session event-stream availability is not yet established in
//     primary docs (spec open question O2); an absent stream degrades
//     coverage to tree-only (FR-204), never an error.
//   - sdk — self-hosted Codex runs (SDK / app-server / codex exec), the
//     one surface with a full streamed event run.
//   - github — ChatGPT-product cloud tasks observed through their PR
//     projection. No vendor task API exists for product tasks; base and
//     candidate trees come from the recorded tree projection, and the
//     surface supplies no events and no final message (GAPS.md).
//
// The locator's base tree is authoritative — baseRev never chooses the
// content — but when it resolves it parents the provisioned workspace
// commit, so a stamped claim descends from the durable line and admission
// can fast-forward (FR-504).
//
// Everything the adapter writes lives inside the repository's content
// store; the only external I/O is the vendor HTTP fetch, the repo's first
// network code (DECISIONS.md). Fetched objects must hash back to the
// digest the TaskSource reported; a mismatch is E_TREE_MISMATCH before
// anything can reach a claim.
package codexcloud

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/host"
)

// Kind is the host-adapter registry name for this adapter.
const Kind = "codex-cloud"

func init() { host.Register(Adapter{}) }

// Adapter is the codex-cloud host adapter. It talks to no vendor directly;
// each method resolves the Handle's locator to a TaskSource (source.go)
// and delegates.
type Adapter struct{}

// Kind implements host.Adapter.
func (Adapter) Kind() string { return Kind }

// Base returns the Handle's base — the vendor tree localized at Attach.
func (Adapter) Base(h *host.Handle) digest.Digest { return h.Base }

// Attach resolves the task, localizes the vendor's base tree into the
// repository's object store, and provisions a workspace at it, so the
// Handle carries the shape the verbs expect. The vendor task's base tree
// is the content — baseRev never chooses it — but it parents the
// workspace commit when it resolves, so stamped commits descend from the
// durable line and admission can fast-forward (see provisionWorkspace).
func (Adapter) Attach(ctx context.Context, repo *gitstore.Repo, locator, baseRev string) (*host.Handle, error) {
	if repo.TreeKind() != digest.KindGitTreeSHA1 {
		return nil, errs.New("E_HOST_UNREACHABLE",
			"vendor trees are recorded as sha1 git trees; this repository hashes trees with "+repo.TreeKind(),
			locator, "", "")
	}
	ref, err := parseLocator(locator)
	if err != nil {
		return nil, err
	}
	src, err := sourceFor(ref)
	if err != nil {
		return nil, err
	}
	info, err := src.Task(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := fetchAndVerifyTree(ctx, repo, info.Base); err != nil {
		return nil, err
	}
	wt, baseCommit, err := provisionWorkspace(repo, locator, info.Base, baseRev)
	if err != nil {
		return nil, err
	}
	return host.NewHandle(Kind, locator, info.Base, baseCommit, wt), nil
}

// Snapshot re-resolves the task from its TaskSource — it never assumes a
// local worktree survived — fetches the candidate tree closure into the
// object store, and returns the digest the claim will record.
func (Adapter) Snapshot(h *host.Handle) (digest.Digest, error) {
	ref, err := parseLocator(h.Locator)
	if err != nil {
		return digest.Digest{}, err
	}
	src, err := sourceFor(ref)
	if err != nil {
		return digest.Digest{}, err
	}
	info, err := src.Task(context.Background(), ref)
	if err != nil {
		return digest.Digest{}, err
	}
	if err := fetchAndVerifyTree(context.Background(), h.Worktree(), info.Candidate); err != nil {
		return digest.Digest{}, err
	}
	return info.Candidate, nil
}

// Events fetches the allowlisted action-evidence stream for the run. An
// empty or absent stream is nil, nil — coverage degrades to tree-only
// (FR-204), never an error.
func (Adapter) Events(h *host.Handle) ([]host.Event, error) {
	ref, err := parseLocator(h.Locator)
	if err != nil {
		return nil, err
	}
	src, err := sourceFor(ref)
	if err != nil {
		return nil, err
	}
	return src.Events(context.Background(), ref)
}

// Gaps reports the loss intervals the vendor's own seq numbering records
// (FR-502, the WS4.1 coverage-gap semantics on the cloud surface): when the
// stream skips sequence numbers, events were lost mid-attempt and the jump
// bounds the interval. A contiguous stream — or a product surface that
// ships no stream at all — reports none; only the vendor's word ever
// produces a gap.
func (a Adapter) Gaps(h *host.Handle) ([][2]string, error) {
	ref, err := parseLocator(h.Locator)
	if err != nil {
		return nil, err
	}
	src, err := sourceFor(ref)
	if err != nil {
		return nil, err
	}
	events, err := src.Events(context.Background(), ref)
	if err != nil {
		return nil, err
	}
	return gapsFromEvents(events), nil
}

// RationaleText exposes the task's final assistant message as
// adapter-extracted rationale — the first host that can supply C-4's
// second source. Errors surface as absence (ok == false): the vendor was
// reachable when Attach ran, and the claim falls back to producer-supplied
// rationale rather than composing text.
func (Adapter) RationaleText(h *host.Handle) (string, bool) {
	ref, err := parseLocator(h.Locator)
	if err != nil {
		return "", false
	}
	src, err := sourceFor(ref)
	if err != nil {
		return "", false
	}
	info, err := src.Task(context.Background(), ref)
	if err != nil {
		return "", false
	}
	return info.FinalMessage, info.FinalMessage != ""
}

// Materialize is deferred to T-53: only adopt --from-claim uses it, and
// that flow is itself unimplemented. Fail closed, name the task.
func (Adapter) Materialize(repo *gitstore.Repo, tree digest.Digest, locator string) (string, error) {
	_ = repo
	_ = locator
	return "", errs.New("E_NOT_IMPLEMENTED",
		"materializing a cloud workspace from a tree is T-53 (adopt --from-claim)", tree.String(), "", "")
}

// Release removes the provisioned workspace. Idempotent: releasing an
// already-released (or never-provisioned) handle is a no-op. The object
// store keeps everything — only the ephemeral checkout goes.
func (Adapter) Release(h *host.Handle) error {
	wt := h.Worktree()
	if wt == nil {
		return nil
	}
	if _, err := os.Stat(wt.Dir); os.IsNotExist(err) {
		return nil
	}
	// Run against the git dir, not from inside the tree being removed.
	cmd := exec.Command("git", "--git-dir", wt.GitDir, "worktree", "remove", "--force", wt.Dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return errs.Wrap(err, "E_INTERNAL", "releasing the codex-cloud workspace failed", strings.TrimSpace(string(out)))
	}
	return nil
}

// fetchAndVerifyTree localizes a vendor tree closure into the repository's
// object store. Every fetched object is hash-verified (hashBack) before it
// is written, so a tampered fixture dies as E_TREE_MISMATCH before it can
// reach a claim; an object the vendor no longer serves is E_TREE_EXPIRED.
func fetchAndVerifyTree(ctx context.Context, repo *gitstore.Repo, want digest.Digest) error {
	client, err := newVendorClient()
	if err != nil {
		return err
	}
	if repo.ObjectExists(want.Value) {
		return nil // already localized: the content store is the verification
	}
	return fetchTreeClosure(ctx, client, repo, want.Value, map[string]bool{})
}

// fetchTreeClosure fetches one git object and, for trees and commits, its
// children, writing each verified object into the store. Children are
// fetched before their parent so a partial closure leaves nothing
// complete-looking behind.
func fetchTreeClosure(ctx context.Context, client *vendorClient, repo *gitstore.Repo, oid string, seen map[string]bool) error {
	if seen[oid] || repo.ObjectExists(oid) {
		return nil
	}
	seen[oid] = true
	b, err := client.getObject(ctx, oid)
	if err != nil {
		return err
	}
	typ, err := objectType(b)
	if err != nil {
		return err
	}
	switch typ {
	case "blob":
	case "tree":
		entries, err := treeEntryList(stripHeader(b))
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.Oid == "" { // gitlink: no object in the vendor store
				continue
			}
			if err := fetchTreeClosure(ctx, client, repo, e.Oid, seen); err != nil {
				return err
			}
		}
	case "commit":
		tid, err := commitTreeOid(stripHeader(b))
		if err != nil {
			return err
		}
		if err := fetchTreeClosure(ctx, client, repo, tid, seen); err != nil {
			return err
		}
	default:
		return errs.New("E_TREE_MISMATCH", "unexpected git object type from the vendor", typ, oid, "")
	}
	return writeObject(repo, typ, b)
}

// stripHeader removes the "<type> <size>\0" header of a raw git object.
func stripHeader(b []byte) []byte {
	if nul := bytes.IndexByte(b, 0); nul >= 0 {
		return b[nul+1:]
	}
	return b
}

// writeObject stores raw git object bytes in the repository's content
// store (D-21: git shells out; the HTTP client is the only new surface).
func writeObject(repo *gitstore.Repo, typ string, b []byte) error {
	cmd := exec.Command("git", "hash-object", "-w", "-t", typ, "--stdin")
	cmd.Dir = repo.Dir
	// hash-object reads the object BODY and builds the header itself; the
	// vendor stream carries a complete loose-object stream, so strip it.
	cmd.Stdin = bytes.NewReader(stripHeader(b))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return errs.New("E_INTERNAL", "hash-object failed", strings.TrimSpace(string(out)), err.Error(), "")
	}
	return nil
}

// provisionWorkspace materializes a worktree at the vendor base tree
// inside the repository, so the Handle carries the shape the verbs expect.
// The base is a vendor TREE, not a commit: the workspace commit that roots
// it is jiv-authored plumbing — the tree is the vendor's word, the commit
// is what jiv provisioned from it. That plumbing commit parents the
// durable line's commit when baseRev resolves, so a stamped claim descends
// from the durable line and admit's fast-forward (FR-504) has the ancestry
// it requires; a root workspace commit would make every claim unadmittable.
// A ref that does not resolve (an unborn line, a caller without one) leaves
// a root commit — the staleness guard at admit still binds the base tree.
// Re-attaching reuses the existing
// workspace for the same repository and locator (adopt → claim → admit on
// one machine), so stamped commits and reads land where they were
// provisioned; a stale path that belongs to a different repository is
// refused, never reused.
func provisionWorkspace(repo *gitstore.Repo, locator string, base digest.Digest, baseRev string) (*gitstore.Repo, digest.Digest, error) {
	dir := worktreePath(repo, locator)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		wt, err := gitstore.OpenWorktree(dir)
		if err != nil {
			return nil, digest.Digest{}, errs.Wrap(err, "E_INTERNAL", "reopening the provisioned workspace failed", dir)
		}
		commit, err := wt.Git("rev-parse", "HEAD")
		if err != nil {
			return nil, digest.Digest{}, errs.Wrap(err, "E_INTERNAL", "provisioned workspace has no HEAD", dir)
		}
		return wt, digest.Digest{Kind: wt.CommitKind(), Value: strings.TrimSpace(commit)}, nil
	}
	// Plumbing ancestry, not content: the parent only lets a stamped commit
	// descend from the durable line. A ref that does not resolve (an unborn
	// line, a caller without one) leaves a root commit; the base TREE — the
	// vendor's word — is unaffected either way.
	args := []string{"commit-tree", base.Value, "-m",
		"jiv: codex-cloud workspace at base tree " + base.Value + " (" + locator + ")"}
	if baseRev != "" {
		if parent, err := repo.CommitOf(baseRev); err == nil && parent.Value != "" {
			args = append(args, "-p", parent.Value)
		}
	}
	commit, err := repo.Git(args...)
	if err != nil {
		return nil, digest.Digest{}, errs.Wrap(err, "E_INTERNAL", "provisioning the workspace commit failed", "")
	}
	commit = strings.TrimSpace(commit)
	if err := repo.AddWorktree(dir, commit); err != nil {
		return nil, digest.Digest{}, err
	}
	wt, err := gitstore.OpenWorktree(dir)
	if err != nil {
		return nil, digest.Digest{}, errs.Wrap(err, "E_INTERNAL", "opening the provisioned workspace failed", dir)
	}
	return wt, digest.Digest{Kind: wt.CommitKind(), Value: commit}, nil
}

// worktreePath derives a stable workspace path from the repository and
// locator: the same attempt re-attaches to the same workspace on one
// machine, and different repositories never share one. Ephemeral by
// design — the claim re-fetches vendor state; nothing outside the
// repository depends on the path surviving.
func worktreePath(repo *gitstore.Repo, locator string) string {
	sum := sha1.Sum([]byte(repo.GitDir + "\x00" + locator))
	return filepath.Join(os.TempDir(), "jiv-codexcloud-"+hex.EncodeToString(sum[:8]))
}
