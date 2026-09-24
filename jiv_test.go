package jiv_test

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"jiv.dev/jiv"
	"jiv.dev/jiv/internal/action"
)

// ---- fixtures ----

// gitRun runs a git command in dir with a fixed author identity.
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// sampleRepo builds the quickstart's partner repository: a python-ish
// parser, a ci check script, one commit on main.
func sampleRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(dir, "src/parser"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src/parser/reader.py"),
		[]byte("def read(path):\n    return open(path).read().splitlines()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"),
		[]byte("#!/bin/sh\nset -e\ngrep -q 'def read' src/parser/reader.py\necho ci ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

// newClient opens a Client over a fresh sample repository.
func newClient(t *testing.T) (*jiv.Client, string) {
	t.Helper()
	dir := sampleRepo(t)
	client, _, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client, dir
}

// runClaim walks intend -> adopt -> edit -> claim and returns the claim id.
func runClaim(t *testing.T, client *jiv.Client, dir string) string {
	t.Helper()
	ctx := context.Background()
	intent, err := client.Intend(ctx, jiv.IntendInput{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(filepath.Dir(dir), "wt-sdk")
	attempt, err := client.Adopt(ctx, jiv.AdoptInput{Locator: wt, Intent: intent.Intent})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "src/parser/reader.py"),
		[]byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	claim, err := client.Claim(ctx, jiv.ClaimInput{Attempt: attempt.Attempt, Stamp: true, Fulfills: true, Rationale: "stream lines instead of reading the whole file"})
	if err != nil {
		t.Fatal(err)
	}
	return claim.Claim
}

// ---- surface definition (WS9.1) ----

// The SDK is the library-first surface (Article I): every registry verb must
// be reachable as a Client method, under the module path (D-01).
func TestSurfaceParity(t *testing.T) {
	for _, verb := range action.Names() {
		name := strings.ToUpper(verb[:1]) + verb[1:]
		if _, ok := reflect.TypeOf(&jiv.Client{}).MethodByName(name); !ok {
			t.Errorf("Client has no %s method; the SDK must expose all eight registry verbs (Article X)", name)
		}
	}
}

// The verb methods share one shape: (ctx, In) -> (Out, error). The pins are
// compile-time method expressions: a change to any verb method's signature
// breaks the build — exactly what a stable surface means (WS9.1).
func TestVerbMethodSignatures(t *testing.T) {
	var _ func(*jiv.Client, context.Context, jiv.IntendInput) (jiv.IntendOutput, error) = (*jiv.Client).Intend
	var _ func(*jiv.Client, context.Context, jiv.AdoptInput) (jiv.AdoptOutput, error) = (*jiv.Client).Adopt
	var _ func(*jiv.Client, context.Context, jiv.ClaimInput) (jiv.ClaimOutput, error) = (*jiv.Client).Claim
	var _ func(*jiv.Client, context.Context, jiv.VerifyInput) (jiv.VerifyOutput, error) = (*jiv.Client).Verify
	var _ func(*jiv.Client, context.Context, jiv.CompareInput) (jiv.CompareOutput, error) = (*jiv.Client).Compare
	var _ func(*jiv.Client, context.Context, jiv.AdmitInput) (jiv.AdmitOutput, error) = (*jiv.Client).Admit
	var _ func(*jiv.Client, context.Context, jiv.RevokeInput) (jiv.RevokeOutput, error) = (*jiv.Client).Revoke
	var _ func(*jiv.Client, context.Context, jiv.WhyInput) (jiv.WhyOutput, error) = (*jiv.Client).Why
}

// Init is idempotent and reports what it created; Open re-opens what Init
// bootstrapped, and refuses an uninitialized repository.
func TestInitAndOpenLifecycle(t *testing.T) {
	dir := sampleRepo(t)
	first, out, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if out["principal"] != "user:vj@example.com" {
		t.Fatalf("principal: %v", out["principal"])
	}
	created, ok := out["created"].([]string)
	if !ok || len(created) == 0 {
		t.Fatalf("init reported nothing created: %v", out["created"])
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, out2, err := jiv.Init(dir, jiv.InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if created, ok := out2["created"].([]string); ok && len(created) != 0 {
		t.Fatalf("second init created things again: %v", created)
	}
	defer second.Close()

	reopened, err := jiv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err := reopened.Intend(context.Background(), jiv.IntendInput{Goal: "second intent", Footprint: []string{"src/**"}}); err != nil {
		t.Fatalf("reopened client cannot run verbs: %v", err)
	}
	if _, err := jiv.Open(filepath.Dir(dir)); err == nil {
		t.Fatal("Open outside an initialized repository must fail")
	}
}

// Every error the SDK returns is a *jiv.Error with the five teaching fields
// (FR-802, Article VI).
func TestTeachingErrorsSurface(t *testing.T) {
	client, _ := newClient(t)
	ctx := context.Background()
	_, err := client.Intend(ctx, jiv.IntendInput{Goal: "no footprint"})
	var jivErr *jiv.Error
	if !errors.As(err, &jivErr) {
		t.Fatalf("error is not a *jiv.Error: %v (%T)", err, err)
	}
	if jivErr.Code != "E_FOOTPRINT_EMPTY" {
		t.Fatalf("code: %s", jivErr.Code)
	}
	for field, got := range map[string]string{
		"message": jivErr.Message, "what_failed": jivErr.WhatFailed, "why": jivErr.Why, "example": jivErr.Example,
	} {
		if strings.TrimSpace(got) == "" {
			t.Errorf("%s is empty on the teaching error", field)
		}
	}
	if !jiv.IsErrorCode(err, "E_FOOTPRINT_EMPTY") || jiv.IsErrorCode(err, "E_SCHEMA") {
		t.Fatalf("IsErrorCode misreports: %v", err)
	}
	if jiv.ErrorCode(nil) != "" || jiv.ErrorCode(errors.New("x")) != "E_INTERNAL" {
		t.Fatal("ErrorCode fallback is wrong")
	}
}

// The closed set stays closed: unknown verbs and the remaining stub verb
// teach, they never guess (Article VII). compare is real since T-51; its
// teaching error is the real verb's input rule, not a stub marker.
func TestStubVerbsTeach(t *testing.T) {
	client, dir := newClient(t)
	ctx := context.Background()
	claimID := runClaim(t, client, dir)
	if _, err := client.Compare(ctx, jiv.CompareInput{Claims: []string{claimID}}); !jiv.IsErrorCode(err, "E_SCHEMA") {
		t.Fatalf("compare: %v", err)
	}
	if _, err := client.Revoke(ctx, jiv.RevokeInput{Claim: claimID}); !jiv.IsErrorCode(err, "E_NOT_IMPLEMENTED") {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := client.InvokeJSON(ctx, "deploy", map[string]any{}); !jiv.IsErrorCode(err, "E_UNKNOWN_VERB") {
		t.Fatalf("unknown verb: %v", err)
	}
}

// The typed surface runs one claim's whole journey — the same walk the CLI
// quickstart does — through the one action registry (Article VI parity).
func TestFullJourneyThroughRegistry(t *testing.T) {
	client, dir := newClient(t)
	ctx := context.Background()

	claimID := runClaim(t, client, dir)

	v, err := client.Verify(ctx, jiv.VerifyInput{Claims: []string{claimID}, Wait: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.PerClaim) != 1 || v.PerClaim[0].Receipts[0].FinalState != "pass" {
		t.Fatalf("verify: %+v", v)
	}
	if !strings.HasPrefix(v.PerClaim[0].State, "verified under policy default@0") {
		t.Fatalf("state: %s", v.PerClaim[0].State)
	}

	admit, err := client.Admit(ctx, jiv.AdmitInput{Claim: claimID, Mode: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if admit.Decision != "admit" || admit.Policy.Name != "default" || admit.Policy.Version != 0 {
		t.Fatalf("admit: %+v", admit)
	}

	// Unknown input fields are rejected, never ignored (Article VII, G-8).
	if _, err := client.InvokeJSON(ctx, "why", map[string]any{"target": "x", "nonsense": 1}); err == nil {
		t.Fatal("unknown field accepted")
	}

	why, err := client.Why(ctx, jiv.WhyInput{Target: "src/parser/reader.py:1"})
	if err != nil {
		t.Fatal(err)
	}
	if why.Record != "chain" || why.Claim.Claim != claimID || why.Audit == "" {
		t.Fatalf("why: %+v", why)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
}

// InvokeJSON is the raw registry path: JSON in, JSON out, the same wire
// shapes as the CLI and HTTP surfaces (Article VI); WithBudget truncates
// with a _steering object instead of lying (FR-803).
func TestInvokeJSONParityAndBudget(t *testing.T) {
	client, dir := newClient(t)
	ctx := context.Background()
	claimID := runClaim(t, client, dir)
	if _, err := client.Verify(ctx, jiv.VerifyInput{Claims: []string{claimID}, Wait: true}); err != nil {
		t.Fatal(err)
	}

	// Typed and raw paths agree for the same input.
	typed, err := client.Why(ctx, jiv.WhyInput{Target: claimID})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := client.InvokeJSON(ctx, "why", jiv.WhyInput{Target: claimID})
	if err != nil {
		t.Fatal(err)
	}
	var asMap map[string]any
	if err := json.Unmarshal(raw, &asMap); err != nil {
		t.Fatal(err)
	}
	if asMap["record"] != typed.Record {
		t.Fatalf("parity: %v vs %v", asMap["record"], typed.Record)
	}

	// A tight budget truncates and steers instead of lying (FR-803).
	tight, err := client.InvokeJSON(ctx, "why", jiv.WhyInput{Target: claimID}, jiv.WithBudget(30))
	if err != nil {
		t.Fatal(err)
	}
	var budgeted map[string]any
	if err := json.Unmarshal(tight, &budgeted); err != nil {
		t.Fatal(err)
	}
	if _, ok := budgeted["_steering"]; !ok {
		t.Fatalf("budgeted output has no _steering: %s", tight)
	}
	if budgeted["record"] != typed.Record {
		t.Fatalf("truncation dropped the headline: %s", tight)
	}
	// Truncation shrinks as far as the headline fields allow and reports the
	// rest in _steering; it must at least be smaller than the full answer.
	if action.EstimateTokens(tight) >= action.EstimateTokens(raw) {
		t.Fatalf("budget did not shrink the output: %d vs %d tokens",
			action.EstimateTokens(tight), action.EstimateTokens(raw))
	}
}

// Every exported symbol in the root package carries a doc comment — types
// and aliases included, since a pure-AST walk cannot be fooled by aliases
// (WS9.1: godoc on the whole exported surface).
func TestGodocOnEveryExportedSymbol(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	missing := func(where, text string) {
		if strings.TrimSpace(text) == "" {
			t.Errorf("%s has no godoc (WS9.1: every exported symbol is documented)", where)
		}
	}
	count := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !token.IsExported(d.Name.Name) {
					continue
				}
				count++
				kind := "func "
				if d.Recv != nil {
					kind = "method "
				}
				missing(kind+d.Name.Name, d.Doc.Text())
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if !token.IsExported(s.Name.Name) {
							continue
						}
						count++
						docText := s.Doc.Text()
						if docText == "" {
							docText = d.Doc.Text()
						}
						missing("type "+s.Name.Name, docText)
						if st, ok := s.Type.(*ast.StructType); ok {
							for _, field := range st.Fields.List {
								for _, n := range field.Names {
									if token.IsExported(n.Name) {
										missing("field "+s.Name.Name+"."+n.Name, field.Doc.Text())
									}
								}
							}
						}
					case *ast.ValueSpec:
						for _, n := range s.Names {
							if !token.IsExported(n.Name) {
								continue
							}
							count++
							docText := s.Doc.Text()
							if docText == "" {
								docText = d.Doc.Text()
							}
							missing("value "+n.Name, docText)
						}
					}
				}
			}
		}
	}
	if count < 40 {
		t.Fatalf("surface inspection found only %d exported symbols — the walk is broken", count)
	}
}
