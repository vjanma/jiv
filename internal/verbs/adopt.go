package verbs

import (
	"path/filepath"
	"strings"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/host"
	"jiv.dev/jiv/internal/repo"
)

// ModelAsserted is the producer's self-reported model (never verified by jiv).
type ModelAsserted struct {
	Family  string `json:"family"`
	ID      string `json:"id"`
	Version string `json:"version"`
}

// AdoptIn is the input of jiv adopt (FR-201, FR-205, FR-206).
type AdoptIn struct {
	Host      string         `json:"host,omitempty"`
	Locator   string         `json:"locator,omitempty"`
	Intent    string         `json:"intent,omitempty"`
	Producer  string         `json:"producer,omitempty"`
	Model     *ModelAsserted `json:"model,omitempty"`
	Parent    string         `json:"parent,omitempty"`
	FromClaim string         `json:"from_claim,omitempty"`
}

// AdoptOut is the output of jiv adopt.
type AdoptOut struct {
	Attempt  string            `json:"attempt"`
	Intent   string            `json:"intent"`
	Producer string            `json:"producer"`
	Host     map[string]string `json:"host"`
	Base     TreeRefOut        `json:"base"`
	Coverage string            `json:"coverage"`
	State    string            `json:"state"`
	Parent   string            `json:"parent,omitempty"`
	Created  string            `json:"created"`
}

// TreeRefOut is a {tree, commit?} pair in outputs.
type TreeRefOut struct {
	Tree   digest.Digest  `json:"tree"`
	Commit *digest.Digest `json:"commit,omitempty"`
}

const exAdopt = `jiv adopt --host git-worktree --locator ../wt-a --intent <intent-id>`

const exAdoptFromClaim = `jiv adopt --from-claim <claim-id> --locator ../wt-b`

// claimIntentID reads the intent id from a claim's predicate: the claim
// records its intent as an object (id, goal digest, footprint, externals),
// not a bare reference.
func claimIntentID(cl *graph.Node) string {
	m, ok := cl.Pred()["intent"].(map[string]any)
	if !ok {
		return ""
	}
	id, _ := m["id"].(string)
	return id
}

// materializeFromClaim binds the resumed claim's candidate tree to a fresh
// workspace through the adapter's TreeMaterializer capability (T-53,
// FR-205). The claim ref must still be alive (EC-9): a swept ref is
// E_TREE_EXPIRED — the record stands and why answers from it — and a ref
// naming a different tree than the claim's subject is a corrupted store,
// refused closed.
func materializeFromClaim(r *repo.Repo, adapter host.Adapter, cl *graph.Node, locator string) (*host.Handle, error) {
	tm, ok := adapter.(host.TreeMaterializer)
	if !ok {
		return nil, errs.New("E_NOT_IMPLEMENTED",
			"this host cannot materialize a workspace from a tree",
			"adopt --from-claim on host "+adapter.Kind(),
			"FR-205 (task T-53) resumes a claim's candidate tree through the adapter's TreeMaterializer capability; "+adapter.Kind()+" has none",
			"jiv adopt --from-claim <claim-id> --locator <new-path>   # hosts with materialization: "+strings.Join(host.Kinds(), ", "))
	}
	cand, err := cl.SubjectDigest()
	if err != nil {
		return nil, errs.Internal(err)
	}
	refTree, alive, err := r.Git.ClaimRef(cl.ID)
	if err != nil {
		return nil, err
	}
	if !alive {
		return nil, errs.New("E_TREE_EXPIRED",
			"the claim's tree ref is gone",
			gitstore.ClaimRefPrefix+strings.TrimPrefix(cl.ID, "sha256:")+" was swept; the candidate tree "+cand.String()+" can no longer be materialized (FR-303)",
			"its claim ref expired and the candidate tree left the content store; the claim record still exists and why answers from it",
			"jiv why "+short(cl.ID))
	}
	if refTree.Kind != cand.Kind || refTree.Value != cand.Value {
		return nil, errs.New("E_TREE_MISMATCH",
			"the claim ref does not point at the claim's candidate tree",
			refTree.String()+" vs subject "+cand.String(),
			"a claim ref naming a different tree than the claim's subject is a corrupted store; resume from the record, never from the wrong content (Article VII)",
			"jiv why "+short(cl.ID))
	}
	return tm.MaterializeHandle(r.Git, cand, locator)
}

var adoptVerb = action.Verb[AdoptIn, AdoptOut]{
	Name:    "adopt",
	Summary: "Attach an attempt that lives in a host (git worktree) to an intent; records base tree and producer.",
	Example: exAdopt,
	Run:     runAdopt,
}

