// The Postgres-backed conformance checker (T-40, WS6.2): the same golden
// fixtures the local graph runs against, replayed over a fresh provisioned
// tenant schema per fixture. The runner already takes an injected
// conformance.Checker, so backend conformance is this one adapter.
package pg_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"jiv.dev/jiv/conformance"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/ledger/pg"
	"jiv.dev/jiv/internal/sign"
)

type pgChecker struct {
	n int
}

// Handles: ledger-envelope fixtures only, mirroring graph.FixtureChecker.
// Verb-class fixtures carry a verb invocation, not a ledger envelope, and
// are judged in-process through the action registry's own checker — running
// them against a ledger backend would judge nothing (WS10.3).
func (pgChecker) Handles(f *conformance.Fixture) bool { return f.Type != conformance.TypeVerb }

// Run implements conformance.Checker, mirroring graph.FixtureChecker with
// a Postgres ledger instead of an in-memory SQLite one.
func (c *pgChecker) Run(f *conformance.Fixture) conformance.Result {
	ctx := context.Background()
	c.n++
	schema := fmt.Sprintf("conf_%d_%d", c.n, time.Now().UnixNano())
	defer dropSchema(schema)
	if err := pg.Provision(ctx, adminDSN, schema, appRole); err != nil {
		return conformance.Result{Code: "E_LEDGER_SETUP", Err: err}
	}
	store, err := pg.Open(ctx, appDSN, schema)
	if err != nil {
		return conformance.Result{Code: "E_LEDGER_SETUP", Err: err}
	}
	defer store.Close()
	keys, err := sign.StaticKeys(f.Keys)
	if err != nil {
		return conformance.Result{Code: "E_LEDGER_SETUP", Err: err}
	}
	now, err := time.Parse(time.RFC3339, f.Now)
	if err != nil {
		return conformance.Result{Code: "E_LEDGER_SETUP", Err: err}
	}
	opts := graph.Options{Keys: keys, Now: func() time.Time { return now }}
	if f.DurableTree != nil {
		dt := digest.Digest{Kind: f.DurableTree.Kind, Value: f.DurableTree.Value}
		opts.DurableTree = func(context.Context) (digest.Digest, bool, error) { return dt, true, nil }
	}
	g, err := graph.Open(store, opts)
	if err != nil {
		return conformance.Result{Code: "E_LEDGER_SETUP", Err: err}
	}
	for i, env := range f.Ledger {
		if _, err := g.Append(ctx, env); err != nil {
			return conformance.Result{Code: "E_LEDGER_SETUP", Err: errs.Newf("E_LEDGER_SETUP", "prior node rejected", "", "", "ledger[%d]: %v", i, err)}
		}
	}
	n, err := g.Append(ctx, f.Input)
	if err != nil {
		return conformance.Result{Code: errs.Code(err), Err: err}
	}
	res := conformance.Result{}
	if n.Kind == "receipt" {
		res.Status = g.ReceiptStatus(n)
	}
	return res
}

// TestConformancePostgres (WS10.3): the full golden corpus replays against
// the Postgres ledger — same fixtures, same judgment, different backend
// (NFR-02: corruption refusal and chain semantics identical across backends;
// SC-06: the suite is the gate on every backend). Fixtures outside the
// checker's class are skipped visibly, never passed.
func TestConformancePostgres(t *testing.T) {
	conformance.RunAll(t, &pgChecker{})
}
