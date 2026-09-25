package conformance

import (
	"path/filepath"
	"runtime"
	"testing"

	"jiv.dev/jiv/conformance/requirements"
)

// locateRequirements loads requirements.yaml relative to this package's
// source directory (RunAll is test-only; the source tree is the deploy
// unit, and the caller's package directory must not matter). It returns
// nil when the file cannot be loaded — the honoring then vanishes loudly:
// fixtures failing under declared gaps resurface as test failures, never
// silently excused.
func locateRequirements(t *testing.T) *requirements.File {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Log("cannot locate requirements.yaml (no caller info); expected-failure honoring is off — fixtures failing under declared gaps will fail the run")
		return nil
	}
	f, viol := requirements.Load(filepath.Join(filepath.Dir(file), "..", "requirements.yaml"))
	if f == nil || len(viol) > 0 {
		t.Logf("requirements.yaml unusable (%v); expected-failure honoring is off — fixtures failing under declared gaps will fail the run", viol)
		return nil
	}
	return f
}

// reclassify reports the verdict replacement for a failing outcome whose
// fixture maps a requirement row declaring an expected_failure (suite
// spec, Decision 2): a divergence from a locked default that today's
// binary cannot yet produce is a true positive naming the implementing
// task, never a suite bug. A passing outcome is never reclassified — the
// honoring excuses declared gaps, it never masks successes.
func reclassify(reqs *requirements.File, o Outcome) (Outcome, bool) {
	if o.Pass || reqs == nil || o.Fixture == nil {
		return o, false
	}
	for _, id := range o.Fixture.Requirements {
		if e, ok := reqs.ByID(id); ok && e.ExpectedFailure != nil {
			o.Reason = "expected_failure: " + e.ExpectedFailure.Reason + "; task: " + e.ExpectedFailure.Task
			return o, true
		}
	}
	return o, false
}
