package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/contracts-provisional/githubfake"
	"jiv.dev/jiv/internal/forge"
)

// TestForgeProtectCLI drives the protect subcommand end to end against the
// githubfake double: converge, idempotent no-op on the second run, and the
// token error path.
func TestForgeProtectCLI(t *testing.T) {
	fake := githubfake.New()
	defer fake.Close()

	t.Setenv("JIV_FORGE_TOKEN", "tok")
	call := func(args ...string) (int, map[string]any) {
		var out bytes.Buffer
		code := run(append([]string{"forge"}, args...), strings.NewReader(""), &out, &out)
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("%v: non-JSON output (%d): %s", args, code, out.String())
		}
		return code, m
	}

	base := []string{"protect", "--repo", "owner/repo", "--branch", "main", "--forge-url", fake.URL}
	if code, m := call(base...); code != 0 || m["updated"] != true || m["required_check"] != forge.CheckName {
		t.Fatalf("%d %v", code, m)
	}
	p, _ := fake.Protection("owner/repo", "main")
	if len(p.RequiredStatusChecks.Checks) != 1 || p.RequiredStatusChecks.Checks[0].Context != forge.CheckName {
		t.Fatalf("checks = %+v, want jiv/claim required", p.RequiredStatusChecks.Checks)
	}
	// Idempotent: the second run writes nothing (updated false).
	if code, m := call(base...); code != 0 || m["updated"] != false {
		t.Fatalf("second run: %d %v, want a no-op", code, m)
	}

	// A missing token env is a named schema error before any HTTP call.
	t.Setenv("JIV_FORGE_TOKEN", "")
	var out bytes.Buffer
	if code := run([]string{"forge", "protect", "--repo", "owner/repo", "--branch", "main", "--forge-url", fake.URL}, strings.NewReader(""), &out, &out); code != 1 {
		t.Fatalf("token missing: exit %d", code)
	}
	var e map[string]any
	if err := json.Unmarshal(out.Bytes(), &e); err != nil || e["code"] != "E_SCHEMA" {
		t.Fatalf("token error = %v (%v)", e, err)
	}
}

// TestForgeScanCLI runs the scan through the CLI on a plain repository: the
// unclaimed baseline is a finding, the exit code is deny-shaped (3), and
// the summary names SC-05.
func TestForgeScanCLI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(dir, 0o755)
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "no claim here")
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	t.Setenv("JIV_PRINCIPAL", "user:cli@example.com")

	var out bytes.Buffer
	if code := run([]string{"init"}, strings.NewReader(""), &out, &out); code != 0 {
		t.Fatalf("init: %d %s", code, out.String())
	}
	out.Reset()
	code := run([]string{"forge", "scan", "--durable-ref", "refs/heads/main"}, strings.NewReader(""), &out, &out)
	var res struct {
		Commits  int `json:"commits"`
		Admitted int `json:"admitted"`
		Findings []struct {
			Classification string `json:"classification"`
		} `json:"findings"`
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("scan output not JSON: %s (%v)", out.String(), err)
	}
	if code != 3 || res.Commits != 1 || len(res.Findings) != 1 || res.Findings[0].Classification != forge.ClassUnclaimed {
		t.Fatalf("scan: exit %d, %+v", code, res)
	}
}

// TestForgeArgErrors pins the teaching errors: no subcommand, unknown
// subcommand, unknown flag — all E_SCHEMA, exit 1.
func TestForgeArgErrors(t *testing.T) {
	cases := [][]string{
		{"forge"},
		{"forge", "polish"},
		{"forge", "scan", "--nope"},
	}
	for _, args := range cases {
		var out bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &out); code != 1 {
			t.Fatalf("%v: exit %d, want 1 (%s)", args, code, out.String())
		}
		var e map[string]any
		if err := json.Unmarshal(out.Bytes(), &e); err != nil || e["code"] != "E_SCHEMA" {
			t.Fatalf("%v: error = %v (%v)", args, e, err)
		}
	}
}
