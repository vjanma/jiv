package verbs

import (
	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
)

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
