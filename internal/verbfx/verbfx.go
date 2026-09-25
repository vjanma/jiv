// Package verbfx scaffolds and judges the conformance corpus's verb-level
// fixtures (type "verb"). The scaffolding and judgment are the exact
// machinery internal/verbs' conformance test used (whyfixture_test.go),
// extracted so two boundaries can drive the same fixtures with the same
// judgment: the in-process action registry (Run) and the HTTP server
// (WS6.4's conformance checker).
//
// The package does not import internal/verbs — verbs' internal test files
// cannot import a package that imports the package under test — so callers
// supply the action.Env factory.
package verbfx

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"jiv.dev/jiv/conformance"
	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/repo"
)

// Prepared is one scaffolded fixture workspace: a real repository with the
// fixture's keys installed, ready to seed and to receive one verb invocation.
// The caller owns the returned cleanup (close repo, remove workspace).
type Prepared struct {
	// Repo is the opened scaffolded repository.
	Repo *repo.Repo
	// Verb and Input are the fixture's verb and its invocation input with
	// "$head" resolved to the scaffolded workspace's HEAD commit.
	Verb  string
	Input json.RawMessage
	// DurableTree is the fixture's pinned durable-tree digest, nil when the
	// fixture declares none. Pin installs it on the repo's graph; the HTTP
	// checker takes it as a server option instead.
	DurableTree *conformance.Digest

	fixture *conformance.Fixture
}

// setupErr is the scaffolding failure shape every runner reports.
func setupErr(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}

// SetupCode is the conformance result code for a scaffold that could not be
// brought to the fixture's precondition (D-09's E_LEDGER_SETUP).
const SetupCode = "E_LEDGER_SETUP"

// Scaffold prepares the workspace: git durable line, jiv init, fixture key
// install. It does not seed the ledger prefix (Seed) or pin the durable
// tree (Pin) — callers sequence those to match their boundary.
func Scaffold(f *conformance.Fixture) (*Prepared, func(), error) {
	var input struct {
		Verb   string          `json:"verb"`
		Caller string          `json:"caller"`
		In     json.RawMessage `json:"in"`
	}
	if err := json.Unmarshal(f.Invocation, &input); err != nil {
		return nil, nil, setupErr("invocation: %v", err)
	}
	dir, err := os.MkdirTemp("", "jivverb-")
	if err != nil {
		return nil, nil, setupErr("%v", err)
	}
	cleanup := func() { os.RemoveAll(dir) }
	fail := func(err error) (*Prepared, func(), error) {
		cleanup()
		return nil, nil, err
	}
	if err := scaffoldGit(dir); err != nil {
		return fail(err)
	}
	// Init bootstraps .jiv/ (config, keys dir, ledger) and opens the repo;
	// close it, install the fixture keys, reopen so the keystore serves the
	// generator's deterministic keys and the ledger seeds validate.
	r0, _, err := repo.Init(dir, repo.InitOptions{Principal: input.Caller, DurableRef: "refs/heads/main"})
	if err != nil {
		return fail(setupErr("init: %v", err))
	}
	if err := r0.Close(); err != nil {
		return fail(setupErr("close after init: %v", err))
	}
	if err := InstallKeys(filepath.Join(dir, ".jiv", "keys"), f.Keys); err != nil {
		return fail(setupErr("key install: %v", err))
	}
	r, err := repo.Open(dir)
	if err != nil {
		return fail(setupErr("open: %v", err))
	}
	cleanup = func() {
		r.Close()
		os.RemoveAll(dir)
	}
	verbIn, err := substituteHead(r, input.In)
	if err != nil {
		return fail(setupErr("resolve target: %v", err))
	}
	return &Prepared{Repo: r, Verb: input.Verb, Input: verbIn, DurableTree: f.DurableTree, fixture: f}, cleanup, nil
}

// Pin reopens the repo's graph with the fixture's pinned durable-tree digest
// so freshness matches the fixture's world — while reachability still runs
// against the real git line. A no-op when the fixture declares no tree.
func (p *Prepared) Pin() error {
	if p.DurableTree == nil {
		return nil
	}
	dt := digest.Digest{Kind: p.DurableTree.Kind, Value: p.DurableTree.Value}
	g, err := graph.Open(p.Repo.Ledger, graph.Options{Keys: p.Repo.Keys, Now: p.Repo.Now, DurableTree: func(context.Context) (digest.Digest, bool, error) { return dt, true, nil }})
	if err != nil {
		return err
	}
	p.Repo.Graph = g
	return nil
}

// Seed appends the fixture's ledger prefix. Every seed must be accepted
// (D-09); the first rejection is the caller's setup failure.
func (p *Prepared) Seed() error {
	for i, env := range p.fixture.Ledger {
		if _, err := p.Repo.Graph.Append(context.Background(), env); err != nil {
			return setupErr("prior node rejected, ledger[%d]: %v", i, err)
		}
	}
	return nil
}

