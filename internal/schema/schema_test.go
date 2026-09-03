package schema

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const hex64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const hex40 = "0123456789abcdef0123456789abcdef01234567"

func mustJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("bad test json: %v", err)
	}
	return v
}

func validClaim() string {
	return `{
  "_type": "https://in-toto.io/Statement/v1",
  "subject": [{"name": "candidate", "digest": {"git-tree-sha1": "` + hex40 + `"}}],
  "predicateType": "https://jiv.dev/claim/v0",
  "predicate": {
    "intent": {"id": "sha256:` + hex64 + `", "goal_digest": {"kind": "sha256", "value": "` + hex64 + `"}, "footprint": ["src/parser/**"], "external": []},
    "base": {"tree": {"kind": "git-tree-sha1", "value": "ffffffffffffffffffffffffffffffffffffffff"}},
    "producer": {"agent_id": "agent:claude-code/run-42", "principal": "user:vj@example.com", "delegation": [], "host": {"kind": "git-worktree", "locator": "../wt-a"}},
    "attempt": {"id": "sha256:` + hex64 + `", "coverage": "tree-only"},
    "authorship": [{"path": "src/parser/reader.py", "hunks": [{"range": [1, 10], "class": "unknown"}]}],
    "rationale": [],
    "siblings": [],
    "fulfills": false,
    "created": "2026-09-03T10:00:00Z",
    "prev": null
  }
}`
}

func TestSchemasCompile(t *testing.T) {
	for _, k := range Kinds() {
		if _, err := Get(k); err != nil {
			t.Errorf("schema %s: %v", k, err)
		}
	}
	want := []string{"claim", "receipt", "admission", "revocation", "intent", "event", "lease", "attempt", "policy", "policy-node", "audit"}
	for _, w := range want {
		found := false
		for _, k := range Kinds() {
			if k == w {
				found = true
			}
		}
		if !found {
			t.Errorf("missing schema kind %q", w)
		}
	}
}

func TestValidClaimPasses(t *testing.T) {
	if err := Validate("claim", mustJSON(t, validClaim())); err != nil {
		t.Fatalf("valid claim rejected: %v", err)
	}
}

func TestUnknownFieldRejected(t *testing.T) {
	// G-8: unknown fields are rejected, not preserved.
	s := strings.Replace(validClaim(), `"fulfills": false,`, `"fulfills": false, "extra": 1,`, 1)
	if err := Validate("claim", mustJSON(t, s)); err == nil {
		t.Fatal("claim with unknown predicate field accepted")
	}
	s = strings.Replace(validClaim(), `"predicateType"`, `"bogus": true, "predicateType"`, 1)
	if err := Validate("claim", mustJSON(t, s)); err == nil {
		t.Fatal("statement with unknown top-level field accepted")
	}
}

func TestWrongPredicateTypeRejected(t *testing.T) {
	s := strings.Replace(validClaim(), "https://jiv.dev/claim/v0", "https://jiv.dev/receipt/v0", 1)
	if err := Validate("claim", mustJSON(t, s)); err == nil {
		t.Fatal("claim with wrong predicateType accepted")
	}
}

func TestDigestShape(t *testing.T) {
	// Article VIII: digests are {kind, value} pairs; a bare string is rejected.
	s := strings.Replace(validClaim(), `"tree": {"kind": "git-tree-sha1", "value": "ffffffffffffffffffffffffffffffffffffffff"}`, `"tree": "ffffffffffffffffffffffffffffffffffffffff"`, 1)
	if err := Validate("claim", mustJSON(t, s)); err == nil {
		t.Fatal("bare-string digest accepted")
	}
}

func TestKindForPredicateType(t *testing.T) {
	k, ok := KindForPredicateType("https://jiv.dev/receipt/v0")
	if !ok || k != "receipt" {
		t.Fatalf("got %q %v", k, ok)
	}
	if _, ok := KindForPredicateType("https://example.com/x"); ok {
		t.Fatal("unknown predicate type resolved")
	}
}

func TestPolicyDocument(t *testing.T) {
	doc := mustJSON(t, `{"name":"payments","version":12,"signed_by":"role:security-owner","tiers":[{"name":"low","classify":{"paths":["docs/**"],"max_lines":400},"require_check":[{"check":"format","tier_cost":0}]}],"retry":{"max_inconclusive":2}}`)
	if err := Validate("policy", doc); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	bad := mustJSON(t, `{"name":"p","version":1,"signed_by":"role:security-owner","tiers":[{"name":"low","frobnicate":true}]}`)
	if err := Validate("policy", bad); err == nil {
		t.Fatal("policy with unknown rule kind accepted (Article X)")
	}
}

func TestPolicyFixturesValidate(t *testing.T) {
	for _, f := range []string{"../../fixtures/policy/payments-example.yaml", "../../fixtures/policy/default-0.yaml"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := yaml.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		if err := Validate("policy", doc); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
