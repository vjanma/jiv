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
	"regexp"
	"sort"
	"strings"
	"testing"

	"jiv.dev/jiv/conformance"
	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/repo"
)

// verbChecker judges the whole conformance corpus: verb-level fixtures
// (type "verb") through the action registry, ledger-envelope fixtures by
// delegation to the graph checker.
type verbChecker struct{}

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
		// Budget optionally pins the caller's token budget (FR-803); 0 means
		// unlimited, matching the CLI's default.
		Budget int             `json:"budget,omitempty"`
		In     json.RawMessage `json:"in"`
	}
	if err := json.Unmarshal(f.Invocation, &input); err != nil {
		return setup("invocation: %v", err)
	}
	dir, err := os.MkdirTemp("", "jivverb-")
	if err != nil {
		return setup("%v", err)
	}
	defer os.RemoveAll(dir)
	if err := scaffoldGit(dir); err != nil {
		return setup("%v", err)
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
	// A fixture that declares a real file set materializes those exact bytes
	// and writes them as the scaffold commit's tree, so compare's live tree
	// diff runs against the same content-addressed tree the generator baked
	// into the fixture (AC-7 equality, re-checked here).
	if len(f.FileSet) > 0 {
		if err := materializeFiles(r.Root, f.FileSet); err != nil {
			return setup("materialize file set: %v", err)
		}
	}
	verbIn, err := substituteHead(r, input.In)
	if err != nil {
		return setup("resolve target: %v", err)
	}
	out, err := Registry().Invoke(&action.Call{Ctx: context.Background(), Env: &Env{Repo: r}, Budget: input.Budget}, input.Verb, verbIn)
	if err != nil {
		return judgeError(f, err)
	}
	return judgeVerb(f, out)
}

// materializeFiles writes the fixture's declared file set into the workspace
// and rewrites HEAD's tree to it, so the repo's actual tree equals the digest
// the generator baked into the fixture. It leaves git history (one amended
// commit) and the durable ref pointing at that tree.
func materializeFiles(dir string, files map[string]string) error {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(files[name]), 0o644); err != nil {
			return err
		}
		if err := runGit(dir, "add", name); err != nil {
			return err
		}
	}
	return runGit(dir, "commit", "-q", "--amend", "-m", "fixture tree")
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

// judgeError judges a rejected invocation: the teaching-error object is part
// of the verb contract (FR-802), so a fixture's contains/fields assertions
// apply to the serialized error — a stub's why/example text, naming the task
// that will implement the verb, is itself normative. Assertions that make no
// sense on an error (record, redacted, chain, audit) belong on fixtures that
// expect accept; the Judge's code check already covers the verdict.
func judgeError(f *conformance.Fixture, err error) conformance.Result {
	raw := errs.Wrap(err, "E_INTERNAL", "unexpected failure", "").JSON()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return conformance.Result{Code: "E_ASSERTION", Err: fmt.Errorf("error object is not JSON: %s", raw)}
	}
	if r := assertOn(f, raw, m); r.Code != "" {
		return r
	}
	return conformance.Result{Code: errs.Code(err), Err: err}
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
	if f.Expect.ChainMin > 0 {
		chain, _ := m["chain"].([]any)
		if len(chain) < f.Expect.ChainMin {
			return assert("chain has %d nodes, want at least %d", len(chain), f.Expect.ChainMin)
		}
	}
	if r := assertOn(f, out, m); r.Code != "" {
		return r
	}
	if f.Expect.Audit {
		if s, _ := m["audit"].(string); s == "" {
			return assert("expected a recorded audit entry, got %v", m["audit"])
		}
	}
	return res
}

// assertOn judges the contains and fields assertions against a serialized
// answer — the success output or, on the error path, the teaching-error
// object (FR-802). Dotted field paths index maps and arrays
// ("siblings.0.claim").
func assertOn(f *conformance.Fixture, raw []byte, m map[string]any) conformance.Result {
	assert := func(format string, args ...any) conformance.Result {
		return conformance.Result{Code: "E_ASSERTION", Err: fmt.Errorf(format, args...)}
	}
	for _, sub := range f.Expect.Contains {
		if !strings.Contains(string(raw), sub) {
			return assert("output does not contain %q", sub)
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
	return conformance.Result{}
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
