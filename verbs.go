package jiv

import (
	"context"
	"encoding/json"
)

// The typed verbs. Every method below is the corresponding registry verb
// (Article X): it marshals its input, runs the one action registry, and
// decodes the JSON output, so the SDK cannot drift from the CLI and HTTP
// surfaces that share the same registry (Article VI).

// invoke runs one verb through the action registry and decodes the JSON
// output into Out. It is the whole body of every typed verb method.
func invoke[In, Out any](c *Client, ctx context.Context, verb string, in In) (Out, error) {
	var out Out
	raw, err := c.InvokeJSON(ctx, verb, in)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	return out, nil
}

// Intend registers a goal plus a footprint (FR-101) and returns the intent
// with the registry's advice: which other open intents overlap, what lost or
// revoked claims touched these paths, which policy tier the paths face, and
// which leases the policy requires (FR-102, FR-106). With Renew, Release or
// Break set, it acts on an existing intent's leases instead of registering
// (D-26, FR-103).
func (c *Client) Intend(ctx context.Context, in IntendInput) (IntendOutput, error) {
	return invoke[IntendInput, IntendOutput](c, ctx, "intend", in)
}

// Adopt attaches an attempt that lives in a host — v0: a git worktree — to
// an open intent: the worktree is created at Locator and the attempt records
// the base tree, the producer identity and how much of the change the host's
// events cover (FR-201, FR-204). FromClaim resumes a lost claim's candidate
// tree (FR-205, not in this build); Parent nests a second producer's attempt
// under a first (FR-206).
func (c *Client) Adopt(ctx context.Context, in AdoptInput) (AdoptOutput, error) {
	return invoke[AdoptInput, AdoptOutput](c, ctx, "adopt", in)
}

// Claim turns an adopted attempt's current tree into a signed claim node:
// changed paths, authorship, sibling claims, recorded rationale (an
// assertion, C-4) (FR-301, FR-303..306, FR-104). With Stamp it creates the
// commit carrying the Jiv-Claim trailer — the only write jiv ever makes to
// git history (Article I).
func (c *Client) Claim(ctx context.Context, in ClaimInput) (ClaimOutput, error) {
	return invoke[ClaimInput, ClaimOutput](c, ctx, "claim", in)
}

// Verify runs the policy's required checks for the claims and records
// signed receipts (FR-401..406): the shell verifier executes
// .jiv/checks/<id>.sh against the candidate tree; memoized receipts are
// reused, not re-run (D-22, FR-405).
func (c *Client) Verify(ctx context.Context, in VerifyInput) (VerifyOutput, error) {
	return invoke[VerifyInput, VerifyOutput](c, ctx, "verify", in)
}

// Compare aligns sibling claims by changed paths, receipt states and cost
// (FR-704). Not implemented in this build: it fails with E_NOT_IMPLEMENTED
// naming its spec task (Article VII fail-closed).
func (c *Client) Compare(ctx context.Context, in CompareInput) (CompareOutput, error) {
	return invoke[CompareInput, CompareOutput](c, ctx, "compare", in)
}

// Admit decides a claim under the repository's policy (FR-503): admit
// fast-forwards the durable ref to the stamped commit, deny states the unmet
// rules, route names the human path. A denial never moves git state. Mode
// "local" answers in-process; forge mode is a later workstream.
func (c *Client) Admit(ctx context.Context, in AdmitInput) (AdmitOutput, error) {
	return invoke[AdmitInput, AdmitOutput](c, ctx, "admit", in)
}

// Revoke reverses an admitted claim through a revert claim gated under the
// original policy tier, with an honest scope report (FR-601..603). Not
// implemented in this build: it fails with E_NOT_IMPLEMENTED naming T-52.
func (c *Client) Revoke(ctx context.Context, in RevokeInput) (RevokeOutput, error) {
	return invoke[RevokeInput, RevokeOutput](c, ctx, "revoke", in)
}

// Why answers provenance for a target — path:line, commit, or claim id —
// with the chain from the durable line down to the intent (FR-701..703),
// and records the query as an audit entry. A target with no Jiv-Claim
// trailer answers record "none" with the reason.
func (c *Client) Why(ctx context.Context, in WhyInput) (WhyOutput, error) {
	return invoke[WhyInput, WhyOutput](c, ctx, "why", in)
}
