package graph

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"jiv.dev/jiv/internal/errs"
)

// Outgoing returns the targets of src's rel edges in write order.
func (g *Graph) Outgoing(ctx context.Context, src, rel string) ([]string, error) {
	return g.ids(ctx, `SELECT dst FROM edges WHERE src = ? AND rel = ? ORDER BY seq`, src, rel)
}

// Incoming returns the sources of rel edges into dst in write order.
func (g *Graph) Incoming(ctx context.Context, dst, rel string) ([]string, error) {
	return g.ids(ctx, `SELECT src FROM edges WHERE dst = ? AND rel = ? ORDER BY seq`, dst, rel)
}

func (g *Graph) ids(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := g.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, errs.Internal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, errs.Internal(err)
		}
		out = append(out, s)
	}
	return out, nil
}

// nodesOf loads several ids.
func (g *Graph) nodesOf(ctx context.Context, ids []string) ([]*Node, error) {
	var out []*Node
	for _, id := range ids {
		n, err := g.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// PolicyNode finds the recorded policy node for name@version ("" if none).
func (g *Graph) PolicyNode(ctx context.Context, name string, version int) (string, error) {
	var id string
	err := g.store.DB().QueryRowContext(ctx, `SELECT node_id FROM policies WHERE name = ? AND version = ? ORDER BY seq DESC LIMIT 1`, name, version).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errs.Internal(err)
	}
	return id, nil
}

// AdmissionFor returns the admit-decision admission for a claim, or nil.
func (g *Graph) AdmissionFor(ctx context.Context, claimID string) (*Node, error) {
	ids, err := g.Incoming(ctx, claimID, "admits")
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		n, err := g.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if n.Predicate.str("decision") == "admit" {
			return n, nil
		}
	}
	return nil, nil
}

// AdmissionsFor returns every admission node (any decision) for a claim.
func (g *Graph) AdmissionsFor(ctx context.Context, claimID string) ([]*Node, error) {
	ids, err := g.Incoming(ctx, claimID, "admits")
	if err != nil {
		return nil, err
	}
	return g.nodesOf(ctx, ids)
}

// ReceiptsFor returns every receipt attesting a claim in write order.
func (g *Graph) ReceiptsFor(ctx context.Context, claimID string) ([]*Node, error) {
	ids, err := g.Incoming(ctx, claimID, "attests")
	if err != nil {
		return nil, err
	}
	return g.nodesOf(ctx, ids)
}

// ClaimsFor returns every claim serving an intent in write order.
func (g *Graph) ClaimsFor(ctx context.Context, intentID string) ([]*Node, error) {
	ids, err := g.Incoming(ctx, intentID, "serves")
	if err != nil {
		return nil, err
	}
	var out []*Node
	for _, id := range ids {
		n, err := g.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if n.Kind == "claim" {
			out = append(out, n)
		}
	}
	return out, nil
}

// AttemptsFor returns every attempt serving an intent.
func (g *Graph) AttemptsFor(ctx context.Context, intentID string) ([]*Node, error) {
	ids, err := g.Incoming(ctx, intentID, "serves")
	if err != nil {
		return nil, err
	}
	var out []*Node
	for _, id := range ids {
		n, err := g.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if n.Kind == "attempt" {
			out = append(out, n)
		}
	}
	return out, nil
}

// ClaimsForAttempt returns the claims made from an attempt.
func (g *Graph) ClaimsForAttempt(ctx context.Context, attemptID string) ([]*Node, error) {
	ids, err := g.Incoming(ctx, attemptID, "from")
	if err != nil {
		return nil, err
	}
	return g.nodesOf(ctx, ids)
}

// RevocationFor returns the revocation of an admission, or nil.
func (g *Graph) RevocationFor(ctx context.Context, admissionID string) (*Node, error) {
	ids, err := g.Incoming(ctx, admissionID, "revokes")
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return g.Get(ctx, ids[0])
}

// MemoHit finds a prior receipt for a memo key with the given final state
// preference: a pass wins; otherwise the latest receipt.
func (g *Graph) MemoHit(ctx context.Context, memoKey string) (*Node, error) {
	var id string
	err := g.store.DB().QueryRowContext(ctx,
		`SELECT receipt_id FROM memo WHERE memo_key = ? ORDER BY (final_state = 'pass') DESC, seq DESC LIMIT 1`, memoKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errs.Internal(err)
	}
	return g.Get(ctx, id)
}

// MemoReceipts returns every receipt recorded under a memo key, oldest first.
func (g *Graph) MemoReceipts(ctx context.Context, memoKey string) ([]*Node, error) {
	ids, err := g.ids(ctx, `SELECT receipt_id FROM memo WHERE memo_key = ? ORDER BY seq`, memoKey)
	if err != nil {
		return nil, err
	}
	return g.nodesOf(ctx, ids)
}

// IntentState derives an intent's state: open, fulfilled or closed.
func (g *Graph) IntentState(ctx context.Context, intentID string) (string, error) {
	events, err := g.Incoming(ctx, intentID, "of")
	if err != nil {
		return "", err
	}
	for _, id := range events {
		n, err := g.Get(ctx, id)
		if err != nil {
			return "", err
		}
		if n.Predicate.str("action") == "intent.close" {
			return "closed", nil
		}
	}
	claims, err := g.ClaimsFor(ctx, intentID)
	if err != nil {
		return "", err
	}
	for _, c := range claims {
		if !c.Predicate.boolean("fulfills") {
			continue
		}
		adm, err := g.AdmissionFor(ctx, c.ID)
		if err != nil {
			return "", err
		}
		if adm != nil {
			return "fulfilled", nil
		}
	}
	// A child closes with its parent.
	n, err := g.Get(ctx, intentID)
	if err != nil {
		return "", err
	}
	if parent := n.Predicate.str("parent"); parent != "" {
		ps, err := g.IntentState(ctx, parent)
		if err != nil {
			return "", err
		}
		if ps == "closed" {
			return "closed", nil
		}
	}
	return "open", nil
}

