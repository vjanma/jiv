package chapters

// The adopt chapter pins the ledger shape of adopt --from-claim (T-53,
// FR-205): resuming a prior claim's work by materializing its candidate
// tree into a fresh workspace. The verb-level vector here is the expiry
// edge (EC-9): the fixture workspace seeds the ledger — intent, attempt,
// claim — and has no claim ref in git, the exact post-sweep state (FR-303):
// the tree is gone, the record stands. A binary that resumes from a swept
// ref, or that answers anything but E_TREE_EXPIRED, fails the fixture.
// The happy path (ref alive, workspace materialized, base is the
// candidate tree) is pinned by the real-repository verb tests; the fixture
// corpus carries no git trees to materialize.
func Adopt() []fixture {
	out := []fixture{}
	{
		c, _, _, cl := baseChain()
		f := finish(c, "adopt-from-claim-expired",
			"adopt --from-claim against a claim whose tree ref is gone (TTL-swept) fails closed with E_TREE_EXPIRED: the candidate tree can no longer be materialized while the claim record still exists and why answers from it (FR-205, FR-303, EC-9).",
			nil,
			fail("E_TREE_EXPIRED"),
			nil)
		f.Type = "verb"
		f.Invocation = M{"verb": "adopt", "caller": principal, "in": M{"from_claim": cl, "locator": "../wt-resumed"}}
		f.Requirements = []string{"FR-205", "FR-303", "EC-9"}
		out = append(out, f)
	}
	return out
}
