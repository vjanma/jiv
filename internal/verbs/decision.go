package verbs

import (
	"fmt"
	"strings"
)

// DecisionText is the FR-508 verdict wording every surface shares (the admit
// output, check runs via internal/forge, the viewer): one sentence, the
// policy always named, never an unattributed verdict. Callers append their
// own outcome clauses; the unmet list is passed in and joined here. Unknown
// decisions word as a bare decision so the policy is still named.
func DecisionText(decision, policyRef, tier string, satisfied, required int, unmet []string, route string) string {
	switch decision {
	case "admit":
		return fmt.Sprintf("admitted under policy %s (tier %s, %d of %d checks)", policyRef, tier, satisfied, required)
	case "route":
		return fmt.Sprintf("routed under policy %s (tier %s): requires approval by role %s", policyRef, tier, route)
	case "deny":
		return fmt.Sprintf("denied under policy %s (tier %s): unmet %s", policyRef, tier, strings.Join(unmet, "; "))
	default:
		return fmt.Sprintf("decided under policy %s (tier %s)", policyRef, tier)
	}
}
