package verbs

import (
	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
)

// CompareIn is the input of jiv compare (FR-704).
type CompareIn struct {
	Claims []string `json:"claims,omitempty"`
	Entity bool     `json:"entity,omitempty"`
}

// CompareOut is the output shape of jiv compare (not produced tonight).
type CompareOut struct {
	PerClaim []map[string]any `json:"per_claim"`
}

var compareVerb = action.Verb[CompareIn, CompareOut]{
	Name:    "compare",
	Summary: "Compare sibling claims by changed paths, receipt states, cost and rationale (assertion).",
	Example: `jiv compare <claim-a> <claim-b>`,
	Run: func(c *action.Call, in CompareIn) (CompareOut, error) {
		return CompareOut{}, errs.New("E_NOT_IMPLEMENTED", "compare is not implemented in this build", "compare",
			"FR-704 (task T-51, Phase 5) aligns sibling claims by changed entities, receipt states per check id, cost and rationale; this build stops after Phase 3",
			"jiv why <claim-a> and jiv why <claim-b> show each claim's receipts and siblings until T-51 lands")
	},
}

// RevokeIn is the input of jiv revoke (FR-601..603).
type RevokeIn struct {
	Claim  string `json:"claim,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// RevokeOut is the output shape of jiv revoke (not produced tonight).
type RevokeOut struct {
	RevertClaim string         `json:"revert_claim"`
	Decision    string         `json:"decision"`
	Scope       map[string]any `json:"scope"`
}

var revokeVerb = action.Verb[RevokeIn, RevokeOut]{
	Name:    "revoke",
	Summary: "Reverse an admitted claim through a revert claim under the same policy tier, with an honest scope report.",
	Example: `jiv revoke <claim-id> --reason "regression in production"`,
	Run: func(c *action.Call, in RevokeIn) (RevokeOut, error) {
		return RevokeOut{}, errs.New("E_NOT_IMPLEMENTED", "revoke is not implemented in this build", "revoke",
			"FR-601..603 (task T-52, Phase 5) generate a revert claim, gate it under the original tier, and record a revocation with covered, excluded and unknown_external_effects; this build stops after Phase 3",
			"git revert the admitted commit by hand for now, and note that jiv why will report the admission as still standing until T-52 lands")
	},
}