// Run drives the fixture through the in-process boundary: the given registry
// with the given env factory (typically the verbs package's Env wrapping
// p.Repo), then judges the answer's shape against the fixture's verb-level
// assertions.
func Run(reg *action.Registry, env func(*Prepared) any, f *conformance.Fixture) conformance.Result {
	p, cleanup, err := Scaffold(f)
	if err != nil {
		return conformance.Result{Code: SetupCode, Err: err}
	}
	defer cleanup()
	if err := p.Pin(); err != nil {
		return conformance.Result{Code: SetupCode, Err: setupErr("graph reopen: %v", err)}
	}
	if err := p.Seed(); err != nil {
		return conformance.Result{Code: SetupCode, Err: err}
	}
	out, err := reg.Invoke(&action.Call{Ctx: context.Background(), Env: env(p)}, p.Verb, p.Input)
	if err != nil {
		return conformance.Result{Code: errs.Code(err), Err: err}
	}
	return Judge(f, out)
}

// Judge enforces the fixture's verb-level assertions against the raw JSON
// output; any mismatch is an E_ASSERTION the runner reports as a fail with
// the reason.
func Judge(f *conformance.Fixture, out []byte) conformance.Result {
	assert := func(format string, args ...any) conformance.Result {
		return conformance.Result{Code: "E_ASSERTION", Err: fmt.Errorf(format, args...)}
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		return assert("output is not JSON: %s", out)
	}
	res := conformance.Result{}
	if rec, ok := m["record"].(string); ok {
		res.Status = rec
	}
	if f.Expect.Record != "" && res.Status != f.Expect.Record {
		return assert("record %q, want %q", res.Status, f.Expect.Record)
	}
	for _, pos := range f.Expect.Redacted {
		v, ok := m[pos]
		if !ok {
			return assert("redacted position %q absent from output", pos)
		}
		elements := []any{v}
		if arr, ok := v.([]any); ok {
			elements = arr
		}
		for _, el := range elements {
			em, ok := el.(map[string]any)
			if !ok || len(em) != 2 || em["redacted"] != true {
				return assert("position %q is not exactly {id, redacted: true}: %v", pos, el)
			}
			if id, _ := em["id"].(string); id == "" {
				return assert("position %q redacted stub carries no id", pos)
			}
		}
	}
	for _, sub := range f.Expect.Contains {
		if !strings.Contains(string(out), sub) {
			return assert("output does not contain %q", sub)
		}
	}
	if f.Expect.ChainMin > 0 {
		chain, _ := m["chain"].([]any)
		if len(chain) < f.Expect.ChainMin {
			return assert("chain has %d nodes, want at least %d", len(chain), f.Expect.ChainMin)
		}
	}
	for path, want := range f.Expect.Fields {
		got, ok := lookupPath(m, path)
		if !ok {
			return assert("field %q absent from output", path)
		}
		if got != want {
			return assert("field %q = %v, want %v", path, got, want)
		}
	}
	if f.Expect.Audit {
		if s, _ := m["audit"].(string); s == "" {
			return assert("expected a recorded audit entry, got %v", m["audit"])
		}
	}
	return res
}

// lookupPath reads a dotted path from decoded JSON ("siblings.0.claim").
func lookupPath(m map[string]any, path string) (any, bool) {
	var cur any = m
	for _, seg := range strings.Split(path, ".") {
		switch node := cur.(type) {
		case map[string]any:
			v, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			var idx int
			if _, err := fmt.Sscanf(seg, "%d", &idx); err != nil || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

// scaffoldGit creates the fixture workspace's durable line: a main branch
// with one ordinary commit (no Jiv-Claim trailer).
func scaffoldGit(dir string) error {
	if err := runGit(dir, "init", "-q", "-b", "main"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("fixture workspace\n"), 0o644); err != nil {
		return err
	}
	if err := runGit(dir, "add", "-A"); err != nil {
		return err
	}
	return runGit(dir, "commit", "-q", "-m", "initial")
}

func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return nil
}

// fixtureSlug mirrors sign.slug's identity-to-filename mapping.
var fixtureSlugRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func fixtureSlug(identity string) string {
	return fixtureSlugRe.ReplaceAllString(identity, "_")
}

// InstallKeys installs the generator's deterministic Ed25519 keys as keystore
// files: the private half derives from the same seed the driver uses (sha256
// of "jiv-fixture-key:<identity>"), so the caller signs with the key the
// ledger's trust set expects. A declared public half that does not match the
// derivation installs as a public-only trust anchor.
func InstallKeys(dir string, keys map[string]string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ids := make([]string, 0, len(keys))
	for id := range keys {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, identity := range ids {
		sum := sha256.Sum256([]byte("jiv-fixture-key:" + identity))
		priv := ed25519.NewKeyFromSeed(sum[:])
		pub, ok := priv.Public().(ed25519.PublicKey)
		if !ok {
			return fmt.Errorf("derived key for %s is not an Ed25519 public key", identity)
		}
		pubB64 := base64.StdEncoding.EncodeToString(pub)
		kf := map[string]string{"identity": identity, "issuer": "local-dev", "algorithm": "ed25519", "public": pubB64}
		if pubB64 == keys[identity] {
			kf["private"] = base64.StdEncoding.EncodeToString(priv)
		}
		b, err := json.Marshal(kf)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, fixtureSlug(identity)+".json"), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// substituteHead resolves the "$head" target to the workspace's HEAD commit.
func substituteHead(r *repo.Repo, in json.RawMessage) (json.RawMessage, error) {
	var m map[string]any
	if err := json.Unmarshal(in, &m); err != nil {
		return nil, err
	}
	if m["target"] == "$head" {
		d, err := r.Git.CommitOf("HEAD")
		if err != nil {
			return nil, err
		}
		m["target"] = d.Value
	}
	return json.Marshal(m)
}
