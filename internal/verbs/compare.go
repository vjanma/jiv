package verbs

import (
	"context"
	"fmt"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/repo"
)

// CompareIn is the input of jiv compare (FR-704).
type CompareIn struct {
	Claims []string `json:"claims,omitempty"`
	Entity bool     `json:"entity,omitempty"`
}

// CompareOut is the output shape of jiv compare (FR-704). The top-level
// shape is frozen by contracts/http/openapi.yaml (CompareOut): per_claim
// and nothing else.
type CompareOut struct {
	PerClaim []CompareClaimOut `json:"per_claim"`
}

// CompareClaimOut is one claim's side of the comparison (VC-5). Paths,
// entities, receipts_by_check, cost and rationale are the fields the spec's
// CLI contract declares; claim, state and producer identify the entry so a
// reviewer can act on what they read.
type CompareClaimOut struct {
	Claim    string `json:"claim"`
	State    string `json:"state"`
	Producer string `json:"producer"`
	// Paths are the paths changed between the claim's base and candidate
	// tree, from a live content-store diff.
	Paths []string `json:"paths"`
	// Entities are line-level changes (FR-704's line-level baseline;
	// entity-level needs a language adapter, which no build has yet).
	Entities []EntityOut `json:"entities"`
	// EntitiesNote says so when --entity asked for entity-level diffs and
	// the line-level baseline was served instead.
	EntitiesNote string `json:"entities_note,omitempty"`
	// ReceiptsByCheck aligns each check id to the status of the receipt
	// that settles it, with the FR-408 expiry overlay.
	ReceiptsByCheck map[string]string `json:"receipts_by_check"`
	// Cost is the sum of the tier costs the aligned receipts reported
	// ("cost where reported"); omitted when no receipt aligns.
	Cost *int `json:"cost,omitempty"`
	// Rationale is the producers' own, labelled assertion (C-4); jiv
	// never composes rationale.
	Rationale []RationaleOut `json:"rationale"`

	EntitiesEmptyBecause        string `json:"entities_empty_because,omitempty"`
	ReceiptsByCheckEmptyBecause string `json:"receipts_by_check_empty_because,omitempty"`
	RationaleEmptyBecause       string `json:"rationale_empty_because,omitempty"`
}

