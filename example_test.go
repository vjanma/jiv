package jiv_test

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"jiv.dev/jiv"
)

// ---- example scaffolding ----

// demoDir prepares a small demo repository (a git repo with a python parser
// and a ci check script) and a cleanup function. The examples run against it
// so they are honest: every output below is what the calls really return.
func demoDir() (string, func()) {
	parent, err := os.MkdirTemp("", "jiv-example")
	if err != nil {
		log.Fatal(err)
	}
	dir := filepath.Join(parent, "repo")
	if err := os.MkdirAll(filepath.Join(dir, "src/parser"), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src/parser/reader.py"),
		[]byte("def read(path):\n    return open(path).read().splitlines()\n"), 0o644); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"),
		[]byte("#!/bin/sh\nset -e\ngrep -q 'def read' src/parser/reader.py\necho ci ok\n"), 0o755); err != nil {
		log.Fatal(err)
	}
	gitOut(dir, "init", "-q", "-b", "main")
	gitOut(dir, "add", "-A")
	gitOut(dir, "commit", "-q", "-m", "initial")
	return dir, func() { os.RemoveAll(parent) }
}

func gitOut(dir string, args ...string) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Vj", "GIT_AUTHOR_EMAIL=vj@example.com",
		"GIT_COMMITTER_NAME=Vj", "GIT_COMMITTER_EMAIL=vj@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// claimInDemo walks intend -> adopt -> edit -> claim in a demo repository —
// the steps shown one verb at a time in the earlier examples — and returns
// the claim id.
func claimInDemo(client *jiv.Client, dir string) string {
	ctx := context.Background()
	intent, err := client.Intend(ctx, jiv.IntendInput{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})
	if err != nil {
		log.Fatal(err)
	}
	wt := filepath.Join(filepath.Dir(dir), "wt-example")
	attempt, err := client.Adopt(ctx, jiv.AdoptInput{Locator: wt, Intent: intent.Intent})
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "src/parser/reader.py"),
		[]byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644); err != nil {
		log.Fatal(err)
	}
	claim, err := client.Claim(ctx, jiv.ClaimInput{Attempt: attempt.Attempt, Stamp: true, Fulfills: true})
	if err != nil {
		log.Fatal(err)
	}
	return claim.Claim
}

// ---- the examples ----

func ExampleInit() {
	dir, cleanup := demoDir()
	defer cleanup()

	client, out, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	fmt.Println(out["principal"], filepath.Base(out["ledger"].(string)))
	// Output: user:vj@example.com ledger.db
}

func ExampleClient_Intend() {
	dir, cleanup := demoDir()
	defer cleanup()
	client, _, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	intent, err := client.Intend(context.Background(), jiv.IntendInput{
		Goal:      "make CSV parser streaming",
		Footprint: []string{"src/parser/**"},
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(intent.State, intent.Advice.Tier, len(intent.Advice.Overlapping))
	// Output: open standard 0
}

func ExampleClient_Adopt() {
	dir, cleanup := demoDir()
	defer cleanup()
	client, _, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()

	intent, err := client.Intend(ctx, jiv.IntendInput{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})
	if err != nil {
		log.Fatal(err)
	}
	attempt, err := client.Adopt(ctx, jiv.AdoptInput{
		Locator: filepath.Join(filepath.Dir(dir), "wt-example"),
		Intent:  intent.Intent,
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(strings.HasPrefix(attempt.Attempt, "sha256:"), attempt.Coverage)
	// Output: true tree-only
}

func ExampleClient_Claim() {
	dir, cleanup := demoDir()
	defer cleanup()
	client, _, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()

	intent, err := client.Intend(ctx, jiv.IntendInput{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})
	if err != nil {
		log.Fatal(err)
	}
	wt := filepath.Join(filepath.Dir(dir), "wt-example")
	attempt, err := client.Adopt(ctx, jiv.AdoptInput{Locator: wt, Intent: intent.Intent})
	if err != nil {
		log.Fatal(err)
	}
	// The agent works in its worktree.
	if err := os.WriteFile(filepath.Join(wt, "src/parser/reader.py"),
		[]byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644); err != nil {
		log.Fatal(err)
	}
	claim, err := client.Claim(ctx, jiv.ClaimInput{Attempt: attempt.Attempt, Stamp: true, Fulfills: true})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(strings.HasPrefix(claim.Trailer, "Jiv-Claim: sha256:"), len(claim.ChangedPaths))
	// Output: true 1
}

func ExampleClient_Verify() {
	dir, cleanup := demoDir()
	defer cleanup()
	client, _, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	claimID := claimInDemo(client, dir)

	v, err := client.Verify(ctx, jiv.VerifyInput{Claims: []string{claimID}, Wait: true})
	if err != nil {
		log.Fatal(err)
	}
	per := v.PerClaim[0]

	fmt.Println(per.Receipts[0].FinalState, strings.HasPrefix(per.State, "verified under policy default@0"))
	// Output: pass true
}

func ExampleClient_Admit() {
	dir, cleanup := demoDir()
	defer cleanup()
	client, _, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	claimID := claimInDemo(client, dir)

	if _, err := client.Verify(ctx, jiv.VerifyInput{Claims: []string{claimID}, Wait: true}); err != nil {
		log.Fatal(err)
	}
	admit, err := client.Admit(ctx, jiv.AdmitInput{Claim: claimID, Mode: "local"})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(admit.Decision, admit.Policy.Name+"@"+strconv.Itoa(admit.Policy.Version))
	// Output: admit default@0
}

func ExampleClient_Why() {
	dir, cleanup := demoDir()
	defer cleanup()
	client, _, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	claimID := claimInDemo(client, dir)

	if _, err := client.Verify(ctx, jiv.VerifyInput{Claims: []string{claimID}, Wait: true}); err != nil {
		log.Fatal(err)
	}
	if _, err := client.Admit(ctx, jiv.AdmitInput{Claim: claimID, Mode: "local"}); err != nil {
		log.Fatal(err)
	}

	// Which claim wrote this line, under which intent and policy?
	why, err := client.Why(ctx, jiv.WhyInput{Target: "src/parser/reader.py:1"})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(why.Record, why.Claim.Claim == claimID, why.Audit != "")
	// Output: chain true true
}
