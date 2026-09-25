package verbs

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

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
	// Staleness (FR-504): the base must be the durable line's tree. When it
	// is not, the rebased admission (decided C-5) rebases the attempt
	// workspace onto the durable ref, records a superseding claim on the
	// current base, and re-runs its verification — only checks whose
	// memo-key inputs changed between the two bases re-execute (FR-402);
	// unchanged ones reuse memoized executions (D-22). A rebase that cannot
	// be done fails closed and leaves the durable line untouched.
	baseMap, _ := cl.Pred()["base"].(map[string]any)
	base := digestFrom(baseMap["tree"])
	durable, ok, err := r.DurableTree(ctx)
	if err != nil {
		return AdmitOut{}, err
	}
	var memo map[string]any
	if ok && durable != base {
		cl, err = admitRebase(ctx, r, pol, cl, durable)
		if err != nil {
			return AdmitOut{}, err
		}
		cv, err := verifyClaim(ctx, r, pol, cl, nil, 10*time.Minute)
		if err != nil {
			return AdmitOut{}, err
		}
		// FR-506: the verdict accounts for its re-verification — which
		// checks re-ran and which reused memoized executions (D-22).
		reverified, reused := []string{}, []string{}
		for _, ro := range cv.Receipts {
			if ro.Reused {
				reused = append(reused, ro.Check)
			} else {
				reverified = append(reverified, ro.Check)
			}
		}
		memo = map[string]any{"reverified": reverified, "reused": reused, "memo_hits": cv.MemoHits}
	}
	tier, _, _, err := classifyClaim(r.Git, pol, cl)
	if err != nil {
		return AdmitOut{}, err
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
	if memo != nil {
		pred["memo"] = memo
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
		// FR-507: the admission records the sibling claims it displaces,
		// with the reason, so a loss is a record `why` can cite, not only
		// a derived state. Superseded and revoked siblings already carry a
		// stronger truth; admitted ones stay (stacked claims, G-4).
		lost := []map[string]any{}
		sibs, err := r.Graph.ClaimsFor(ctx, intentID)
		if err != nil {
			return AdmitOut{}, err
		}
		for _, s := range sibs {
			if s.ID == cl.ID {
				continue
			}
			st, err := r.Graph.ClaimState(ctx, s.ID)
			if err != nil {
				return AdmitOut{}, err
			}
			switch st {
			case "admitted", "superseded", "revoked":
			default:
				lost = append(lost, map[string]any{"claim": s.ID, "reason": "superseded-by-admission"})
			}
		}
		if len(lost) > 0 {
			pred["lost"] = lost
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
		out.Text = DecisionText("admit", pol.Ref(), tier.Name, len(satisfied), len(tier.RequireCheck), nil, "")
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
		out.Text = DecisionText("route", pol.Ref(), tier.Name, len(satisfied), len(tier.RequireCheck), nil, route)
		out.State = "routed"
	default:
		out.Text = DecisionText("deny", pol.Ref(), tier.Name, 0, len(tier.RequireCheck), unmet, "")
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

// admitRebase implements FR-504's rebased admission (decided C-5): the
// claim's base is not the durable line's tree, so the attempt workspace is
// rebased onto the durable ref, a superseding claim is recorded on the
// current base, and the caller re-verifies it — the engine's memo keys
// decide which checks actually re-execute (FR-402, D-22). Every failure is
// named and leaves the durable line untouched (fail closed, Article VII).
func admitRebase(ctx context.Context, r *repo.Repo, pol *policy.Policy, cl *graph.Node, durable digest.Digest) (*graph.Node, error) {
	cp := cl.Pred()
	producer, _ := cp["producer"].(map[string]any)
	hostInfo, _ := producer["host"].(map[string]any)
	locator := str(hostInfo["locator"])
	if _, err := os.Stat(locator); err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "the attempt workspace is gone; it cannot be rebased", locator,
			"the rebased admission (FR-504) replays the attempt's committed work in its own workspace",
			"re-adopt the host workspace and claim again on the current base")
	}
	adapter, err := host.Get(str(hostInfo["kind"]))
	if err != nil {
		return nil, err
	}
	h, err := adapter.Attach(ctx, r.Git, locator, r.DurableRef())
	if err != nil {
		return nil, err
	}
	wt := h.Worktree()
	if wt == nil {
		return nil, errs.New("E_STALE", "attempt host has no workspace to rebase", str(hostInfo["kind"]),
			"the rebased admission (FR-504) replays the attempt's committed work; a host without a worktree cannot",
			"claim again from a git-worktree attempt on the current base")
	}
	if err := wt.RebaseOnto(r.DurableRef()); err != nil {
		return nil, err
	}
	intentID := str(cp["intent"].(map[string]any)["id"])
	intent, err := r.Graph.Get(ctx, intentID)
	if err != nil {
		return nil, err
	}
	cand, err := wt.TreeOf("HEAD")
	if err != nil {
		return nil, err
	}
	if cand == durable {
		return nil, errs.New("E_EMPTY_CLAIM", "the rebased change is already on the durable line", cl.ID,
			"the attempt's change is contained in commits the durable line already carries; there is nothing to admit (FR-305)",
			"check what landed already: jiv why "+short(cl.ID))
	}
	n, err := writeSupersedingClaim(ctx, r, pol, adapter, h, cl, cand, durable)
	if err != nil {
		return nil, err
	}
	// Restamp the rebased commit so the durable line carries the claim id
	// the admission cites; the trailer names the claim that actually lands
	// (decided C-7). The tree is unchanged by the restamp.
	ip := intent.Pred()
	if _, err := wt.AmendMessage(fmt.Sprintf("%s\n\nJiv-Claim: %s\n", firstLine(str(ip["goal"])), n.ID)); err != nil {
		return nil, err
	}
	return n, nil
}

// writeSupersedingClaim records the FR-504 superseding claim: the same
// intent, producer, and attempt as the stale claim, on the current base,
// with authorship and coverage recomputed from the rebased diff and the
// policy's deny and lease rules re-checked against it.
func writeSupersedingClaim(ctx context.Context, r *repo.Repo, pol *policy.Policy, adapter host.Adapter, h *host.Handle, old *graph.Node, cand, durable digest.Digest) (*graph.Node, error) {
	cp := old.Pred()
	ap, _ := cp["attempt"].(map[string]any)
	producer, _ := cp["producer"].(map[string]any)
	intentID := str(cp["intent"].(map[string]any)["id"])
	baseCommit, err := r.Git.CommitOf(r.DurableRef())
	if err != nil {
		return nil, err
	}
	changed, err := r.Git.ChangedPaths(durable, cand)
	if err != nil {
		return nil, err
	}
	hunks, err := r.Git.Hunks(durable, cand)
	if err != nil {
		return nil, err
	}
	// Rule 10: denied paths.
	for _, p := range changed {
		if pol.Denied(p, roles(r.Principal())) {
			return nil, errs.New("E_DENY_PATH", "rebased claim touches a path policy denies", p,
				fmt.Sprintf("policy %s denies %s unless the principal carries role %s (rule 10)", pol.Ref(), strings.Join(pol.Deny.Paths, ", "), orNone(pol.Deny.UnlessRole)),
				"revert the change to "+p+" in the attempt workspace and claim again")
		}
	}
	// Rule 7: lease-protected paths need a lease held by this intent (FR-104).
	for _, p := range changed {
		if _, protected := pol.LeaseProtected(p); !protected {
			continue
		}
		cur, err := r.Graph.ActiveLease(ctx, p)
		if err != nil {
			return nil, err
		}
		if cur == nil || str(cur.Pred()["holder"]) != intentID {
			return nil, errs.New("E_LEASE_HELD", "lease-protected path changed without this intent's lease", p,
				"policy "+pol.Ref()+" declares this path class lease-protected and the intent holds no lease on it (FR-104)",
				"jiv intend --renew "+short(intentID))
		}
	}
	// Coverage and authorship from the adapter's evidence, recomputed over
	// the rebased diff (FR-204, FR-304, Article XII).
	events, err := adapter.Events(h)
	if err != nil {
		return nil, err
	}
	gaps, err := host.GapsOf(adapter, h)
	if err != nil {
		return nil, err
	}
	digests, err := r.Git.FileDigests(cand)
	if err != nil {
		return nil, err
	}
	coverage, covered := host.ClassifyCoverage(events, gaps, changed, digests)
	authorship := authorshipFromHunks(hunks, changed, func(p string) string {
		if covered[p] {
			return "agent"
		}
		return "unknown"
	})
	// Siblings: claims for the same intent from other attempts. The stale
	// claim is superseded, not a sibling — same attempt, earlier claim.
	attemptID := str(ap["id"])
	siblings := []string{}
	all, err := r.Graph.ClaimsFor(ctx, intentID)
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		if s.ID == old.ID {
			continue
		}
		sp, _ := s.Pred()["attempt"].(map[string]any)
		if str(sp["id"]) == attemptID {
			continue
		}
		siblings = append(siblings, s.ID)
	}
	pred := map[string]any{
		"intent":     cp["intent"],
		"base":       map[string]any{"tree": durable, "commit": baseCommit},
		"producer":   cp["producer"],
		"attempt":    attemptPred(attemptID, coverage, gaps),
		"authorship": authorship,
		"rationale":  cp["rationale"],
		"siblings":   siblings,
		"fulfills":   cp["fulfills"],
		"supersedes": old.ID,
		"created":    r.NowString(),
	}
	signer, err := r.Signer(str(producer["agent_id"]))
	if err != nil {
		return nil, err
	}
	n, err := r.Graph.Write(ctx, signer, "claim", []map[string]any{graph.SubjectOf("candidate", cand)}, pred)
	if err != nil {
		return nil, err
	}
	if _, err := r.Git.WriteClaimRef(n.ID, cand); err != nil {
		return nil, err
	}
	return n, nil
}
