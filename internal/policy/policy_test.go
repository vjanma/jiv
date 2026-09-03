package policy

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"jiv.dev/jiv/fixtures"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/sign"
)

func TestGlob(t *testing.T) {
	cases := []struct {
		glob, path string
		want       bool
	}{
		{"src/**", "src/a.go", true}, {"src/**", "src/x/y/z.go", true}, {"src/**", "lib/a.go", false},
		{"**/*.md", "README.md", true}, {"**/*.md", "docs/a/b.md", true}, {"**/*.md", "docs/a.txt", false},
		{"**/schema.json", "schema.json", true}, {"**/schema.json", "x/schema.json", true},
		{"migrations/**", "migrations/001.sql", true}, {"src/*.go", "src/a/b.go", false}, {"src/?.go", "src/a.go", true},
	}
	for _, c := range cases {
		if got := Match(c.glob, c.path); got != c.want {
			t.Errorf("Match(%q, %q) = %v", c.glob, c.path, got)
		}
	}
	if !Overlap([]string{"src/parser/**"}, []string{"src/**"}) || Overlap([]string{"docs/**"}, []string{"src/**"}) {
		t.Fatal("overlap")
	}
}

func TestDefaultPolicy(t *testing.T) {
	p := Default()
	if p.Ref() != "default@0" || p.Source != "builtin" || len(p.Tiers) != 1 {
		t.Fatalf("%+v", p)
	}
	tier := p.Classify(Change{Paths: []string{"anything/at/all.py"}})
	if tier.Name != "standard" {
		t.Fatal(tier.Name)
	}
	checks := tier.RequiredChecks()
	if len(checks) != 1 || checks[0].Check != "ci" {
		t.Fatalf("%+v", checks)
	}
	if tier.RequireDistinctVerifier == nil || tier.RequireDistinctVerifier.Dimension != "identity" {
		t.Fatal("default lacks distinct-verifier on identity (C-2)")
	}
	if p.ClaimTreeTTL() != 30*24*time.Hour || p.MaxInconclusive() != 2 {
		t.Fatal("defaults")
	}
}

func TestExamplePolicyClassifies(t *testing.T) {
	b, _ := fs.ReadFile(fixtures.FS, "policy/payments-example.yaml")
	p, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if p.Classify(Change{Paths: []string{"docs/a.md"}, Lines: 10}).Name != "low" {
		t.Fatal("docs should be low")
	}
	if p.Classify(Change{Paths: []string{"docs/a.md"}, Lines: 1000}).Name != "high" {
		t.Fatal("oversize docs change falls to the highest tier (no match)")
	}
	if p.Classify(Change{Paths: []string{"src/x.go"}, Lines: 10}).Name != "standard" {
		t.Fatal("src should be standard")
	}
	if p.Classify(Change{Paths: []string{"payments/ledger.py"}}).Name != "high" {
		t.Fatal("payments should be high")
	}
	if p.Classify(Change{Paths: []string{"go.mod"}}).Name != "high" {
		t.Fatal("manifest edit should be high")
	}
	if p.Classify(Change{Paths: []string{".jiv/policy.yaml", "docs/a.md"}}).Name != "high" {
		t.Fatal("policy edit classifies to the highest tier")
	}
	if p.Classify(Change{Paths: []string{"elsewhere/x"}}).Name != "high" {
		t.Fatal("no match takes the highest tier (Article VII)")
	}
	checks := p.TierNamed("standard").RequiredChecks()
	if checks[len(checks)-1].Check != "integration" {
		t.Fatalf("cost ordering: %+v", checks)
	}
	if _, ok := p.LeaseProtected("x/schema.json"); !ok {
		t.Fatal("lease")
	}
	if !p.Denied("secrets/k", nil) || p.Denied("secrets/k", []string{"security-owner"}) {
		t.Fatal("deny")
	}
	if p.LeaseTTL() != 4*time.Hour || p.AdviceLookback() != 180*24*time.Hour {
		t.Fatal("durations")
	}
}

func TestParseRejectsEleventhRuleKind(t *testing.T) {
	_, err := Parse([]byte("name: p\nversion: 1\nsigned_by: role:x\ntiers: [{name: a}]\nrequire_ai: true\n"))
	if !errs.Is(err, "E_POLICY_INVALID") {
		t.Fatalf("got %v", err)
	}
	_, err = Parse([]byte("name: p\nversion: 1\nsigned_by: role:x\ntiers: [{name: a}]\nexpiry: {claim_tree_ttl: 30 days}\n"))
	if err == nil {
		t.Fatal("bad duration accepted")
	}
}

func TestLoadUnsignedFailsClosed(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".jiv"), 0o755)
	ks, _ := sign.OpenKeystore(filepath.Join(root, ".jiv", "keys"))
	p, err := Load(root, ks)
	if err != nil || p.Ref() != "default@0" {
		t.Fatalf("no file should give default@0: %v %v", p, err)
	}
	os.WriteFile(filepath.Join(root, ".jiv", "policy.yaml"), []byte("name: team\nversion: 3\nsigned_by: role:security-owner\ntiers: [{name: standard, require_check: [{check: ci}]}]\n"), 0o644)
	if _, err := Load(root, ks); !errs.Is(err, "E_POLICY_UNSIGNED") {
		t.Fatalf("unsigned file: %v", err)
	}
	if _, err := SignFile(root, ks); err != nil {
		t.Fatal(err)
	}
	p, err = Load(root, ks)
	if err != nil || p.Ref() != "team@3" {
		t.Fatalf("signed: %v %v", p, err)
	}
	// Tampering after signing is detected.
	os.WriteFile(filepath.Join(root, ".jiv", "policy.yaml"), []byte("name: team\nversion: 4\nsigned_by: role:security-owner\ntiers: [{name: standard}]\n"), 0o644)
	if _, err := Load(root, ks); !errs.Is(err, "E_POLICY_UNSIGNED") {
		t.Fatalf("tampered: %v", err)
	}
}
