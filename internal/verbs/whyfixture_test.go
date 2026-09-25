package verbs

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
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"jiv.dev/jiv/conformance"
	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/repo"
)

// verbChecker judges the whole conformance corpus: verb-level fixtures
// (type "verb") through the action registry, ledger-envelope fixtures by
// delegation to the graph checker.
type verbChecker struct{}

// verbWorktree is one harness-side workspace: a locator (resolved relative
// to the repo root, as the git-worktree adapter resolves it) and the files
// the harness writes into it before the verb runs.
type verbWorktree struct {
	Locator string            `json:"locator"`
	Files   map[string]string `json:"files"`
}

// Run implements conformance.Checker.
func (verbChecker) Run(f *conformance.Fixture) conformance.Result {
	if f.Type == conformance.TypeVerb {
		return runVerbFixture(f)
	}
	return graph.FixtureChecker{}.Run(f)
}

// runVerbFixture scaffolds a real repository — git durable line, fixture
// keys, seeded ledger prefix — and invokes the fixture's verb through the
// action registry, then judges the answer's shape against the fixture's
// verb-level assertions.
func runVerbFixture(f *conformance.Fixture) conformance.Result {
	setup := func(format string, args ...any) conformance.Result {
		return conformance.Result{Code: "E_LEDGER_SETUP", Err: fmt.Errorf(format, args...)}
	}
	var input struct {
		Verb   string          `json:"verb"`
		Caller string          `json:"caller"`
		In     json.RawMessage `json:"in"`
		// Policy is optional policy-v0 YAML: written to .jiv/policy.yaml and
		// signed with the fixture's declared keys (the harness installs the
		// private halves it can derive) before the verb runs.
		Policy string `json:"policy,omitempty"`
		// Worktrees are harness-side git-worktree workspaces: created
		// detached at HEAD relative to the repo root (the adapter's own
		// resolution), then written with the declared files. Claim-level
		// fixtures need a mutated workspace — Attach only creates a clean
		// worktree when the locator is missing, and a clean workspace is an
		// E_EMPTY_CLAIM, never a lease or coverage verdict.
		Worktrees []verbWorktree `json:"worktrees,omitempty"`
		// GitInit creates standalone git repositories (not worktrees of the
		// workspace repo) at the given repo-root-relative paths, for the
		// adapter's shared-object-store refusal.
		GitInit []string `json:"gitInit,omitempty"`
	}
	if err := json.Unmarshal(f.Invocation, &input); err != nil {
		return setup("invocation: %v", err)
	}
	root, err := os.MkdirTemp("", "jivverb-")
	if err != nil {
		return setup("%v", err)
	}
	defer os.RemoveAll(root)
	// The repo lives one level below the sandbox root: adapter locators are
	// repo-relative ("../wt-a" is a sibling worktree), and a temp dir's
	// siblings are shared /tmp — a second fixture's worktree would collide
	// with the first's leftovers. Inside the sandbox, worktrees are private.
	dir := filepath.Join(root, "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return setup("%v", err)
	}
	if err := scaffoldGit(dir); err != nil {
		return setup("%v", err)
	}
	// The fixture's now pins the clock (JIV_NOW): expiry and TTL verdicts
	// are judged against the fixture's world, not the wall clock. Fixtures
	// run sequentially (conformance.RunAll), so the process-wide env is safe.
	if f.Now != "" {
		os.Setenv("JIV_NOW", f.Now)
		defer os.Unsetenv("JIV_NOW")
	}
	// Init bootstraps .jiv/ (config, keys dir, ledger) and opens the repo;
	// close it, install the fixture keys, reopen so the keystore serves the
	// generator's deterministic keys and the ledger seeds validate.
	r0, _, err := repo.Init(dir, repo.InitOptions{Principal: input.Caller, DurableRef: "refs/heads/main"})
	if err != nil {
		return setup("init: %v", err)
	}
	if err := r0.Close(); err != nil {
		return setup("close after init: %v", err)
	}
	if err := installFixtureKeys(filepath.Join(dir, ".jiv", "keys"), f.Keys); err != nil {
		return setup("key install: %v", err)
	}
	r, err := repo.Open(dir)
	if err != nil {
		return setup("open: %v", err)
	}
	defer r.Close()
	// Optional signed policy: the fixture declares the signer's key, so the
	// keystore (private halves installed above) signs it as its signed_by
	// identity — the same flow `jiv init --sign-policy` uses.
	if input.Policy != "" {
		path := filepath.Join(dir, ".jiv", "policy.yaml")
		if err := os.WriteFile(path, []byte(input.Policy), 0o600); err != nil {
			return setup("policy write: %v", err)
		}
		if _, err := policy.SignFile(dir, r.Keys); err != nil {
			return setup("policy sign: %v", err)
		}
	}
	// Standalone repositories for the adapter's shared-object-store refusal.
	for _, name := range input.GitInit {
		if err := runGit(dir, "init", "-q", name); err != nil {
			return setup("git init %s: %v", name, err)
		}
	}
	// Worktree workspaces: created detached at HEAD (the scaffolded tree the
	// seeded attempts bake in), then mutated with the declared files —
	// uncommitted, so the attempt's base tree still matches the durable
	// line and the claim's changed paths are the mutation.
	for _, wt := range input.Worktrees {
		abs := filepath.Join(dir, wt.Locator)
		if err := runGit(dir, "worktree", "add", "--detach", abs, "HEAD"); err != nil {
			return setup("worktree %s: %v", wt.Locator, err)
		}
		for rel, body := range wt.Files {
			path := filepath.Join(abs, rel)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return setup("worktree %s: %v", wt.Locator, err)
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				return setup("worktree %s: %v", wt.Locator, err)
			}
		}
	}
	// The fixture declares the durable line's tree; the scaffolded repo's
	// real tree is scaffolding noise. Reopen the graph over the same ledger
	// with the fixture's durable tree so freshness matches the fixture's
	// world — while reachability still runs against the real git line.
	if f.DurableTree != nil {
		dt := digest.Digest{Kind: f.DurableTree.Kind, Value: f.DurableTree.Value}
		g, err := graph.Open(r.Ledger, graph.Options{Keys: r.Keys, Now: r.Now, DurableTree: func(context.Context) (digest.Digest, bool, error) { return dt, true, nil }})
		if err != nil {
			return setup("graph reopen: %v", err)
		}
		r.Graph = g
	}
	for i, env := range f.Ledger {
		if _, err := r.Graph.Append(context.Background(), env); err != nil {
			return setup("prior node rejected, ledger[%d]: %v", i, err)
		}
	}
	verbIn, err := substituteHead(r, input.In)
	if err != nil {
		return setup("resolve target: %v", err)
	}
	out, err := Registry().Invoke(&action.Call{Ctx: context.Background(), Env: &Env{Repo: r}}, input.Verb, verbIn)
	if err != nil {
		return conformance.Result{Code: errs.Code(err), Err: err}
	}
	return judgeVerb(f, out)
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

// installFixtureKeys installs the generator's deterministic Ed25519 keys as
// keystore files: the private half derives from the same seed the driver
// uses (sha256 of "jiv-fixture-key:<identity>"), so the caller signs with
// the key the ledger's trust set expects. A declared public half that does
// not match the derivation installs as a public-only trust anchor.
func installFixtureKeys(dir string, keys map[string]string) error {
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

// judgeVerb enforces the fixture's verb-level assertions against the raw
// JSON output; any mismatch is an E_ASSERTION the Judge reports as a fail
// with the reason.
func judgeVerb(f *conformance.Fixture, out []byte) conformance.Result {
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
		// Deep compare, not ==: field wants can be maps (a tree digest's
		// {kind, value}) and == on interfaces holding maps panics.
		if !reflect.DeepEqual(got, want) {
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

// TestConformanceFixtures runs the whole corpus through the verb checker:
// verb-level fixtures against the action registry, ledger-envelope fixtures
// against the graph.
func TestConformanceFixtures(t *testing.T) {
	conformance.RunAll(t, verbChecker{})
}
