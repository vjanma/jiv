package repo

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
)

// run executes git in dir with a fixed identity and no global/system
// config, mirroring the helper in the gitstore tests.
func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// isolate neutralizes the ambient state Init, Open and defaultPrincipal
// read: the principal/token/clock env vars and git's global/system config.
// The empty strings read as unset (every reader guards on != "").
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("JIV_PRINCIPAL", "")
	t.Setenv("JIV_TOKEN", "")
	t.Setenv("JIV_NOW", "")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// newGitRepo creates a disposable git repository with one commit and
// returns its root.
func newGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

// createdSet extracts Init's created report as a set, failing on a
// non-string list or duplicate entries.
func createdSet(t *testing.T, out map[string]any) map[string]bool {
	t.Helper()
	raw, ok := out["created"].([]string)
	if !ok {
		t.Fatalf("out[created] is %T, want []string", out["created"])
	}
	set := make(map[string]bool, len(raw))
	for _, c := range raw {
		if set[c] {
			t.Errorf("created list repeats %s", c)
		}
		set[c] = true
	}
	return set
}

// readFile reads a file under the test's control, failing on error.
func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestInitSeedsJivDir(t *testing.T) {
	isolate(t)
	dir := newGitRepo(t)

	r, out, err := Init(dir, InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Every bootstrap artifact is reported as created exactly once.
	want := map[string]bool{
		".jiv":                  true,
		".jiv/keys":             true,
		".jiv/checks":           true,
		".jiv/evidence":         true,
		".jiv/config.json":      true,
		".jiv/.gitignore":       true,
		".jiv/checks/README.md": true,
		".jiv/principals.json":  true,
		".jiv/agents.json":      true,
		".jiv/ledger.db":        true,
	}
	if got := createdSet(t, out); !maps.Equal(got, want) {
		t.Errorf("Init created %v, want %v", got, want)
	}

	// The ignore file keeps volatile state out of the repository's history.
	if got := string(readFile(t, filepath.Join(r.JivDir, ".gitignore"))); got != "keys/\nledger.db*\nevidence/\ncapture/\n" {
		t.Errorf(".jiv/.gitignore = %q", got)
	}

	// agents.json seeds an empty agent registry.
	var agents struct {
		Version int   `json:"version"`
		Agents  []any `json:"agents"`
	}
	if err := json.Unmarshal(readFile(t, filepath.Join(r.JivDir, "agents.json")), &agents); err != nil {
		t.Fatalf("agents.json does not parse: %v", err)
	}
	if agents.Version != 1 || len(agents.Agents) != 0 {
		t.Errorf("agents.json seed = %+v", agents)
	}

	// principals.json seeds the local principal as delegable over every
	// verb — the single-user posture a deployment narrows by hand.
	var registry struct {
		Version    int `json:"version"`
		Principals map[string]struct {
			Delegable []map[string]any `json:"delegable"`
		} `json:"principals"`
	}
	if err := json.Unmarshal(readFile(t, filepath.Join(r.JivDir, "principals.json")), &registry); err != nil {
		t.Fatalf("principals.json does not parse: %v", err)
	}
	if registry.Version != 1 {
		t.Errorf("principals.json version = %d, want 1", registry.Version)
	}
	entry, ok := registry.Principals[r.Principal()]
	if !ok {
		t.Fatalf("principals.json has no entry for %q", r.Principal())
	}
	if len(entry.Delegable) != 8 {
		t.Errorf("principals.json delegable = %d entries, want 8", len(entry.Delegable))
	}
	covered := map[string]bool{}
	for _, d := range entry.Delegable {
		verb, _ := d["verb"].(string)
		path, _ := d["path"].(string)
		if path != "**" {
			t.Errorf("delegable entry %v does not cover path **", d)
		}
		covered[verb] = true
	}
	for _, verb := range []string{"intend", "adopt", "claim", "verify", "compare", "admit", "revoke", "why"} {
		if !covered[verb] {
			t.Errorf("principals.json seed is missing verb %q", verb)
		}
	}

	// The durable ref defaults to the checked-out branch; the conformance
	// marker is opt-in and absent by default.
	if r.DurableRef() != "refs/heads/main" {
		t.Errorf("DurableRef = %q, want refs/heads/main", r.DurableRef())
	}
	if r.ConformanceMarked() {
		t.Error("ConformanceMarked = true without the Conformance option")
	}
}

func TestInitIdempotent(t *testing.T) {
	isolate(t)
	dir := newGitRepo(t)

	r1, _, err := Init(dir, InitOptions{Principal: "user:alice@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r1.Close(); err != nil {
		t.Fatal(err)
	}
	principalsBefore := string(readFile(t, filepath.Join(dir, ".jiv", "principals.json")))
	agentsBefore := string(readFile(t, filepath.Join(dir, ".jiv", "agents.json")))

	// A second Init (bare, as a rerun would be) creates and re-seeds
	// nothing and preserves the first run's config.
	r2, out2, err := Init(dir, InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()

	if created := createdSet(t, out2); len(created) != 0 {
		t.Errorf("second Init re-created %v", created)
	}
	if r2.Config != r1.Config {
		t.Errorf("second Init changed the config: %+v -> %+v", r1.Config, r2.Config)
	}
	if r2.Principal() != "user:alice@example.com" {
		t.Errorf("second Init changed the principal to %q", r2.Principal())
	}
	if got := string(readFile(t, filepath.Join(dir, ".jiv", "principals.json"))); got != principalsBefore {
		t.Error("second Init re-seeded principals.json")
	}
	if got := string(readFile(t, filepath.Join(dir, ".jiv", "agents.json"))); got != agentsBefore {
		t.Error("second Init re-seeded agents.json")
	}
}

func TestInitConformanceMarker(t *testing.T) {
	isolate(t)
	dir := newGitRepo(t)

	r, out, err := Init(dir, InitOptions{Conformance: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	if !r.ConformanceMarked() {
		t.Error("ConformanceMarked = false after Init with Conformance: true")
	}
	if got, ok := out["conformance"]; !ok || got != ".jiv/conformance" {
		t.Errorf("out[conformance] = %v (present: %v), want .jiv/conformance", got, ok)
	}
	if created := createdSet(t, out); !created[".jiv/conformance"] {
		t.Error("Init with Conformance: true did not report creating .jiv/conformance")
	}

	// Re-running the conformance init does not re-create the marker.
	_, out2, err := Init(dir, InitOptions{Conformance: true})
	if err != nil {
		t.Fatal(err)
	}
	if created := createdSet(t, out2); len(created) != 0 {
		t.Errorf("second conformance Init re-created %v", created)
	}

	// The marker is opt-in.
	r3, _, err := Init(newGitRepo(t), InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r3.Close()
	if r3.ConformanceMarked() {
		t.Error("ConformanceMarked = true without the Conformance option")
	}
}

func TestInitConfigRoundTrip(t *testing.T) {
	isolate(t)
	dir := newGitRepo(t)

	r1, out, err := Init(dir, InitOptions{Principal: "user:alice@example.com", DurableRef: "refs/heads/main"})
	if err != nil {
		t.Fatal(err)
	}
	defer r1.Close()

	if r1.Config.Principal != "user:alice@example.com" || r1.Config.DurableRef != "refs/heads/main" {
		t.Fatalf("Init did not apply its options: %+v", r1.Config)
	}
	if _, err := time.Parse(time.RFC3339, r1.Config.Created); err != nil {
		t.Errorf("Config.Created = %q is not RFC 3339: %v", r1.Config.Created, err)
	}
	if out["principal"] != r1.Config.Principal || out["durable_ref"] != r1.Config.DurableRef {
		t.Errorf("Init report = principal %v / durable_ref %v, want %s / %s",
			out["principal"], out["durable_ref"], r1.Config.Principal, r1.Config.DurableRef)
	}

	// The file on disk parses to exactly the Config the repo reports.
	var onDisk Config
	if err := json.Unmarshal(readFile(t, filepath.Join(r1.JivDir, "config.json")), &onDisk); err != nil {
		t.Fatalf("config.json does not parse: %v", err)
	}
	if onDisk != r1.Config {
		t.Errorf("config.json on disk = %+v, want %+v", onDisk, r1.Config)
	}

	// A fresh open reads the same values back and resolves the durable ref.
	r2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	if r2.Config != r1.Config {
		t.Errorf("Open config = %+v, want %+v", r2.Config, r1.Config)
	}
	if _, ok, err := r2.DurableTree(context.Background()); err != nil || !ok {
		t.Errorf("DurableTree(%s) = ok %v, err %v, want the durable ref to resolve", r1.DurableRef(), ok, err)
	}
}

func TestDefaultPrincipal(t *testing.T) {
	isolate(t)

	t.Run("JIV_PRINCIPAL env wins over git config", func(t *testing.T) {
		dir := newGitRepo(t)
		run(t, dir, "config", "user.email", "dev@example.com")
		t.Setenv("JIV_PRINCIPAL", "user:env-principal")
		g, err := gitstore.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := defaultPrincipal(g); got != "user:env-principal" {
			t.Errorf("defaultPrincipal = %q, want user:env-principal", got)
		}
	})

	t.Run("git user.email", func(t *testing.T) {
		dir := newGitRepo(t)
		run(t, dir, "config", "user.email", "dev@example.com")
		g, err := gitstore.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := defaultPrincipal(g); got != "user:dev@example.com" {
			t.Errorf("defaultPrincipal = %q, want user:dev@example.com", got)
		}
	})

	t.Run("OS user", func(t *testing.T) {
		dir := newGitRepo(t)
		g, err := gitstore.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		u, err := user.Current()
		if err != nil || u.Username == "" {
			t.Skipf("cannot resolve the OS user to compute the expectation: %v", err)
		}
		want := "user:" + u.Username + "@local"
		if got := defaultPrincipal(g); got != want {
			t.Errorf("defaultPrincipal = %q, want %q", got, want)
		}
	})

	// The terminal "user:unknown@local" fallback needs user.Current() to
	// fail or return an empty name, which cannot be forced portably from
	// here; the OS-user branch pins everything up to it.
}

func TestOpenUninitialized(t *testing.T) {
	isolate(t)
	dir := newGitRepo(t)
	_, err := Open(dir)
	if err == nil {
		t.Fatal("Open succeeded on a repository with no .jiv")
	}
	if !errs.Is(err, "E_NOT_INITIALIZED") {
		t.Errorf("Open error = %v, want code E_NOT_INITIALIZED", err)
	}
}
