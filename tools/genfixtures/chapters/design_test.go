package chapters

import (
	"reflect"
	"testing"
)

// TestEveryFixtureMapsRequirements pins the join between the fixture corpus
// and requirements.yaml: a fixture that maps no requirement id is invisible
// to the coverage report — a suite bug, caught at generation time.
func TestEveryFixtureMapsRequirements(t *testing.T) {
	for _, f := range append(Design(), Compare()...) {
		if len(f.Requirements) == 0 {
			t.Errorf("fixture %s maps no requirement id", f.Name)
		}
	}
}

// TestTreeDigestSelfCheck is AC-7: for every fixture that declares a real
// file set, recompute the git tree digest from the declared bytes and
// compare against the digest baked into the fixture at generation time.
// Digest drift fails the build, not a CI run three PRs later.
func TestTreeDigestSelfCheck(t *testing.T) {
	for _, f := range Design() {
		if f.FileSet == nil {
			continue
		}
		want := gitTreeDigest(f.FileSet)
		if f.DurableTree == nil {
			t.Errorf("fixture %s declares a file set but bakes no durable_tree", f.Name)
			continue
		}
		if !reflect.DeepEqual(f.DurableTree, want) {
			t.Errorf("fixture %s durable_tree drift: baked %v, recomputed %v", f.Name, f.DurableTree, want)
		}
	}
}

// TestGenesisSamplesAreLedgerNull pins the skeleton's drivable class: the
// genesis samples must be ledger-null genesis intents, or the runner has no
// end-to-end proof against the repo binary.
func TestGenesisSamplesAreLedgerNull(t *testing.T) {
	for _, f := range genesisSamples() {
		if len(f.Ledger) != 0 {
			t.Errorf("genesis sample %s carries ledger preconditions", f.Name)
		}
	}
}
