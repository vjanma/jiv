package verbs

import (
	"context"
	"fmt"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/repo"
)

// Verdict is the read-only policy verdict for one claim — the forge-mode
// evaluation core (WS2.6, decided C-6: the same evaluation core as local
// mode, exposed through the registry's surfaces). EvaluateVerdict records
// nothing and moves nothing; the caller decides what the verdict means
// (the forge check delivery, WS8.1).
type Verdict struct {
	Decision  string
	Policy    PolicyRef
	Unmet     []string
	Satisfied int
	Required  int
	Route     string
}

// EvaluateVerdict resolves the claim, applies the claim's state machine,
// loads the repo's policy, classifies the tier, checks staleness against the
// durable line (FR-504), and evaluates the tier's rules over the recorded
// receipts. It appends no node — the ledger head is unchanged — and never
// fast-forwards a ref.
//
// A claim the gate already admitted reads its recorded admission: the check
// reflects what the ledger decided (G-4 — at most one admission), not a
// second evaluation that could disagree with it.
func EvaluateVerdict(ctx context.Context, r *repo.Repo, claimID string) (Verdict, error) {
	cl, err := resolveNode(ctx, r, claimID, "claim")
	if err != nil {
		return Verdict{}, err
	}
	state, err := r.Graph.ClaimState(ctx, cl.ID)
	if err != nil {
		return Verdict{}, err
	}
	switch state {
	case "admitted":
		return recordedAdmission(ctx, r, cl)
	case "superseded", "lost", "revoked":
		return Verdict{}, errs.New("E_STALE", "claim is "+state+" and not admissible", cl.ID,
			"only a recorded or routed claim, or one whose checks passed, can be admitted (state machines)", "jiv why "+short(cl.ID)+" shows what replaced it")
	}
	pol, err := r.Policy()
	if err != nil {
		return Verdict{}, err
	}
	tier, _, _, err := classifyClaim(r.Git, pol, cl)
	if err != nil {
		return Verdict{}, err
	}
	// Staleness (FR-504): the base must be the durable line's tree.
	baseMap, _ := cl.Pred()["base"].(map[string]any)
	base := digestFrom(baseMap["tree"])
	durable, ok, err := r.DurableTree(ctx)
	if err != nil {
		return Verdict{}, err
	}
	if ok && durable != base {
		return Verdict{}, errs.New("E_STALE", "claim's base is not the durable line's current tree",
			fmt.Sprintf("base %s, durable %s at %s", base.Value[:12], durable.Value[:12], r.DurableRef()),
			"verification is bound to the base (FR-504, decided C-5): rebase the attempt onto the current base, claim again, and re-verify checks whose inputs changed (memoized ones are reused)",
			"git -C <worktree> rebase "+r.DurableRef()+" && jiv claim --attempt <attempt> --stamp && jiv verify <new-claim>")
	}
	receipts, err := r.Graph.ReceiptsFor(ctx, cl.ID)
	if err != nil {
		return Verdict{}, err
	}
	decision, unmet, satisfied, route := evaluate(r, pol, tier, cl, receipts)
	return Verdict{
		Decision:  decision,
		Policy:    policyRef(pol, tier.Name),
		Unmet:     unmet,
		Satisfied: len(satisfied),
		Required:  len(tier.RequireCheck),
		Route:     route,
	}, nil
}

// recordedAdmission reads the verdict the ledger already recorded for an
// admitted claim.
func recordedAdmission(ctx context.Context, r *repo.Repo, cl *graph.Node) (Verdict, error) {
	adm, err := r.Graph.AdmissionFor(ctx, cl.ID)
	if err != nil {
		return Verdict{}, err
	}
	if adm == nil {
		return Verdict{}, errs.Internal(fmt.Errorf("claim %s is admitted but no admission is recorded", cl.ID))
	}
	p := adm.Pred()
	polMap, _ := p["policy"].(map[string]any)
	satisfied, _ := p["satisfied_by"].([]any)
	v := Verdict{Decision: str(p["decision"]), Satisfied: len(satisfied)}
	if polMap != nil {
		v.Policy = PolicyRef{Name: str(polMap["name"]), Version: intOf(polMap["version"]), Tier: str(polMap["tier"])}
	}
	if routeMap, ok := p["route"].(map[string]any); ok {
		v.Route = str(routeMap["role"])
	}
	return v, nil
}

// intOf reads a JSON number (float64 after a round-trip) as an int.
func intOf(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}