func runAdopt(c *action.Call, in AdoptIn) (AdoptOut, error) {
	r, ctx, err := env(c)
	if err != nil {
		return AdoptOut{}, err
	}
	// T-53 (FR-205): --from-claim resumes a prior claim's candidate tree. The
	// claim node drives the flow: its intent is the resume's intent, its
	// subject digest is the new attempt's base, and its claim ref must still
	// be alive (EC-9: a swept ref fails closed; the record outlives the tree).
	var resumed *graph.Node
	if in.FromClaim != "" {
		resumed, err = resolveNode(ctx, r, in.FromClaim, "claim")
		if err != nil {
			return AdoptOut{}, err
		}
	}
	if in.Host == "" {
		in.Host = "git-worktree"
	}
	if in.Locator == "" {
		return AdoptOut{}, errs.New("E_SCHEMA", "locator is required", "locator", "the adapter needs to know where the attempt lives (FR-201)", exAdopt)
	}
	if resumed != nil {
		resumedIntent := claimIntentID(resumed)
		if in.Intent != "" && in.Intent != resumedIntent {
			return AdoptOut{}, errs.New("E_SCHEMA",
				"intent does not match the resumed claim's intent",
				in.Intent+" resumes "+resumed.ID+", a claim of intent "+resumedIntent,
				"adopt --from-claim continues the resumed claim's work, so it serves that claim's intent (FR-205); the intent is taken from the claim",
				exAdoptFromClaim)
		}
		in.Intent = resumedIntent
	}
	intent, err := resolveNode(ctx, r, in.Intent, "intent")
	if err != nil {
		if in.Intent == "" {
			return AdoptOut{}, errs.New("E_SCHEMA", "intent is required", "intent", "every attempt serves an intent (FR-201)", exAdopt)
		}
		return AdoptOut{}, err
	}
	if st, _ := r.Graph.IntentState(ctx, intent.ID); st != "open" {
		return AdoptOut{}, errs.New("E_INTENT_CLOSED", "intent is not open", intent.ID+" is "+st,
			"a closed or fulfilled intent accepts no new attempts (FR-105)", "jiv intend \"<goal>\" --footprint <glob>")
	}
	adapter, err := host.Get(in.Host)
	if err != nil {
		return AdoptOut{}, err
	}
	var parent *graph.Node
	if in.Parent != "" {
		parent, err = resolveNode(ctx, r, in.Parent, "attempt")
		if err != nil {
			return AdoptOut{}, err
		}
	}
	var h *host.Handle
	if resumed != nil {
		h, err = materializeFromClaim(r, adapter, resumed, in.Locator)
	} else {
		h, err = adapter.Attach(ctx, r.Git, in.Locator, r.DurableRef())
	}
	if err != nil {
		return AdoptOut{}, err
	}
	producer := in.Producer
	if producer == "" {
		producer = "agent:" + in.Host + "/" + filepath.Base(strings.TrimRight(in.Locator, "/"))
	}
	if !strings.Contains(producer, ":") {
		producer = "agent:" + producer
	}
	prod := map[string]any{
		"agent_id":   producer,
		"principal":  r.Principal(),
		"delegation": []string{},
		"host":       map[string]any{"kind": in.Host, "locator": in.Locator},
	}
	if in.Model != nil {
		prod["model_asserted"] = map[string]any{"family": in.Model.Family, "id": in.Model.ID, "version": in.Model.Version}
	}
	base := map[string]any{"tree": h.Base}
	if !h.BaseCommit.IsZero() {
		base["commit"] = h.BaseCommit
	}
	pred := map[string]any{"intent": intent.ID, "producer": prod, "base": base, "created": r.NowString()}
	if parent != nil {
		pred["parent"] = parent.ID
	}
	if resumed != nil {
		pred["resumes"] = resumed.ID
	}
	signer, err := r.Signer(producer)
	if err != nil {
		return AdoptOut{}, err
	}
	n, err := r.Graph.Write(ctx, signer, "attempt", []map[string]any{graph.SubjectOf("base", h.Base)}, pred)
	if err != nil {
		return AdoptOut{}, err
	}
	// Coverage at adopt reflects the capture state the attempt binds
	// (FR-204): linked content events make events or partial, silence makes
	// tree-only. The claim recomputes this from the same evidence at claim
	// time.
	events, err := adapter.Events(h)
	if err != nil {
		return AdoptOut{}, err
	}
	gaps, err := host.GapsOf(adapter, h)
	if err != nil {
		return AdoptOut{}, err
	}
	cand, err := adapter.Snapshot(h)
	if err != nil {
		return AdoptOut{}, err
	}
	adoptChanged, err := r.Git.ChangedPaths(h.Base, cand)
	if err != nil {
		return AdoptOut{}, err
	}
	adoptDigests, err := r.Git.FileDigests(cand)
	if err != nil {
		return AdoptOut{}, err
	}
	coverage, _ := host.ClassifyCoverage(events, gaps, adoptChanged, adoptDigests)
	out := AdoptOut{Attempt: n.ID, Intent: intent.ID, Producer: producer, Host: map[string]string{"kind": in.Host, "locator": in.Locator},
		Base: TreeRefOut{Tree: h.Base}, Coverage: coverage, State: "adopted", Created: n.Created}
	if !h.BaseCommit.IsZero() {
		bc := h.BaseCommit
		out.Base.Commit = &bc
	}
	if parent != nil {
		out.Parent = parent.ID
	}
	return out, nil
}