// AttemptState derives adopted, claimed or released.
func (g *Graph) AttemptState(ctx context.Context, attemptID string) (string, error) {
	events, err := g.Incoming(ctx, attemptID, "of")
	if err != nil {
		return "", err
	}
	for _, id := range events {
		n, err := g.Get(ctx, id)
		if err != nil {
			return "", err
		}
		if n.Predicate.str("action") == "attempt.release" {
			return "released", nil
		}
	}
	claims, err := g.ClaimsForAttempt(ctx, attemptID)
	if err != nil {
		return "", err
	}
	if len(claims) > 0 {
		return "claimed", nil
	}
	return "adopted", nil
}

// ClaimState derives the part of a claim's state the graph alone can know:
// revoked, admitted, superseded, lost, denied, routed, or recorded. The
// verification engine layers verifying, verified and stale on top.
func (g *Graph) ClaimState(ctx context.Context, claimID string) (string, error) {
	adm, err := g.AdmissionFor(ctx, claimID)
	if err != nil {
		return "", err
	}
	if adm != nil {
		rev, err := g.RevocationFor(ctx, adm.ID)
		if err != nil {
			return "", err
		}
		if rev != nil {
			return "revoked", nil
		}
		return "admitted", nil
	}
	if sup, err := g.Incoming(ctx, claimID, "supersedes"); err != nil {
		return "", err
	} else if len(sup) > 0 {
		return "superseded", nil
	}
	n, err := g.Get(ctx, claimID)
	if err != nil {
		return "", err
	}
	intentID := n.Predicate.obj("intent").str("id")
	sibs, err := g.ClaimsFor(ctx, intentID)
	if err != nil {
		return "", err
	}
	for _, s := range sibs {
		if s.ID == claimID {
			continue
		}
		if a, _ := g.AdmissionFor(ctx, s.ID); a != nil {
			return "lost", nil
		}
	}
	adms, err := g.AdmissionsFor(ctx, claimID)
	if err != nil {
		return "", err
	}
	if len(adms) > 0 {
		switch adms[len(adms)-1].Predicate.str("decision") {
		case "deny":
			return "denied", nil
		case "route":
			return "routed", nil
		}
	}
	return "recorded", nil
}

// ActiveLease returns the unexpired, unreleased lease on a path, or nil.
func (g *Graph) ActiveLease(ctx context.Context, path string) (*Node, error) {
	ids, err := g.ids(ctx, `SELECT node_id FROM node_paths WHERE kind = 'lease' AND path = ? ORDER BY seq DESC`, path)
	if err != nil {
		return nil, err
	}
	now := g.now()
	for _, id := range ids {
		n, err := g.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		exp, err := time.Parse(time.RFC3339Nano, n.Predicate.str("expires"))
		if err != nil || !now.Before(exp) {
			continue
		}
		released := false
		evs, _ := g.Incoming(ctx, id, "of")
		for _, e := range evs {
			en, err := g.Get(ctx, e)
			if err == nil && stateEvents["lease"][en.Predicate.str("action")] {
				released = true
			}
		}
		if renewals, _ := g.Incoming(ctx, id, "renews"); len(renewals) > 0 {
			released = true // superseded by a renewal, which is itself in the list
		}
		if !released {
			return n, nil
		}
	}
	return nil, nil
}

// LeasesHeldBy returns the active leases held by an intent.
func (g *Graph) LeasesHeldBy(ctx context.Context, intentID string) ([]*Node, error) {
	ids, err := g.Incoming(ctx, intentID, "held_by")
	if err != nil {
		return nil, err
	}
	var out []*Node
	seen := map[string]bool{}
	for i := len(ids) - 1; i >= 0; i-- {
		n, err := g.Get(ctx, ids[i])
		if err != nil {
			return nil, err
		}
		path := n.Predicate.str("path")
		if seen[path] {
			continue
		}
		seen[path] = true
		active, err := g.ActiveLease(ctx, path)
		if err != nil {
			return nil, err
		}
		if active != nil && active.Predicate.str("holder") == intentID {
			out = append(out, active)
		}
	}
	return out, nil
}

// OpenIntents returns every intent whose state is open, in write order.
func (g *Graph) OpenIntents(ctx context.Context) ([]*Node, error) {
	var out []*Node
	err := g.Scan(ctx, "intent", func(n *Node) error {
		st, err := g.IntentState(ctx, n.ID)
		if err != nil {
			return err
		}
		if st == "open" {
			out = append(out, n)
		}
		return nil
	})
	return out, err
}

// PathsOf returns the indexed paths for a node (claim authorship paths or intent footprint).
func (g *Graph) PathsOf(ctx context.Context, id string) ([]string, error) {
	return g.ids(ctx, `SELECT path FROM node_paths WHERE node_id = ? ORDER BY seq`, id)
}

// ClaimsTouching returns claim ids whose authorship paths include path.
func (g *Graph) ClaimsTouching(ctx context.Context, path string) ([]string, error) {
	return g.ids(ctx, `SELECT DISTINCT node_id FROM node_paths WHERE kind = 'claim' AND path = ? ORDER BY seq`, path)
}

// AllClaims lists every claim in write order.
func (g *Graph) AllClaims(ctx context.Context) ([]*Node, error) {
	var out []*Node
	err := g.Scan(ctx, "claim", func(n *Node) error { out = append(out, n); return nil })
	return out, err
}
