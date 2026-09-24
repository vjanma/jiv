package verbs

import (
	"path/filepath"
	"strings"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/host"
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
	if in.FromClaim != "" {
		return AdoptOut{}, errs.New("E_NOT_IMPLEMENTED", "adopt --from-claim is not implemented in this build", "from_claim",
			"FR-205 (task T-53) materializes a claim's candidate tree into a new workspace; this build stops before Phase 5",
			"jiv adopt --host git-worktree --locator ../wt-b --intent <id>   # start a fresh attempt instead")
	}
	if in.Host == "" {
		in.Host = "git-worktree"
	}
	if in.Locator == "" {
		return AdoptOut{}, errs.New("E_SCHEMA", "locator is required", "locator", "the adapter needs to know where the attempt lives (FR-201)", exAdopt)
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
	h, err := adapter.Attach(ctx, r.Git, in.Locator, r.DurableRef())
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
