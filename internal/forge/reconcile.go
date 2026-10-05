package forge

// Reconcile projects recorded admissions onto the durable line (Article I:
// the ledger is the graph; git is its projection). admit records the
// admission before it moves the ref, so a move that fails — a crash, a
// refused push, a lost connection to a hosted remote — leaves an admission
// whose commit the durable line does not yet carry. Publication is never a
// second ledger row: it is read from git each pass. An admission is
//
//   published  the durable ref contains its commit (equal or descendant);
//   pending    the ref is an ancestor of the commit, so a fast-forward can
//              still project it (with --apply, reconcile performs that move);
//   stranded   the ref moved elsewhere, so no fast-forward can project it
//              without rewriting the line. Stranded admissions are findings
//              for a person; reconcile never forces a ref.
//
// Moves are compare-and-swap: the expected old head is the one just read,
// and a remote refuses any non-fast-forward. A refused move stays pending
// and is reported, never read as published. Passes are idempotent.

import (
	"context"
	"fmt"
	"strings"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
)

const (
	ProjectionPublished   = "published"
	ProjectionPending     = "pending"
	ProjectionStranded    = "stranded"
	ProjectionRevoked     = "revoked"
	ProjectionUnprojected = "unprojected" // admitted without a stamped commit; nothing to project

	ActionProjected = "projected"
	ActionFailed    = "move_failed"
)

