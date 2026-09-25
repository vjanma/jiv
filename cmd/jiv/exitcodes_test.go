package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/repo"
)

// The decision channel (FR-801): exit 0 admit, 1 error, 3 deny, 4 route.
// TestCLIRoundTrip covers 0 and 1; these tests pin deny and route.

// newExitCodeRepo scaffolds a jiv-initialized git workspace whose ci check
// runs the given script, and pins JIV_PRINCIPAL for the test's duration.
func newExitCodeRepo(t *testing.T, checkScript string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/a.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"), []byte(checkScript), 0o755)
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	os.Chdir(dir)
	t.Setenv("JIV_PRINCIPAL", "user:cli@example.com")
	var out bytes.Buffer
	if code := run([]string{"init"}, strings.NewReader(""), &out, &out); code != 0 {
		t.Fatalf("init: %d %s", code, out.String())
	}
	return dir
}

// seedClaim drives intend → adopt → edit → claim --stamp → verify and
// returns the claim id, the pre-admission flow every decision runs after.
func seedClaim(t *testing.T, call func(...string) (int, map[string]any)) string {
	t.Helper()
	code, m := call("intend", "stream it", "--footprint", "src/**")
	if code != 0 || m["intent"] == nil {
		t.Fatalf("intend: %d %v", code, m)
	}
	code, m = call("adopt", "--json", `{"locator":"../wt-exit","intent":"`+m["intent"].(string)+`"}`)
	if code != 0 {
		t.Fatalf("adopt: %d %v", code, m)
	}
	os.WriteFile(filepath.Join("..", "wt-exit", "src", "a.txt"), []byte("two\n"), 0o644)
	code, m = call("claim", m["attempt"].(string), "--stamp")
	if code != 0 {
		t.Fatalf("claim: %d %v", code, m)
	}
	claim := m["claim"].(string)
	if code, _ := call("verify", claim); code != 0 {
		t.Fatal("verify failed")
	}
	return claim
}

func TestExitCodeDeny(t *testing.T) {
	newExitCodeRepo(t, "#!/bin/sh\nexit 1\n") // the repository's existing CI fails
	call := func(args ...string) (int, map[string]any) {
		var out bytes.Buffer
		code := run(args, strings.NewReader(""), &out, &out)
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("%v: non-JSON output (%d): %s", args, code, out.String())
		}
		return code, m
	}
	claim := seedClaim(t, call)
	code, m := call("admit", claim)
	if code != 3 || m["decision"] != "deny" {
		t.Fatalf("admit with a failing check: code %d decision %v, want 3 deny", code, m["decision"])
	}
}

func TestExitCodeRoute(t *testing.T) {
	dir := newExitCodeRepo(t, "#!/bin/sh\ntest -f src/a.txt\n")
	// A repository policy whose standard tier requires a human approval:
	// checks pass, so the only unmet requirement is the human (route).
	os.WriteFile(filepath.Join(dir, ".jiv", "policy.yaml"), []byte(`name: route-test
version: 1
signed_by: user:cli@example.com
tiers:
  - name: standard
    require_check: [{ check: ci, tier_cost: 2 }]
    require_human: { role: release-lead, timeout: 72h, on_timeout: deny }
retry: { max_inconclusive: 2 }
expiry: { claim_tree_ttl: 30d, evidence_ttl: 90d, advice_lookback: 180d }
`), 0o644)
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.SignFile(dir, r.Keys); err != nil {
		t.Fatalf("sign policy: %v", err)
	}
	call := func(args ...string) (int, map[string]any) {
		var out bytes.Buffer
		code := run(args, strings.NewReader(""), &out, &out)
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("%v: non-JSON output (%d): %s", args, code, out.String())
		}
		return code, m
	}
	claim := seedClaim(t, call)
	code, m := call("admit", claim)
	if code != 4 || m["decision"] != "route" {
		t.Fatalf("admit under require_human: code %d decision %v, want 4 route", code, m["decision"])
	}
}
