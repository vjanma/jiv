package conformance

import "testing"

// T-05: the runner must fail everywhere against an empty stub. This test
// encodes that expectation, so it stays green while proving the runner has
// teeth: an implementation that does nothing passes no fixture.
func TestStubFailsEverywhere(t *testing.T) {
	outs, err := Report(Stub{})
	if err != nil {
		t.Fatal(err)
	}
	if len(outs) < 30 {
		t.Fatalf("expected at least 30 fixtures, got %d", len(outs))
	}
	for _, o := range outs {
		if o.Pass {
			t.Errorf("stub passed fixture %s; the runner is not discriminating", o.Fixture.Name)
		}
	}
	inv := ByInvariant(outs)
	for _, g := range []string{"G-1", "G-2", "G-3", "G-4", "G-5", "G-6", "G-7", "G-8"} {
		if inv[g][1] == 0 {
			t.Errorf("no fixture covers invariant %s", g)
		}
	}
}

func TestFixturesWellFormed(t *testing.T) {
	fx, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fx {
		if f.Expect.OK && f.Expect.Error != "" || !f.Expect.OK && f.Expect.Error == "" {
			t.Errorf("%s: inconsistent expect %+v", f.Name, f.Expect)
		}
		if len(f.Keys) == 0 && f.Expect.OK {
			t.Errorf("%s: no keys", f.Name)
		}
		switch {
		case f.Type == TypeVerb:
			if len(f.Invocation) == 0 {
				t.Errorf("%s: no invocation", f.Name)
			}
		case len(f.Input) == 0:
			t.Errorf("%s: no input", f.Name)
		}
	}
}
