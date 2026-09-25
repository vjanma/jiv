package conformance

import (
	"strings"
	"testing"

	"jiv.dev/jiv/conformance/requirements"
)

// The expected-failure honoring must excuse exactly the declared gaps and
// nothing else: a table over the reclassify function with the real
// requirements.yaml (the ART-XII row is the chapter's declared gap).
func TestReclassifyHonorsOnlyDeclaredGaps(t *testing.T) {
	reqs, viol := requirements.Load("../requirements.yaml")
	if reqs == nil || len(viol) > 0 {
		t.Fatalf("requirements.yaml unusable: %v", viol)
	}

	fail := func(f *Fixture) Outcome {
		return Outcome{Fixture: f, Pass: false, Reason: "expected accept, got E_SCHEMA"}
	}

	t.Run("declared gap is reclassified with reason and task", func(t *testing.T) {
		got, is := reclassify(reqs, fail(&Fixture{Name: "art12-intent-session-trace", Requirements: []string{"ART-XII"}}))
		if !is {
			t.Fatal("a failure under ART-XII's declared expected_failure was not honored")
		}
		if !strings.HasPrefix(got.Reason, "expected_failure:") || !strings.Contains(got.Reason, "task:") {
			t.Errorf("reason does not name the declaration: %q", got.Reason)
		}
	})
	t.Run("undeclared row is not excused", func(t *testing.T) {
		if _, is := reclassify(reqs, fail(&Fixture{Name: "x", Requirements: []string{"FR-101"}})); is {
			t.Error("FR-101 declares no expected_failure; the failure must stay a failure")
		}
	})
	t.Run("unmapped failure is not excused", func(t *testing.T) {
		if _, is := reclassify(reqs, fail(&Fixture{Name: "x", Requirements: []string{"G-1"}})); is {
			t.Error("a fixture mapping no requirement row must not be excused")
		}
	})
	t.Run("nil requirements turns the honoring off", func(t *testing.T) {
		if _, is := reclassify(nil, fail(&Fixture{Name: "x", Requirements: []string{"ART-XII"}})); is {
			t.Error("with no requirements file the honoring must vanish loudly, not excuse")
		}
	})
	t.Run("a passing fixture is never reclassified", func(t *testing.T) {
		o := Outcome{Fixture: &Fixture{Name: "art12-intent-session-trace", Requirements: []string{"ART-XII"}}, Pass: true}
		got, is := reclassify(reqs, o)
		if is || !got.Pass {
			t.Error("the honoring must never mask a pass — implementing the gap must turn fixtures green")
		}
	})
	t.Run("multi-mapped fixture is excused only via the declaring row", func(t *testing.T) {
		// The event trace fixture maps ART-XII and NFR-06; only ART-XII
		// declares the gap. The excuse must name ART-XII's declaration.
		got, is := reclassify(reqs, fail(&Fixture{Name: "art12-event-trace-over-size", Requirements: []string{"ART-XII", "NFR-06"}}))
		if !is || !strings.Contains(got.Reason, "expected_failure:") {
			t.Fatalf("declared gap not honored: %v", got.Reason)
		}
	})
}
