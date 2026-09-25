// Tests for WS8.2's branch-protection automation: EnsureProtection reads the
// branch's current protection, requires the jiv check run's stable context,
// tightens only, and never clobbers settings it does not own (review
// requirements, restrictions). The GitHub side runs only against the
// githubfake double — never live GitHub.
package forge

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"jiv.dev/jiv/contracts-provisional/githubfake"
	"jiv.dev/jiv/internal/errs"
)

func protectSpec() ProtectionSpec {
	return ProtectionSpec{Repo: "owner/repo", Branch: "main", CheckContext: CheckName, EnforceAdmins: true}
}

func TestEnsureProtectionSetsRequiredCheck(t *testing.T) {
	fake := githubfake.New()
	defer fake.Close()
	client := &LiveProtectionClient{BaseURL: fake.URL, Token: "forge-token"}

	applied, err := EnsureProtection(context.Background(), client, protectSpec())
	if err != nil {
		t.Fatalf("EnsureProtection: %v", err)
	}
	if !applied {
		t.Fatal("fresh branch reported applied=false; want a PUT")
	}
	p, ok := fake.Protection("owner/repo", "main")
	if !ok {
		t.Fatal("protection was not stored")
	}
	if p.RequiredStatusChecks == nil || len(p.RequiredStatusChecks.Checks) != 1 || p.RequiredStatusChecks.Checks[0].Context != CheckName {
		t.Fatalf("required status checks = %+v, want exactly %q", p.RequiredStatusChecks, CheckName)
	}
	if !p.EnforceAdmins.Enabled {
		t.Fatal("enforce_admins was not enabled")
	}
	if p.AllowForcePushes != nil && p.AllowForcePushes.Enabled {
		t.Fatal("allow_force_pushes must not be enabled on a gated branch")
	}
	if p.AllowDeletions != nil && p.AllowDeletions.Enabled {
		t.Fatal("allow_deletions must not be enabled on a gated branch")
	}
}

func TestEnsureProtectionIdempotent(t *testing.T) {
	fake := githubfake.New()
	defer fake.Close()
	client := &LiveProtectionClient{BaseURL: fake.URL, Token: "forge-token"}
	spec := protectSpec()

	if applied, err := EnsureProtection(context.Background(), client, spec); err != nil || !applied {
		t.Fatalf("first call: applied=%v err=%v", applied, err)
	}
	// A converged second call must not touch the forge again.
	applied, err := EnsureProtection(context.Background(), client, spec)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if applied {
		t.Fatal("converged protection re-applied; EnsureProtection is not idempotent")
	}
	puts := 0
	for _, c := range fake.ProtectionCalls() {
		if c.Method == "PUT" {
			puts++
		}
	}
	if puts != 1 {
		t.Fatalf("recorded %d PUTs, want 1", puts)
	}
}

func TestEnsureProtectionAddsCheckWithoutReplacing(t *testing.T) {
	// Repos arrive with their own required checks. jiv adds its context; it
	// never removes another tool's check.
	fake := githubfake.New()
	defer fake.Close()
	fake.SeedProtection("owner/repo", "main", githubfake.Protection{
		RequiredStatusChecks: &githubfake.RequiredStatusChecks{
			Strict: true,
			Checks: []githubfake.StatusCheck{{Context: "ci/test"}},
		},
		EnforceAdmins: githubfake.Enabled{Enabled: false},
	})
	client := &LiveProtectionClient{BaseURL: fake.URL, Token: "tok"}

	spec := protectSpec() // Strict: false — must not downgrade the existing strict
	applied, err := EnsureProtection(context.Background(), client, spec)
	if err != nil {
		t.Fatalf("EnsureProtection: %v", err)
	}
	if !applied {
		t.Fatal("divergent protection reported applied=false")
	}
	p, _ := fake.Protection("owner/repo", "main")
	if len(p.RequiredStatusChecks.Checks) != 2 {
		t.Fatalf("checks = %+v, want ci/test plus %q", p.RequiredStatusChecks.Checks, CheckName)
	}
	found := map[string]bool{}
	for _, c := range p.RequiredStatusChecks.Checks {
		found[c.Context] = true
	}
	if !found["ci/test"] || !found[CheckName] {
		t.Fatalf("checks = %+v; both ci/test and %q required", p.RequiredStatusChecks.Checks, CheckName)
	}
	if !p.RequiredStatusChecks.Strict {
		t.Fatal("strict was downgraded; the automation only tightens")
	}
}

func TestEnsureProtectionTightenOnlyEnforceAdmins(t *testing.T) {
	// An existing enforce_admins=true is never relaxed, whatever the spec says.
	fake := githubfake.New()
	defer fake.Close()
	fake.SeedProtection("owner/repo", "main", githubfake.Protection{
		RequiredStatusChecks: &githubfake.RequiredStatusChecks{
			Checks: []githubfake.StatusCheck{{Context: CheckName}},
		},
		EnforceAdmins: githubfake.Enabled{Enabled: true},
	})
	client := &LiveProtectionClient{BaseURL: fake.URL, Token: "tok"}
	spec := protectSpec()
	spec.EnforceAdmins = false

	applied, err := EnsureProtection(context.Background(), client, spec)
	if err != nil {
		t.Fatalf("EnsureProtection: %v", err)
	}
	if applied {
		t.Fatal("tighten-only state re-applied; want convergence without a PUT")
	}
	p, _ := fake.Protection("owner/repo", "main")
	if !p.EnforceAdmins.Enabled {
		t.Fatal("enforce_admins was relaxed; the automation only tightens")
	}
}

