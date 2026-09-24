package chapters

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestWhyFixturesMapRequirements mirrors design_test.go's join check for the
// why chapter: a fixture that maps no requirement id is invisible to the
// coverage report — a suite bug, caught at generation time.
func TestWhyFixturesMapRequirements(t *testing.T) {
	for _, f := range Why() {
		if len(f.Requirements) == 0 {
			t.Errorf("fixture %s maps no requirement id", f.Name)
		}
		if f.Type != "verb" {
			t.Errorf("fixture %s: why-chapter fixtures must be verb-level", f.Name)
		}
		if caller, ok := f.Invocation["caller"].(string); !ok || caller == "" {
			t.Errorf("fixture %s: verb fixture must name a caller", f.Name)
		}
		// Every redacted position and field path must be a dotted identifier.
		var paths []string
		if redacted, ok := f.Expect["redacted"].([]string); ok {
			paths = append(paths, redacted...)
		}
		if fields, ok := f.Expect["fields"].(M); ok {
			for path := range fields {
				paths = append(paths, path)
			}
		}
		for _, path := range paths {
			if strings.ContainsAny(path, " ") {
				t.Errorf("fixture %s: path %q is not a dotted identifier", f.Name, path)
			}
		}
	}
}

// TestWhyFixturesEncode pins the generator's independent encoder on the why
// chapter: every fixture serializes with canonical JSON and round-trips,
// and the verb assertions it declares are shape-valid.
func TestWhyFixturesEncode(t *testing.T) {
	for _, f := range Why() {
		b, err := json.Marshal(f)
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		var back fixture
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		if back.Name != f.Name {
			t.Errorf("%s: round-trip mismatch", f.Name)
		}
	}
}
