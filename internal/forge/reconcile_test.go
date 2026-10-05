package forge

import (
	"context"
	"testing"

	"jiv.dev/jiv/internal/errs"
)

// fakeProjection is a durable line as a parent map: each commit names its
// parent, so ancestry is a walk. Moves are recorded; a ref listed in reject
// refuses every move (a remote that lost the race).
type fakeProjection struct {
	parent map[string]string
	refs   map[string]string
	reject map[string]bool
	moves  []string
}

func (f *fakeProjection) Head(ref string) (string, bool, error) {
	c, ok := f.refs[ref]
	return c, ok, nil
}

func (f *fakeProjection) Contains(ancestor, descendant string) bool {
	for c := descendant; c != ""; c = f.parent[c] {
		if c == ancestor {
			return true
		}
	}
	return false
}

func (f *fakeProjection) Move(ref, expected, commit string) error {
	if f.reject[ref] || f.refs[ref] != expected {
		return errs.New("E_STALE", "move rejected", ref, "", "")
	}
	f.refs[ref] = commit
	f.moves = append(f.moves, ref+"="+commit)
	return nil
}

type fakeAdmissions []AdmissionRecord

func (f fakeAdmissions) Admissions(ctx context.Context) ([]AdmissionRecord, error) { return f, nil }

// Line: a <- b <- c, and x branches off a (a diverged durable line).
func line() *fakeProjection {
	return &fakeProjection{
		parent: map[string]string{"b": "a", "c": "b", "x": "a"},
		refs:   map[string]string{"refs/heads/main": "a"},
		reject: map[string]bool{},
	}
}

func adm(id, commit string) AdmissionRecord {
	return AdmissionRecord{Admission: id, Claim: "claim-" + id, Ref: "refs/heads/main", Commit: commit}
}

func TestReconcileClassifiesWithoutApply(t *testing.T) {
	p := line()
	p.refs["refs/heads/main"] = "b"
	res, err := Reconcile(context.Background(), p, fakeAdmissions{adm("A1", "a"), adm("A2", "b"), adm("A3", "c")}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{ProjectionPublished, ProjectionPublished, ProjectionPending}
	for i, e := range res.Admissions {
		if e.State != want[i] {
			t.Fatalf("admission %d: state %q, want %q", i, e.State, want[i])
		}
	}
	if len(p.moves) != 0 {
		t.Fatalf("dry run moved refs: %v", p.moves)
	}
	if res.Clean() || res.Pending != 1 {
		t.Fatalf("pending projection must not read clean: %+v", res)
	}
}

func TestReconcileApplyProjectsInLedgerOrder(t *testing.T) {
	p := line()
	res, err := Reconcile(context.Background(), p, fakeAdmissions{adm("A2", "b"), adm("A3", "c")}, true)
	if err != nil {
		t.Fatal(err)
	}
	if p.refs["refs/heads/main"] != "c" || len(p.moves) != 2 {
		t.Fatalf("want main at c after two moves, got %v %v", p.refs, p.moves)
	}
	for _, e := range res.Admissions {
		if e.State != ProjectionPublished || e.Action != ActionProjected {
			t.Fatalf("%+v", e)
		}
	}
	if !res.Clean() || res.Projected != 2 {
		t.Fatalf("%+v", res)
	}
	// Idempotent: a second pass finds everything published and moves nothing.
	p.moves = nil
	res, _ = Reconcile(context.Background(), p, fakeAdmissions{adm("A2", "b"), adm("A3", "c")}, true)
	if len(p.moves) != 0 || res.Projected != 0 || !res.Clean() {
		t.Fatalf("second pass not a no-op: %v %+v", p.moves, res)
	}
}

func TestReconcileStrandedWhenLineDiverged(t *testing.T) {
	p := line()
	p.refs["refs/heads/main"] = "x" // the line moved past a without b
	res, err := Reconcile(context.Background(), p, fakeAdmissions{adm("A2", "b")}, true)
	if err != nil {
		t.Fatal(err)
	}
	e := res.Admissions[0]
	if e.State != ProjectionStranded || e.Action != "" || len(p.moves) != 0 {
		t.Fatalf("diverged admission must strand without a move: %+v %v", e, p.moves)
	}
	if res.Clean() || res.Stranded != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestReconcileMissingRefStrands(t *testing.T) {
	p := line()
	delete(p.refs, "refs/heads/main")
	res, _ := Reconcile(context.Background(), p, fakeAdmissions{adm("A2", "b")}, true)
	if res.Admissions[0].State != ProjectionStranded {
		t.Fatalf("%+v", res.Admissions[0])
	}
}

func TestReconcileRejectedMoveStaysPending(t *testing.T) {
	p := line()
	p.reject["refs/heads/main"] = true
	res, err := Reconcile(context.Background(), p, fakeAdmissions{adm("A2", "b")}, true)
	if err != nil {
		t.Fatal(err)
	}
	e := res.Admissions[0]
	if e.State != ProjectionPending || e.Action != ActionFailed || e.Error == "" {
		t.Fatalf("a refused move is reported, never read as published: %+v", e)
	}
	if res.Clean() {
		t.Fatal("refused move read clean")
	}
}

func TestReconcileSkipsRevokedAndUnprojected(t *testing.T) {
	p := line()
	revoked := adm("A2", "b")
	revoked.Revoked = true
	noCommit := AdmissionRecord{Admission: "A9", Claim: "claim-A9"}
	res, _ := Reconcile(context.Background(), p, fakeAdmissions{revoked, noCommit}, true)
	if res.Admissions[0].State != ProjectionRevoked || res.Admissions[1].State != ProjectionUnprojected || len(p.moves) != 0 {
		t.Fatalf("%+v %v", res.Admissions, p.moves)
	}
	if !res.Clean() {
		t.Fatalf("revoked and commit-less admissions are not findings: %+v", res)
	}
}
