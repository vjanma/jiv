// Package httpserver_test holds WS6.4's acceptance tests: the frozen
// OpenAPI served over HTTP with registry JSON shapes (Article VI), WS3
// bearer verification per write, the FR-802 error shape, the forge
// surfaces, and the conformance corpus through the HTTP boundary.
package httpserver_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/conformance"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/httpserver"
	"jiv.dev/jiv/internal/identity"
	"jiv.dev/jiv/internal/repo"
	"jiv.dev/jiv/internal/verbfx"
)

const principal = "user:vj@example.com"

// sampleRepo mirrors internal/verbs' sample: a git repo with a Python
// source tree and a ci.sh double that greps for the function it defines.
func sampleRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(dir, "src/parser"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src/parser/reader.py"), []byte("def read(path):\n    return open(path).read().splitlines()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ci := "#!/bin/sh\nset -e\ngrep -q 'def read' src/parser/reader.py\nif grep -q 'TODO' src/parser/reader.py; then echo 'TODO left in reader'; exit 1; fi\necho ci ok\n"
	if err := os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"), []byte(ci), 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-q", "-m", "initial")
	return dir
}

// mintToken mints a per-run agent token for the principal over every verb
// and registers the agent's ceiling in the repo-local agents registry
// (repo state the human maintains — the intersection rule's agent leg).
func mintToken(t *testing.T, dir string) string {
	t.Helper()
	r, err := repo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close() //nolint:errcheck // test fixture
	signer, err := r.Signer(principal)
	if err != nil {
		t.Fatal(err)
	}
	var scope []identity.ScopeGrant
	for _, v := range []string{"intend", "adopt", "claim", "verify", "compare", "admit", "revoke", "why"} {
		scope = append(scope, identity.ScopeGrant{Verb: v, Path: "**"})
	}
	agents := identity.AgentRegistry{Version: 1, Agents: []identity.AgentRegistration{
		{Pattern: "agent:test/*", Ceiling: scope},
	}}
	b, err := json.Marshal(agents)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.JivDir, "agents.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	minted, err := identity.Mint(signer, identity.MintInput{
		Principal: principal, PrincipalSource: "config",
		AgentID: "agent:test/runner", Scope: scope,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(minted.Envelope)
}

type fixture struct {
	t   *testing.T
	dir string
	url string
	tok string
	srv *httpserver.Server
	hs  *httptest.Server
}

func newFixture(t *testing.T, opts httpserver.Options) *fixture {
	t.Helper()
	t.Setenv("JIV_PRINCIPAL", principal)
	dir := sampleRepo(t)
	if _, _, err := repo.Init(dir, repo.InitOptions{}); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, dir: dir}
	f.tok = mintToken(t, dir)
	srv, err := httpserver.New(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	f.srv = srv
	f.hs = httptest.NewServer(srv)
	t.Cleanup(func() {
		f.hs.Close()
		if err := f.srv.Close(); err != nil {
			t.Logf("server close: %v", err)
		}
	})
	f.url = f.hs.URL
	return f
}

// post sends one authenticated verb call and decodes the JSON body. The
// response is returned verbatim for assertion.
func (f *fixture) post(path string, in any) (int, map[string]any) {
	f.t.Helper()
	b, err := json.Marshal(in)
	if err != nil {
		f.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, f.url+path, bytes.NewReader(b))
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.tok)
	return f.do(req)
}

func (f *fixture) get(path string) (int, map[string]any) {
	f.t.Helper()
	req, err := http.NewRequest(http.MethodGet, f.url+path, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.do(req)
}

func (f *fixture) do(req *http.Request) (int, map[string]any) {
	f.t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // read path
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		f.t.Fatal(err)
	}
	var m map[string]any
	if len(b) > 0 {
		if err := json.Unmarshal(b, &m); err != nil {
			f.t.Fatalf("%s: body is not JSON: %s", req.URL, b)
		}
	}
	return resp.StatusCode, m
}

