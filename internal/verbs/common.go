// Package verbs implements the eight verbs as typed functions over the
// core library and registers them in the action registry (Article VI).
// intend, adopt, claim, verify, admit and why are implemented; compare
// and revoke are stubs that name their spec tasks.
package verbs

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/repo"
)

var (
	regOnce sync.Once
	reg     *action.Registry
)

// Registry returns the registry with every implemented verb registered.
func Registry() *action.Registry {
	regOnce.Do(func() {
		reg = action.New()
		reg.Register(intendVerb)
		reg.Register(adoptVerb)
		reg.Register(claimVerb)
		reg.Register(verifyVerb)
		reg.Register(compareVerb)
		reg.Register(admitVerb)
		reg.Register(revokeVerb)
		reg.Register(whyVerb)
	})
	return reg
}

// gitHunk is a changed range from the content store.
type gitHunk = gitstore.Hunk

// Env is what verbs find in Call.Env.
type Env struct {
	Repo *repo.Repo
}

func env(c *action.Call) (*repo.Repo, context.Context, error) {
	e, ok := c.Env.(*Env)
	if !ok || e == nil || e.Repo == nil {
		return nil, nil, errs.New("E_NOT_INITIALIZED", "no repository in call context", "",
			"verbs run inside an initialized repository", "jiv init")
	}
	return e.Repo, c.Context(), nil
}

// Ref is a short, human-legible reference to a node in outputs.
func short(id string) string {
	if len(id) > 19 {
		return id[:19]
	}
	return id
}

// PolicyRef is how outputs name a policy (Article III: always adjacent to any verdict).
type PolicyRef struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	Tier    string `json:"tier,omitempty"`
}

func policyRef(p *policy.Policy, tier string) PolicyRef {
	return PolicyRef{Name: p.Name, Version: p.Version, Tier: tier}
}

func (p PolicyRef) String() string { return fmt.Sprintf("%s@%d", p.Name, p.Version) }

// ensurePolicyNode records the policy in the ledger once per name@version
// and returns the node id (G-3: admissions cite a recorded policy).
func ensurePolicyNode(ctx context.Context, r *repo.Repo, p *policy.Policy) (string, error) {
	id, err := r.Graph.PolicyNode(ctx, p.Name, p.Version)
	if err != nil || id != "" {
		return id, err
	}
	signer, err := r.Signer(p.SignedBy)
	if err != nil {
		return "", err
	}
	pred := map[string]any{"policy": p.Doc, "created": r.NowString()}
	// Link the previous version if one is recorded.
	var prevID string
	for v := p.Version - 1; v >= 0 && prevID == ""; v-- {
		prevID, _ = r.Graph.PolicyNode(ctx, p.Name, v)
	}
	if prevID != "" {
		pred["supersedes"] = prevID
	}
	n, err := r.Graph.Write(ctx, signer, "policy-node", []map[string]any{graph.SubjectOf("policy", p.DocDigest())}, pred)
	if err != nil {
		return "", err
	}
	return n.ID, nil
}

// resolveNode accepts a full id or an unambiguous prefix of one.
func resolveNode(ctx context.Context, r *repo.Repo, ref, kind string) (*graph.Node, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errs.New("E_SCHEMA", kind+" id required", "", "", "jiv why <"+kind+"-id>")
	}
	if digest.IsNodeID(ref) {
		n, err := r.Graph.Get(ctx, ref)
		if err != nil {
			return nil, err
		}
		if kind != "" && n.Kind != kind {
			return nil, errs.New("E_NOT_FOUND", fmt.Sprintf("node is a %s, not a %s", n.Kind, kind), ref, "", "")
		}
		return n, nil
	}
	var matches []*graph.Node
	err := r.Graph.Scan(ctx, kind, func(n *graph.Node) error {
		if strings.HasPrefix(n.ID, ref) || strings.HasPrefix(strings.TrimPrefix(n.ID, "sha256:"), ref) {
			matches = append(matches, n)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, errs.New("E_NOT_FOUND", "no "+kind+" matches", ref, "ids are sha256:<hex>; a prefix of at least 8 hex characters is accepted", "jiv why "+ref)
	default:
		return nil, errs.New("E_NOT_FOUND", "id prefix is ambiguous", ref, fmt.Sprintf("%d nodes match", len(matches)), "use a longer prefix")
	}
}

func rfc3339(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// roles derives role identities a principal carries (v0: none beyond its own).
func roles(principal string) []string {
	if strings.HasPrefix(principal, "role:") {
		return []string{strings.TrimPrefix(principal, "role:")}
	}
	return nil
}