// AdmissionRecord is one admit-decision admission as reconcile needs it.
type AdmissionRecord struct {
	Admission string `json:"admission"`
	Claim     string `json:"claim"`
	Ref       string `json:"ref,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Revoked   bool   `json:"-"`
}

// AdmissionSource lists admit-decision admissions in ledger order.
type AdmissionSource interface {
	Admissions(ctx context.Context) ([]AdmissionRecord, error)
}

// Projection is the durable line reconcile reads and moves: the local
// repository, or a hosted remote such as an Artifacts repository.
type Projection interface {
	// Head returns the commit ref points at, and false when ref is absent.
	Head(ref string) (string, bool, error)
	// Contains reports whether ancestor is reachable from descendant.
	Contains(ancestor, descendant string) bool
	// Move fast-forwards ref from expected to commit, refusing otherwise.
	Move(ref, expected, commit string) error
}

// ReconcileEntry is one admission's outcome.
type ReconcileEntry struct {
	AdmissionRecord
	Head   string `json:"head,omitempty"` // the durable ref when classified
	State  string `json:"state"`
	Action string `json:"action,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ReconcileResult is what `jiv forge reconcile` prints.
type ReconcileResult struct {
	Admissions []ReconcileEntry `json:"admissions"`
	Published  int              `json:"published"`
	Pending    int              `json:"pending"`
	Stranded   int              `json:"stranded"`
	Projected  int              `json:"projected"`
}

// Clean reports a durable line that carries every live admission.
func (r ReconcileResult) Clean() bool { return r.Pending == 0 && r.Stranded == 0 }

// Summary is the one-line stderr text for a line that is not clean.
func (r ReconcileResult) Summary() string {
	return fmt.Sprintf("%d admission(s) pending projection, %d stranded: the durable line does not carry every recorded admission", r.Pending, r.Stranded)
}

// Reconcile classifies every admission against the projection in ledger
// order and, when apply is set, fast-forwards each pending one. Order
// matters: projecting an earlier admission first lets a later one that
// stacks on it fast-forward from the moved head.
func Reconcile(ctx context.Context, p Projection, src AdmissionSource, apply bool) (ReconcileResult, error) {
	recs, err := src.Admissions(ctx)
	if err != nil {
		return ReconcileResult{}, err
	}
	res := ReconcileResult{Admissions: []ReconcileEntry{}}
	for _, rec := range recs {
		e := ReconcileEntry{AdmissionRecord: rec}
		switch {
		case rec.Revoked:
			e.State = ProjectionRevoked
		case rec.Commit == "" || rec.Ref == "":
			e.State = ProjectionUnprojected
		default:
			head, ok, err := p.Head(rec.Ref)
			if err != nil {
				return ReconcileResult{}, err
			}
			e.Head = head
			switch {
			case !ok:
				e.State = ProjectionStranded
				e.Error = rec.Ref + " does not exist"
			case p.Contains(rec.Commit, head):
				e.State = ProjectionPublished
			case p.Contains(head, rec.Commit):
				e.State = ProjectionPending
				if apply {
					if err := p.Move(rec.Ref, head, rec.Commit); err != nil {
						e.Action = ActionFailed
						e.Error = err.Error()
					} else {
						e.Action = ActionProjected
						e.State = ProjectionPublished
						e.Head = rec.Commit
						res.Projected++
					}
				}
			default:
				e.State = ProjectionStranded
				e.Error = fmt.Sprintf("%s moved to %s, which neither contains nor precedes the admitted commit", rec.Ref, short(head))
			}
		}
		switch e.State {
		case ProjectionPublished:
			res.Published++
		case ProjectionPending:
			res.Pending++
		case ProjectionStranded:
			res.Stranded++
		}
		res.Admissions = append(res.Admissions, e)
	}
	return res, nil
}

// GraphAdmissions adapts the graph to AdmissionSource.
type GraphAdmissions struct {
	G *graph.Graph
}

func (a GraphAdmissions) Admissions(ctx context.Context) ([]AdmissionRecord, error) {
	var out []AdmissionRecord
	err := a.G.Scan(ctx, "admission", func(n *graph.Node) error {
		p := predOf(n)
		if p.str("decision") != "admit" {
			return nil
		}
		rec := AdmissionRecord{Admission: n.ID}
		if ids, err := a.G.Outgoing(ctx, n.ID, "admits"); err != nil {
			return err
		} else if len(ids) > 0 {
			rec.Claim = ids[0]
		}
		prod := p.obj("produced")
		rec.Ref, rec.Commit = prod.str("ref"), prod.obj("commit").str("value")
		rev, err := a.G.RevocationFor(ctx, n.ID)
		if err != nil {
			return err
		}
		rec.Revoked = rev != nil
		out = append(out, rec)
		return nil
	})
	return out, err
}

// LocalProjection is the durable line in this repository.
type LocalProjection struct {
	Repo *gitstore.Repo
}

func (l LocalProjection) Head(ref string) (string, bool, error) {
	c, err := l.Repo.Git("rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil || c == "" {
		return "", false, nil
	}
	return c, true, nil
}

func (l LocalProjection) Contains(ancestor, descendant string) bool {
	return l.Repo.IsAncestor(ancestor, descendant)
}

func (l LocalProjection) Move(ref, expected, commit string) error {
	if l.Repo.CurrentBranchRef() == ref {
		// The checked-out branch moves through the worktree-aware path.
		return l.Repo.FastForward(ref, digest.Digest{Kind: l.Repo.CommitKind(), Value: commit})
	}
	if _, err := l.Repo.Git("update-ref", ref, commit, expected); err != nil {
		return errs.Wrap(err, "E_STALE", "update-ref refused the move", ref)
	}
	return nil
}

// RemoteProjection is the durable line on a configured git remote — a
// hosted repository such as Cloudflare Artifacts. The remote is a name from
// `git remote`, never a URL: credentials stay in git's configuration and
// credential helpers, out of argv and out of every error jiv prints.
type RemoteProjection struct {
	Repo   *gitstore.Repo
	Remote string
}

// trackingRef is where reconcile keeps its view of the remote ref.
func (r RemoteProjection) trackingRef(ref string) string {
	return "refs/jiv/remotes/" + r.Remote + "/" + strings.TrimPrefix(ref, "refs/")
}

func (r RemoteProjection) Head(ref string) (string, bool, error) {
	ls, err := r.Repo.Git("ls-remote", "--exit-code", r.Remote, ref)
	if err != nil || ls == "" {
		if _, uerr := r.Repo.Git("remote", "get-url", r.Remote); uerr != nil {
			return "", false, errs.New("E_HOST_UNREACHABLE", "git remote is not configured", r.Remote,
				"reconcile reads the durable line from a configured remote", "git remote add artifacts <url>  # then: jiv forge reconcile --remote artifacts")
		}
		return "", false, nil
	}
	// Fetch so ancestry questions are answered from local objects.
	if _, err := r.Repo.Git("fetch", "-q", "--no-tags", r.Remote, "+"+ref+":"+r.trackingRef(ref)); err != nil {
		return "", false, errs.Wrap(err, "E_HOST_UNREACHABLE", "fetch from the remote failed", r.Remote)
	}
	c, err := r.Repo.Git("rev-parse", "--verify", "--quiet", r.trackingRef(ref))
	if err != nil {
		return "", false, errs.Wrap(err, "E_INTERNAL", "fetched ref did not resolve", ref)
	}
	return c, true, nil
}

func (r RemoteProjection) Contains(ancestor, descendant string) bool {
	return r.Repo.IsAncestor(ancestor, descendant)
}

// Move pushes without force: the remote's own fast-forward rule is the
// compare-and-swap, so a head that moved since Head read it is refused.
func (r RemoteProjection) Move(ref, expected, commit string) error {
	if _, err := r.Repo.Git("push", "-q", "--no-verify", r.Remote, commit+":"+ref); err != nil {
		return errs.Wrap(err, "E_STALE", "the remote refused the fast-forward", ref)
	}
	_, _ = r.Repo.Git("update-ref", r.trackingRef(ref), commit)
	return nil
}