// TestJourneyThroughHTTP walks one claim's whole journey over the frozen
// contract's endpoints and asserts registry JSON shapes at every hop
// (Article VI parity: the HTTP answers are the registry's answers).
func TestJourneyThroughHTTP(t *testing.T) {
	f := newFixture(t, httpserver.Options{})
	wt := filepath.Join(filepath.Dir(f.dir), "wt-http")

	code, intent := f.post("/v0/intend", map[string]any{"goal": "make CSV parser streaming", "footprint": []string{"src/parser/**"}})
	if code != http.StatusOK {
		t.Fatalf("intend: %d %v", code, intent)
	}
	I := intent["intent"].(string)
	if advice := intent["advice"].(map[string]any); advice["tier"] != "standard" {
		t.Fatalf("advice: %v", advice)
	}

	code, attempt := f.post("/v0/adopt", map[string]any{"host": "git-worktree", "locator": wt, "intent": I})
	if code != http.StatusOK {
		t.Fatalf("adopt: %d %v", code, attempt)
	}
	A := attempt["attempt"].(string)
	if attempt["coverage"] != "tree-only" {
		t.Fatalf("coverage: %v", attempt)
	}

	if err := os.WriteFile(filepath.Join(wt, "src/parser/reader.py"), []byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, claim := f.post("/v0/claim", map[string]any{"attempt": A, "stamp": true, "fulfills": true, "rationale": "stream lines instead of reading the whole file"})
	if code != http.StatusOK {
		t.Fatalf("claim: %d %v", code, claim)
	}
	C := claim["claim"].(string)
	if claim["trailer"] != "Jiv-Claim: "+C {
		t.Fatalf("trailer: %v", claim)
	}
	stampedCommit := claim["commit"].(map[string]any)["value"].(string)

	code, verify := f.post("/v0/verify", map[string]any{"claims": []string{C}, "wait": true})
	if code != http.StatusOK {
		t.Fatalf("verify: %d %v", code, verify)
	}
	per := verify["per_claim"].([]any)[0].(map[string]any)
	if got := per["state"].(string); !strings.HasPrefix(got, "verified under policy default@0") {
		t.Fatalf("state: %v", per)
	}

	code, admit := f.post("/v0/admit", map[string]any{"claim": C, "mode": "local"})
	if code != http.StatusOK {
		t.Fatalf("admit: %d %v", code, admit)
	}
	if admit["decision"] != "admit" {
		t.Fatalf("decision: %v", admit)
	}

	code, why := f.post("/v0/why", map[string]any{"target": "src/parser/reader.py:1"})
	if code != http.StatusOK {
		t.Fatalf("why: %d %v", code, why)
	}
	if why["record"] != "chain" || why["claim"].(map[string]any)["claim"] != C {
		t.Fatalf("why: %v", why)
	}

	// A second admission is refused with the frozen teaching error (G-4).
	code, dup := f.post("/v0/admit", map[string]any{"claim": C, "mode": "local"})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate admission status: %d %v", code, dup)
	}
	if e := dup["code"].(string); e != "E_DUPLICATE_ADMISSION" {
		t.Fatalf("error code: %v", dup)
	}

	// The forge surface reads the stamped commit through the same server.
	code, check := f.post("/v0/check", map[string]any{"repo": "local", "ref": "refs/heads/main", "head_commit": stampedCommit, "durable_ref": "refs/heads/main", "event": "push"})
	if code != http.StatusOK {
		t.Fatalf("check: %d %v", code, check)
	}
	if check["state"] != "success" || check["claim"] != C {
		t.Fatalf("check verdict: %v", check)
	}
	// The generic webhook (T-42 mount) answers with the same body.
	code, hook := f.post("/v0/webhook", map[string]any{"repo": "local", "ref": "refs/heads/main", "head_commit": stampedCommit, "durable_ref": "refs/heads/main", "event": "push"})
	if code != http.StatusOK || hook["state"] != "success" || hook["claim"] != C {
		t.Fatalf("webhook verdict: %d %v", code, hook)
	}
}