func TestEnsureProtectionPreservesReviewsAndRestrictions(t *testing.T) {
	// Review requirements and restrictions are the repo's settings: the
	// PUT round-trips them verbatim instead of clobbering them.
	fake := githubfake.New()
	defer fake.Close()
	reviews := json.RawMessage(`{"dismiss_stale_reviews":true,"required_approving_review_count":1}`)
	restrictions := json.RawMessage(`{"users":["vj"],"teams":[],"apps":[]}`)
	fake.SeedProtection("owner/repo", "main", githubfake.Protection{
		RequiredStatusChecks: &githubfake.RequiredStatusChecks{
			Checks: []githubfake.StatusCheck{{Context: "ci/test"}},
		},
		EnforceAdmins:              githubfake.Enabled{Enabled: false},
		RequiredPullRequestReviews: &reviews,
		Restrictions:               &restrictions,
	})
	client := &LiveProtectionClient{BaseURL: fake.URL, Token: "tok"}

	if _, err := EnsureProtection(context.Background(), client, protectSpec()); err != nil {
		t.Fatalf("EnsureProtection: %v", err)
	}
	p, _ := fake.Protection("owner/repo", "main")
	if p.RequiredPullRequestReviews == nil || !strings.Contains(string(*p.RequiredPullRequestReviews), `"dismiss_stale_reviews":true`) {
		t.Fatalf("required_pull_request_reviews clobbered: %s", p.RequiredPullRequestReviews)
	}
	if p.Restrictions == nil || !strings.Contains(string(*p.Restrictions), `"users":["vj"]`) {
		t.Fatalf("restrictions clobbered: %s", p.Restrictions)
	}
	if len(p.RequiredStatusChecks.Checks) != 2 {
		t.Fatalf("checks = %+v, want the existing check preserved", p.RequiredStatusChecks.Checks)
	}
}

func TestEnsureProtectionSchemaErrors(t *testing.T) {
	fake := githubfake.New()
	defer fake.Close()
	client := &LiveProtectionClient{BaseURL: fake.URL, Token: "tok"}

	cases := map[string]ProtectionSpec{
		"repo without owner": {Repo: "justname", Branch: "main", CheckContext: CheckName},
		"empty branch":       {Repo: "owner/repo", Branch: "", CheckContext: CheckName},
	}
	for name, spec := range cases {
		if _, err := EnsureProtection(context.Background(), client, spec); err == nil {
			t.Errorf("%s: accepted; want E_SCHEMA", name)
		} else if !errs.Is(err, "E_SCHEMA") {
			t.Errorf("%s: error = %v, want E_SCHEMA", name, err)
		}
	}
	if calls := fake.ProtectionCalls(); len(calls) != 0 {
		t.Errorf("schema failures reached the forge: %+v", calls)
	}

	// An empty CheckContext defaults to the stable jiv/claim context.
	fake2 := githubfake.New()
	defer fake2.Close()
	client2 := &LiveProtectionClient{BaseURL: fake2.URL, Token: "tok"}
	if _, err := EnsureProtection(context.Background(), client2, ProtectionSpec{Repo: "owner/repo", Branch: "main"}); err != nil {
		t.Fatalf("EnsureProtection with default context: %v", err)
	}
	p, _ := fake2.Protection("owner/repo", "main")
	if len(p.RequiredStatusChecks.Checks) != 1 || p.RequiredStatusChecks.Checks[0].Context != CheckName {
		t.Fatalf("checks = %+v, want the default %q context", p.RequiredStatusChecks.Checks, CheckName)
	}
}

func TestEnsureProtectionAPIFailureSurfaces(t *testing.T) {
	// A swallowed delivery failure would leave the branch ungated while
	// looking configured — named error, fail closed (Article VII).
	fake := githubfake.New()
	defer fake.Close()
	fake.SetError(403)
	client := &LiveProtectionClient{BaseURL: fake.URL, Token: "tok"}

	_, err := EnsureProtection(context.Background(), client, protectSpec())
	if err == nil {
		t.Fatal("EnsureProtection succeeded against a failing API; want an error")
	}
	if !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("error = %v, want E_HOST_UNREACHABLE", err)
	}
}

func TestLiveProtectionClientRoundTrip(t *testing.T) {
	// The production client speaks the real wire: GET 404 means absent,
	// PUT stores, GET returns the stored shape.
	fake := githubfake.New()
	defer fake.Close()
	client := &LiveProtectionClient{BaseURL: fake.URL, Token: "forge-token"}

	p, err := client.GetProtection(context.Background(), "owner/repo", "feature/x")
	if err != nil {
		t.Fatalf("GetProtection: %v", err)
	}
	if p != nil {
		t.Fatalf("absent protection = %+v, want nil", p)
	}
	if _, err := EnsureProtection(context.Background(), client, ProtectionSpec{
		Repo: "owner/repo", Branch: "feature/x", CheckContext: CheckName, Strict: true, EnforceAdmins: true,
	}); err != nil {
		t.Fatalf("EnsureProtection: %v", err)
	}
	p, err = client.GetProtection(context.Background(), "owner/repo", "feature/x")
	if err != nil {
		t.Fatalf("GetProtection: %v", err)
	}
	if p == nil || len(p.RequiredStatusChecks.Checks) != 1 || p.RequiredStatusChecks.Checks[0].Context != CheckName {
		t.Fatalf("protection = %+v, want the %q context", p, CheckName)
	}
	if !p.RequiredStatusChecks.Strict || !p.EnforceAdmins.Enabled {
		t.Fatalf("protection = %+v; want strict and enforce_admins", p)
	}
}
