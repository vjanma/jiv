package verbs

import (
	"context"
	"fmt"
	"strings"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/host"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/repo"
)

// AdmitIn is the input of jiv admit (FR-503, FR-504, FR-506..508).
type AdmitIn struct {
	Claim  string `json:"claim,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// AdmitOut is the output of jiv admit.
type AdmitOut struct {
	Claim     string       `json:"claim"`
	Decision  string       `json:"decision"`
	Policy    PolicyRef    `json:"policy"`
	Unmet     []string     `json:"unmet"`
	UnmetWhy  string       `json:"unmet_empty_because,omitempty"`
	Route     *RouteOut    `json:"route,omitempty"`
	Text      string       `json:"text"`
	Admission string       `json:"admission,omitempty"`
	Produced  *ProducedOut `json:"produced,omitempty"`
	State     string       `json:"state"`
	Intent    IntentState  `json:"intent"`
	Siblings  []SiblingOut `json:"siblings"`
	Receipts  []string     `json:"satisfied_by"`
	Mode      string       `json:"mode"`
}

// RouteOut names the human route.
type RouteOut struct {
	Role string `json:"role"`
}

// ProducedOut is the durable-line commit an admission produced.
type ProducedOut struct {
	Commit digest.Digest `json:"commit"`
	Ref    string        `json:"ref"`
	Mover  string        `json:"mover"`
}

// IntentState reports the intent after admission.
type IntentState struct {
	Intent string `json:"intent"`
	State  string `json:"state"`
}

// SiblingOut is a sibling claim and its outcome.
type SiblingOut struct {
	Claim string `json:"claim"`
	State string `json:"state"`
	// Redacted marks a position the caller may not see (FR-703); it is
	// never set outside the why walk and never renders as a field.
	Redacted bool `json:"-"`
}

const exAdmit = `jiv admit <claim-id> --mode local`

var admitVerb = action.Verb[AdmitIn, AdmitOut]{
	Name:    "admit",
	Summary: "Evaluate the policy tier over a claim's receipts and, in local mode, fast-forward the durable line to the stamped commit.",
	Example: exAdmit,
	Run:     runAdmit,
}

func runAdmit(c *action.Call, in AdmitIn) (AdmitOut, error) {
	r, ctx, err := env(c)
	if err != nil {
		return AdmitOut{}, err
	}
	if in.Mode == "" {
		in.Mode = "local"
	}
	if in.Mode != "local" {
		return AdmitOut{}, errs.New("E_NOT_IMPLEMENTED", "only --mode local is implemented in this build", in.Mode,
			"forge mode (FR-505, FR-506; tasks T-41, T-43) records admissions from the forge's merge event; this build stops before Phase 4",
			exAdmit)
	}
	cl, err := resolveNode(ctx, r, in.Claim, "claim")
	if err != nil {
		if in.Claim == "" {
			return AdmitOut{}, errs.New("E_SCHEMA", "claim is required", "claim", "admit decides one claim (FR-503)", exAdmit)
		}
		return AdmitOut{}, err
	}
	state, err := r.Graph.ClaimState(ctx, cl.ID)
	if err != nil {
		return AdmitOut{}, err
	}
	switch state {
	case "admitted":
		adm, _ := r.Graph.AdmissionFor(ctx, cl.ID)
		return AdmitOut{}, errs.New("E_DUPLICATE_ADMISSION", "claim is already admitted", adm.ID,
			"at most one admission per claim (G-4)", "jiv why "+short(cl.ID))
	case "superseded", "lost", "revoked":
		return AdmitOut{}, errs.New("E_STALE", "claim is "+state+" and not admissible", cl.ID,
			"only a recorded or routed claim, or one whose checks passed, can be admitted (state machines)", "jiv why "+short(cl.ID)+" shows what replaced it")
	}
	pol, err := r.Policy()
	if err != nil {
		return AdmitOut{}, err
	}
	policyNode, err := ensurePolicyNode(ctx, r, pol)
	if err != nil {
		return AdmitOut{}, err
	}
	_ = policyNode
	tier, _, _, err := classifyClaim(r.Git, pol, cl)
	if err != nil {
		return AdmitOut{}, err
	}
	// Staleness (FR-504): the base must be the durable line's tree.
	baseMap, _ := cl.Pred()["base"].(map[string]any)
	base := digestFrom(baseMap["tree"])
	durable, ok, err := r.DurableTree(ctx)
	if err != nil {
		return AdmitOut{}, err
	}
	if ok && durable != base {
		return AdmitOut{}, errs.New("E_STALE", "claim's base is not the durable line's current tree",
			fmt.Sprintf("base %s, durable %s at %s", base.Value[:12], durable.Value[:12], r.DurableRef()),
			"verification is bound to the base (FR-504, decided C-5): rebase the attempt onto the current base, claim again, and re-verify checks whose inputs changed (memoized ones are reused)",
			"git -C <worktree> rebase "+r.DurableRef()+" && jiv claim --attempt <attempt> --stamp && jiv verify <new-claim>")
	}
	receipts, err := r.Graph.ReceiptsFor(ctx, cl.ID)
	if err != nil {
		return AdmitOut{}, err
	}
	decision, unmet, satisfied, route := evaluate(r, pol, tier, cl, receipts)
	out := AdmitOut{Claim: cl.ID, Decision: decision, Policy: policyRef(pol, tier.Name), Unmet: unmet, Receipts: satisfied, Mode: in.Mode, Siblings: []SiblingOut{}}
	if route != "" {
		out.Route = &RouteOut{Role: route}
	}
	if len(unmet) == 0 {
		out.UnmetWhy = "every rule of tier " + tier.Name + " is satisfied"
	}
	pred := map[string]any{
		"policy":       map[string]any{"name": pol.Name, "version": pol.Version, "tier": tier.Name},
		"satisfied_by": satisfied,
		"decision":     decision,
		"mode":         in.Mode,
		"created":      r.NowString(),
	}
	if len(unmet) > 0 {
		pred["unmet"] = unmet
	}
	if route != "" {
		pred["route"] = map[string]any{"role": route}
	}
	intentID := str(cl.Pred()["intent"].(map[string]any)["id"])
	if decision == "admit" {
		produced, err := produceCommit(ctx, r, cl, in.Commit)
		if err != nil {
			return AdmitOut{}, err
		}
		if produced != nil {
			pred["produced"] = map[string]any{"commit": produced.Commit, "ref": produced.Ref, "mover": produced.Mover}
			out.Produced = produced
		}
	}
	signer, err := r.Signer(r.Principal())
	if err != nil {
		return AdmitOut{}, err
	}
	// The admission is recorded before the ref moves (Article I: the ledger
	// is the graph; the git commit is its projection). A fast-forward that
	// fails after the record exists reports the admission id so the ref can
	// be moved by hand.
	n, err := r.Graph.Write(ctx, signer, "admission", []map[string]any{graph.SubjectOfNode("claim", cl.ID)}, pred)
	if err != nil {
		return AdmitOut{}, err
	}
	out.Admission = n.ID
	if out.Produced != nil {
		if err := r.Git.FastForward(out.Produced.Ref, out.Produced.Commit); err != nil {
			e := errs.Wrap(err, "E_STALE", "admission recorded but the durable ref did not move", "")
			e.WhatFailed = "admission " + n.ID + " is in the ledger; " + e.WhatFailed
			e.Example = "git update-ref " + out.Produced.Ref + " " + out.Produced.Commit.Value + "   # projects the recorded admission"
			return AdmitOut{}, e
		}
	}
	switch decision {
	case "admit":
		out.Text = fmt.Sprintf("admitted under policy %s (tier %s, %d of %d checks)", pol.Ref(), tier.Name, len(satisfied), len(tier.RequireCheck))
		if out.Produced == nil {
			out.Text += "; no stamped commit found, so the durable line was not moved (claim without --stamp)"
		} else {
			out.Text += fmt.Sprintf("; %s fast-forwarded to %s", out.Produced.Ref, out.Produced.Commit.Value[:12])
		}
		out.State = "admitted"
		// FR-507: siblings are lost; their tree refs keep their TTL (D-24).
		sibs, _ := r.Graph.ClaimsFor(ctx, intentID)
		for _, s := range sibs {
			if s.ID == cl.ID {
				continue
			}
			st, _ := r.Graph.ClaimState(ctx, s.ID)
			out.Siblings = append(out.Siblings, SiblingOut{Claim: s.ID, State: st})
		}
		// Release the intent's leases when it is fulfilled (D-26).
		if st, _ := r.Graph.IntentState(ctx, intentID); st == "fulfilled" {
			held, _ := r.Graph.LeasesHeldBy(ctx, intentID)
			for _, l := range held {
				_ = leaseEvent(ctx, r, l.ID, "lease.release", 0)
			}
		}
	case "route":
		out.Text = fmt.Sprintf("routed under policy %s (tier %s): requires approval by role %s", pol.Ref(), tier.Name, route)
		out.State = "routed"
	default:
		out.Text = fmt.Sprintf("denied under policy %s (tier %s): unmet %s", pol.Ref(), tier.Name, strings.Join(unmet, "; "))
		out.State = "denied"
	}
	ist, _ := r.Graph.IntentState(ctx, intentID)
	out.Intent = IntentState{Intent: intentID, State: ist}
	return out, nil
}

// evaluate applies the tier's rules over the receipts (FR-503).
func evaluate(r *repo.Repo, pol *policy.Policy, tier *policy.Tier, cl *graph.Node, receipts []*graph.Node) (decision string, unmet, satisfied []string, route string) {
	unmet = []string{}
	satisfied = []string{}
	producer, _ := cl.Pred()["producer"].(map[string]any)
	model, _ := producer["model_asserted"].(map[string]any)
	producerFamily := str(model["family"])
	producerPrincipal := str(producer["principal"])
	dimension := "identity"
	if tier.RequireDistinctVerifier != nil {
		dimension = tier.RequireDistinctVerifier.Dimension
	}
	for _, req := range tier.RequiredChecks() {
		var best *graph.Node
		var why []string
		for _, rc := range receipts {
			p := rc.Pred()
			chk, _ := p["check"].(map[string]any)
			if str(chk["id"]) != req.Check {
				continue
			}
			status := r.Graph.ReceiptStatus(rc)
			if status != "pass" {
				why = append(why, short(rc.ID)+" is "+status)
				continue
			}
			if req.VersionMin != "" && str(chk["version"]) < req.VersionMin {
				why = append(why, short(rc.ID)+" check version "+str(chk["version"])+" below "+req.VersionMin)
				continue
			}
			ver, _ := p["verifier"].(map[string]any)
			switch dimension {
			case "model_family":
				vf := str(ver["model_family"])
				if vf == "" || producerFamily == "" || vf == producerFamily {
					why = append(why, short(rc.ID)+" verifier model family "+orNone(vf)+" is not distinct from producer family "+orNone(producerFamily))
					continue
				}
			case "principal":
				if str(ver["id"]) == producerPrincipal {
					why = append(why, short(rc.ID)+" verifier equals the producer's principal")
					continue
				}
			}
			best = rc
			break
		}
		if best == nil {
			reason := "no receipt"
			if len(why) > 0 {
				reason = strings.Join(why, ", ")
			}
			unmet = append(unmet, fmt.Sprintf("require_check %s: %s", req.Check, reason))
			continue
		}
		satisfied = append(satisfied, best.ID)
	}
	if tier.RequireSecondOpinion != nil {
		unmet = append(unmet, "require_second_opinion: no second-opinion verifier in this build (T-33)")
	}
	if tier.RequireRegeneration != nil {
		unmet = append(unmet, "require_regeneration: no regeneration verifier in this build (T-62)")
	}
	if len(unmet) > 0 {
		return "deny", unmet, satisfied, ""
	}
	if tier.RequireHuman != nil {
		return "route", unmet, satisfied, tier.RequireHuman.Role
	}
	return "admit", unmet, satisfied, ""
}

// produceCommit finds the stamped commit for the claim and fast-forwards
// the durable ref to it. Without a stamped commit the admission is
// recorded without produced.
func produceCommit(ctx context.Context, r *repo.Repo, cl *graph.Node, explicit string) (*ProducedOut, error) {
	cand, err := cl.SubjectDigest()
	if err != nil {
		return nil, errs.Internal(err)
	}
	var commit digest.Digest
	if explicit != "" {
		commit, err = r.Git.CommitOf(explicit)
		if err != nil {
			return nil, err
		}
	} else {
		producer, _ := cl.Pred()["producer"].(map[string]any)
		hostInfo, _ := producer["host"].(map[string]any)
		adapter, err := host.Get(str(hostInfo["kind"]))
		if err != nil {
			return nil, nil
		}
		h, err := adapter.Attach(ctx, r.Git, str(hostInfo["locator"]), r.DurableRef())
		if err != nil {
			return nil, nil
		}
		commit, err = h.Worktree().CommitOf("HEAD")
		if err != nil {
			return nil, nil
		}
	}
	eq, err := r.Git.TreeEqualsCommitTree(cand, commit)
	if err != nil {
		return nil, err
	}
	if !eq {
		if explicit == "" {
			return nil, nil
		}
		return nil, errs.New("E_TREE_MISMATCH", "commit's tree is not the claim's candidate tree", commit.Value,
			"an admission produces the exact tree the receipts attest (admission protocol step 2)", "jiv claim --attempt <attempt> --stamp, then admit the new claim")
	}
	msg, err := r.Git.CommitMessage(commit.Value)
	if err != nil {
		return nil, err
	}
	if r.Git.CurrentBranchRef() == r.DurableRef() {
		if st, _ := r.Git.Git("status", "--porcelain", "--untracked-files=no"); st != "" {
			return nil, errs.New("E_STALE", "durable worktree has uncommitted changes", r.Root,
				"admission fast-forwards the checked-out durable branch and would clobber them", "commit or stash the changes in the main worktree, then admit again")
		}
	}
	if gitstore.Trailer(msg, "Jiv-Claim") != cl.ID {
		if explicit == "" {
			return nil, nil
		}
		return nil, errs.New("E_TREE_MISMATCH", "commit does not carry this claim's Jiv-Claim trailer", commit.Value,
			"the trailer is the only thing jiv writes into git history and it must name the admitted claim (C-7)", "jiv claim --attempt <attempt> --stamp")
	}
	return &ProducedOut{Commit: commit, Ref: r.DurableRef(), Mover: r.Principal()}, nil
}
