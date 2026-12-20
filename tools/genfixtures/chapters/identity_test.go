package chapters

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

// TestIdentityFixturesMapRequirements mirrors why_test.go's join check for
// the identity chapter: a fixture that maps no requirement id is invisible
// to the coverage report — a suite bug, caught at generation time.
func TestIdentityFixturesMapRequirements(t *testing.T) {
	for _, f := range Identity() {
		if len(f.Requirements) == 0 {
			t.Errorf("fixture %s maps no requirement id", f.Name)
		}
		if f.Type != "verb" {
			t.Errorf("fixture %s: identity-chapter fixtures must be verb-level", f.Name)
		}
		if caller, ok := f.Invocation["caller"].(string); !ok || caller == "" {
			t.Errorf("fixture %s: verb fixture must name a caller", f.Name)
		}
	}
}

// TestIdentityRevocationRecordIsInTheChain checks the seeded ledger
// prefix carries exactly one token-revocation audit statement naming the
// revoked pair — the record shape the display and refusal fixtures
// depend on.
func TestIdentityRevocationRecordIsInTheChain(t *testing.T) {
	fixtures := Identity()
	if len(fixtures) != 1 || fixtures[0].Name != "identity-revoked-after-admission" {
		t.Fatalf("unexpected identity chapter: %d fixtures", len(fixtures))
	}
	f := fixtures[0]
	revocations := 0
	for _, env := range f.Ledger {
		b, err := base64.StdEncoding.DecodeString(env["payload"].(string))
		if err != nil {
			t.Fatalf("fixture %s: payload is not base64: %v", f.Name, err)
		}
		var stmt struct {
			PredicateType string `json:"predicateType"`
			Predicate     struct {
				Action   string `json:"action"`
				Identity struct {
					Principal string `json:"principal"`
					Agent     string `json:"agent"`
				} `json:"identity"`
			} `json:"predicate"`
		}
		if err := json.Unmarshal(b, &stmt); err != nil {
			t.Fatalf("fixture %s: payload is not JSON: %v", f.Name, err)
		}
		if stmt.Predicate.Action == "token-revoke" {
			revocations++
			if stmt.Predicate.Identity.Agent != producerA || stmt.Predicate.Identity.Principal != principal {
				t.Fatalf("fixture %s: the revocation names the wrong pair: %+v", f.Name, stmt.Predicate.Identity)
			}
		}
	}
	if revocations != 1 {
		t.Fatalf("fixture %s: got %d token-revoke records, want 1", f.Name, revocations)
	}
}
