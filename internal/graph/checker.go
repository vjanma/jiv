package graph

import (
	"context"
	"time"

	"jiv.dev/jiv/conformance"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/sign"
)

// FixtureChecker runs conformance fixtures against a fresh in-memory graph.
type FixtureChecker struct{}

// Handles: this checker judges ledger-envelope fixtures only. Verb-level
// fixtures (type "verb") carry a verb input, not an envelope, and are
// judged through the action registry by the verb checker.
func (FixtureChecker) Handles(f *conformance.Fixture) bool { return f.Type != conformance.TypeVerb }

// Run implements conformance.Checker.
func (FixtureChecker) Run(f *conformance.Fixture) conformance.Result {
	ctx := context.Background()
	store, err := ledger.Open(":memory:")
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
	opts := Options{Keys: keys, Now: func() time.Time { return now }}
	if f.DurableTree != nil {
		dt := digest.Digest{Kind: f.DurableTree.Kind, Value: f.DurableTree.Value}
		opts.DurableTree = func(context.Context) (digest.Digest, bool, error) { return dt, true, nil }
	}
	g, err := Open(store, opts)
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