// EntityOut is one line-level entity: a changed line range in the candidate
// tree, as the tree diff reports it.
type EntityOut struct {
	Path    string `json:"path"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// RationaleOut is one rationale entry exactly as the claim records it: kind
// carries the assertion label, source names who supplied it, blob points at
// the producer's own bytes (C-4).
type RationaleOut struct {
	Kind   string  `json:"kind"`
	Source string  `json:"source"`
	Blob   BlobRef `json:"blob"`
}

// BlobRef is a digest pointer into the content-addressed blob space.
type BlobRef struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

const exCompare = `jiv compare <claim-a> <claim-b>`

var compareVerb = action.Verb[CompareIn, CompareOut]{
	Name:    "compare",
	Summary: "Compare sibling claims by changed paths, receipt states, cost and rationale (assertion).",
	Example: `jiv compare <claim-a> <claim-b>`,
	Run:     runCompare,
}

// runCompare aligns two or more claims side by side (FR-704): per-claim
// changed paths and entities from a live tree diff, receipt states aligned
// by check id, cost where reported, and the producers' own rationale. The
// per-claim entries follow input order, so the caller controls the layout.
func runCompare(c *action.Call, in CompareIn) (CompareOut, error) {
	r, ctx, err := env(c)
	if err != nil {
		return CompareOut{}, err
	}
	if len(in.Claims) < 2 {
		return CompareOut{}, errs.New("E_SCHEMA",
			fmt.Sprintf("two or more claims are required, got %d", len(in.Claims)),
			"compare aligns sibling claims side by side (FR-704); a single claim has nothing to be compared against",
			"name at least two sibling claim ids", exCompare)
	}
	out := CompareOut{PerClaim: []CompareClaimOut{}}
	for _, ref := range in.Claims {
		cl, err := resolveNode(ctx, r, ref, "claim")
		if err != nil {
			return CompareOut{}, err
		}
		entry, err := compareClaim(ctx, r, cl, in.Entity)
		if err != nil {
			return CompareOut{}, err
		}
		out.PerClaim = append(out.PerClaim, entry)
	}
	return out, nil
}

// compareClaim builds one entry. The diff is live: when the content store no
// longer holds the claim's candidate or base tree, compare fails with
// E_TREE_EXPIRED and never degrades to a partial comparison (the spec's
// expired-tree edge case; why still answers from the record).
func compareClaim(ctx context.Context, r *repo.Repo, cl *graph.Node, entity bool) (CompareClaimOut, error) {
	p := cl.Pred()
	baseMap, _ := p["base"].(map[string]any)
	base := digestFrom(baseMap["tree"])
	cand, err := cl.SubjectDigest()
	if err != nil {
		return CompareClaimOut{}, errs.Internal(err)
	}
	if !r.Git.ObjectExists(cand.Value) {
		return CompareClaimOut{}, treeExpired(cl, "candidate", cand)
	}
	if !r.Git.ObjectExists(base.Value) {
		return CompareClaimOut{}, treeExpired(cl, "base", base)
	}
	paths, err := r.Git.ChangedPaths(base, cand)
	if err != nil {
		return CompareClaimOut{}, err
	}
	hunks, err := r.Git.Hunks(base, cand)
	if err != nil {
		return CompareClaimOut{}, err
	}
	entities := make([]EntityOut, 0, len(hunks))
	for _, h := range hunks {
		entities = append(entities, EntityOut{
			Path:    h.Path,
			Start:   h.Start,
			End:     maxInt(h.End, h.Start),
			Added:   h.Added,
			Removed: h.Removed,
		})
	}
	producer, _ := p["producer"].(map[string]any)
	state, err := r.Graph.ClaimState(ctx, cl.ID)
	if err != nil {
		return CompareClaimOut{}, err
	}
	entry := CompareClaimOut{
		Claim:           cl.ID,
		State:           state,
		Producer:        str(producer["agent_id"]),
		Paths:           orEmpty(paths),
		Entities:        entities,
		ReceiptsByCheck: map[string]string{},
		Rationale:       rationaleOf(p),
	}
	if entity {
		entry.EntitiesNote = "no language adapter is registered in this build; entities are line ranges (the FR-704 line-level baseline; entity-level lands with an M3 adapter)"
	}
	if len(entities) == 0 {
		entry.EntitiesEmptyBecause = "no line-level changes: the tree diff carries no text hunks (binary or metadata-only changes)"
	}
	receipts, err := r.Graph.ReceiptsFor(ctx, cl.ID)
	if err != nil {
		return CompareClaimOut{}, err
	}
	entry.ReceiptsByCheck, entry.Cost = alignReceipts(r, receipts)
	if len(entry.ReceiptsByCheck) == 0 {
		entry.ReceiptsByCheckEmptyBecause = "no receipt attests this claim; run jiv verify " + short(cl.ID)
	}
	if len(entry.Rationale) == 0 {
		entry.RationaleEmptyBecause = "the claim records no rationale; the producer gave none and the host supplies none (C-4)"
	}
	return entry, nil
}

// alignReceipts maps each check id to the status of the receipt that settles
// it — the last one in ledger write order; later receipts supersede earlier
// ones — and sums the tier costs those receipts reported. Every conforming
// receipt carries check.id and check.tier (receipt-v0 schema), so cost is
// reported whenever any receipt aligns.
func alignReceipts(r *repo.Repo, receipts []*graph.Node) (map[string]string, *int) {
	latest := map[string]*graph.Node{}
	for _, rc := range receipts {
		chk, _ := rc.Pred()["check"].(map[string]any)
		latest[str(chk["id"])] = rc
	}
	byCheck := make(map[string]string, len(latest))
	cost := 0
	for id, rc := range latest {
		byCheck[id] = r.Graph.ReceiptStatus(rc)
		chk, _ := rc.Pred()["check"].(map[string]any)
		if t, ok := chk["tier"].(float64); ok {
			cost += int(t)
		}
	}
	var c *int
	if len(latest) > 0 {
		c = &cost
	}
	return byCheck, c
}

// rationaleOf re-emits the claim's rationale entries as recorded: kind,
// source, blob — the producer's own text, labelled; jiv adds nothing (C-4).
func rationaleOf(p map[string]any) []RationaleOut {
	rs, ok := p["rationale"].([]any)
	if !ok || len(rs) == 0 {
		return []RationaleOut{}
	}
	out := make([]RationaleOut, 0, len(rs))
	for _, x := range rs {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		b, _ := m["blob"].(map[string]any)
		out = append(out, RationaleOut{
			Kind:   str(m["kind"]),
			Source: str(m["source"]),
			Blob:   BlobRef{Kind: str(b["kind"]), Value: str(b["value"])},
		})
	}
	return out
}

// treeExpired is the expired-tree edge case: the claim record survives, the
// tree does not; compare refuses rather than compare partially (FR-303).
func treeExpired(cl *graph.Node, which string, d digest.Digest) error {
	return errs.New("E_TREE_EXPIRED",
		"the claim's "+which+" tree is no longer in the content store",
		cl.ID+" needs the "+which+" tree "+d.String(),
		"its claim ref expired or was swept; the claim record still exists and why answers from it",
		"jiv why "+short(cl.ID))
}