// TestRequireAuthFailsClosed: with RequireAuth, a request without a valid
// WS3 token never reaches a verb (fail closed — Article VII).
func TestRequireAuthFailsClosed(t *testing.T) {
	f := newFixture(t, httpserver.Options{RequireAuth: true})

	req, err := http.NewRequest(http.MethodPost, f.url+"/v0/intend", strings.NewReader(`{"goal":"no token"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	code, e := f.do(req)
	if code != http.StatusUnauthorized {
		t.Fatalf("missing token: %d %v", code, e)
	}
	if e["code"] != "E_UNAUTHORIZED" {
		t.Fatalf("error: %v", e)
	}

	req, err = http.NewRequest(http.MethodPost, f.url+"/v0/intend", strings.NewReader(`{"goal":"bad token"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer not-a-token")
	code, e = f.do(req)
	// A malformed credential is refused before any verb runs; the body is
	// whichever teaching error the verifier raises (an unparseable envelope
	// reports its own schema fault — Wrap never masks it).
	if code != http.StatusUnauthorized {
		t.Fatalf("bad token: %d %v", code, e)
	}
	if c := e["code"].(string); !strings.HasPrefix(c, "E_") {
		t.Fatalf("bad token error is not named: %v", e)
	}

	// With the token, the same verb goes through.
	code, out := f.post("/v0/intend", map[string]any{"goal": "with token", "footprint": []string{"src/parser/**"}})
	if code != http.StatusOK {
		t.Fatalf("valid token: %d %v", code, out)
	}
}

// TestErrorShapeF802: every HTTP error is the frozen teaching shape
// (FR-802) — code, message, what_failed, why, example.
func TestErrorShapeF802(t *testing.T) {
	f := newFixture(t, httpserver.Options{})
	code, e := f.post("/v0/claim", map[string]any{"attempt": "atp_does_not_exist"})
	if code == http.StatusOK {
		t.Fatalf("claim on a missing attempt succeeded: %v", e)
	}
	for _, field := range []string{"code", "message", "what_failed", "why", "example"} {
		if s, ok := e[field].(string); !ok || s == "" {
			t.Fatalf("error body lacks %s: %v", field, e)
		}
	}
	if !strings.HasPrefix(e["code"].(string), "E_") {
		t.Fatalf("code is not named: %v", e["code"])
	}

	// An unknown verb under /v0/ is the Article X refusal — the vocabulary
	// is closed at eight — and it still teaches.
	code, e = f.post("/v0/nonsense", map[string]any{})
	if code != http.StatusNotFound || e["code"] != "E_UNKNOWN_VERB" {
		t.Fatalf("unknown verb: %d %v", code, e)
	}
	for _, field := range []string{"message", "what_failed", "why", "example"} {
		if s, ok := e[field].(string); !ok || s == "" {
			t.Fatalf("unknown-verb error lacks %s: %v", field, e)
		}
	}
	// A non-verb path is a routing fault, not a vocabulary refusal.
	code, e = f.get("/no-such-path")
	if code != http.StatusNotFound || e["code"] != "E_SCHEMA" {
		t.Fatalf("no route: %d %v", code, e)
	}
}

// TestInitEndpoint: POST /v0/init bootstraps the served repository and
// answers with init's own output shape.
func TestInitEndpoint(t *testing.T) {
	f := newFixture(t, httpserver.Options{})
	code, out := f.post("/v0/init", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("init: %d %v", code, out)
	}
	if out["principal"] != principal || out["ledger"] == nil {
		t.Fatalf("init output: %v", out)
	}
}

// TestHealthAndReadiness: /healthz is liveness; /readyz probes the ledger
// and answers 200 while the store is reachable.
func TestHealthAndReadiness(t *testing.T) {
	f := newFixture(t, httpserver.Options{})
	resp, err := http.Get(f.url + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // read path
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz: %d", resp.StatusCode)
	}
	resp, err = http.Get(f.url + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // read path
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("readyz: %d", resp.StatusCode)
	}
}

// TestConformanceThroughHTTP runs the whole conformance corpus through the
// HTTP boundary: verb-level fixtures against a running server (the same
// scaffolds and the same verbfx judgment as the in-process checker),
// ledger-envelope fixtures delegated to the graph checker (the frozen HTTP
// contract has no envelope-append capability).
func TestConformanceThroughHTTP(t *testing.T) {
	conformance.RunAll(t, httpChecker{})
}

type httpChecker struct{}

// pinOf converts the fixture's declared durable-tree digest into the
// server's pin option.
func pinOf(d *conformance.Digest) *digest.Digest {
	if d == nil {
		return nil
	}
	dt := digest.Digest{Kind: d.Kind, Value: d.Value}
	return &dt
}

func (httpChecker) Run(f *conformance.Fixture) conformance.Result {
	if f.Type != conformance.TypeVerb {
		return graph.FixtureChecker{}.Run(f)
	}
	return runVerbThroughHTTP(f)
}

func runVerbThroughHTTP(f *conformance.Fixture) conformance.Result {
	p, cleanup, err := verbfx.Scaffold(f)
	if err != nil {
		return conformance.Result{Code: verbfx.SetupCode, Err: err}
	}
	defer cleanup()
	// Pin first: seeding must run in the fixture's freshness world (the
	// same order as the in-process runner).
	if err := p.Pin(); err != nil {
		return conformance.Result{Code: verbfx.SetupCode, Err: fmt.Errorf("graph reopen: %w", err)}
	}
	if err := p.Seed(); err != nil {
		return conformance.Result{Code: verbfx.SetupCode, Err: err}
	}
	// The request-time graph is the server's, so the pin rides as a server
	// option too.
	srv, err := httpserver.New(p.Repo.Root, httpserver.Options{PinnedDurableTree: pinOf(p.DurableTree)})
	if err != nil {
		return conformance.Result{Code: verbfx.SetupCode, Err: fmt.Errorf("server: %w", err)}
	}
	defer srv.Close() //nolint:errcheck // conformance scaffold
	hs := httptest.NewServer(srv)
	defer hs.Close()

	req, err := http.NewRequest(http.MethodPost, hs.URL+"/v0/"+p.Verb, bytes.NewReader(p.Input))
	if err != nil {
		return conformance.Result{Code: verbfx.SetupCode, Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return conformance.Result{Code: verbfx.SetupCode, Err: err}
	}
	defer resp.Body.Close() //nolint:errcheck // read path
	out, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return conformance.Result{Code: verbfx.SetupCode, Err: err}
	}
	if resp.StatusCode != http.StatusOK {
		var e struct{ Code string }
		if json.Unmarshal(out, &e) == nil && e.Code != "" {
			return conformance.Result{Code: e.Code}
		}
		return conformance.Result{Code: "E_HTTP", Err: fmt.Errorf("%s: %s", resp.Status, out)}
	}
	return verbfx.Judge(f, out)
}
