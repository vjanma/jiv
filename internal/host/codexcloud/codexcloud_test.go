// Contract tests for the codex-cloud adapter (T-61, PR 2 of 3). Written
// before the implementation per Article IX: they define the adapter's
// behavior against the PR 1 vendor double — per-source tree localization
// with digest re-verification, allowlist-only event projection, honest
// degradation on the product path, and the fail-closed error surface.
package codexcloud_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/contracts-provisional/codexfake"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/host"
)

// newRepo builds a throwaway git repository with one commit, the way the
// verb tests do: real git subprocesses, no library fakes.
func newRepo(t *testing.T) *gitstore.Repo {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitCmd := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
			"GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitCmd("init", "-q", "-b", "main")
	// Local identity so the adapter's commit-tree/worktree plumbing works
	// without ambient global git config.
	gitCmd("config", "user.email", "t@example.com")
	gitCmd("config", "user.name", "t")
	gitCmd("commit", "-q", "--allow-empty", "-m", "seed")
	r, err := gitstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// fakeVendor serves the embedded PR 1 fixture corpus and points the
// adapter's endpoint at it.
func fakeVendor(t *testing.T) *codexfake.Server {
	t.Helper()
	fs, err := codexfake.LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded: %v", err)
	}
	s, err := codexfake.New(fs...)
	if err != nil {
		t.Fatalf("codexfake.New: %v", err)
	}
	t.Cleanup(s.Close)
	t.Setenv("JIV_CODEX_ENDPOINT", s.URL())
	return s
}

// fixtureByName returns one embedded fixture by its file name.
func fixtureByName(t *testing.T, name string) *codexfake.Fixture {
	t.Helper()
	fs, err := codexfake.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("fixture %s missing", name)
	return nil
}

func mustAdapter(t *testing.T) host.Adapter {
	t.Helper()
	a, err := host.Get("codex-cloud")
	if err != nil {
		t.Fatalf("host.Get(codex-cloud): %v", err)
	}
	return a
}

// AC-1: the adapter is registered by init() and resolves by kind.
func TestRegistered(t *testing.T) {
	a := mustAdapter(t)
	if a.Kind() != "codex-cloud" {
		t.Fatalf("Kind() = %q", a.Kind())
	}
	// An unknown kind still fails with the named error and the later-tasks hint.
	_, err := host.Get("chatgpt")
	if !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("host.Get(chatgpt): %v", err)
	}
}

// AC-2 substrate: Attach resolves the task per source, localizes the base
// tree into the repository's own object store, and materializes a worktree
// holding the base content. baseRev is ignored for cloud sources.
func TestAttach_LocalizesBaseTreePerSource(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	ctx := context.Background()

	cases := []struct {
		fixture, locator, probeFile, probeWant string
	}{
		{"agents-api-session.json", "codex://agents-api/acme/widget-repo/session_7fA2", "src/parser/reader.py", "def read(path):"},
		{"sdk-run.json", "codex://sdk/acme/widget-repo/run_9dK3", "src/handler.py", "def handle(event):"},
		{"github-pr.json", "codex://github/acme/widget-repo/128", ".jiv/checks/ci.sh", "pytest"},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			repo := newRepo(t)
			h, err := a.Attach(ctx, repo, c.locator, "refs/heads/does-not-matter-for-cloud-sources")
			if err != nil {
				t.Fatalf("Attach: %v", err)
			}
			fs, err := codexfake.LoadEmbedded()
			if err != nil {
				t.Fatal(err)
			}
			var fx *codexfake.Fixture
			for _, f := range fs {
				if f.Name == c.fixture {
					fx = f
				}
			}
			if fx == nil {
				t.Fatalf("fixture %s missing", c.fixture)
			}
			base, err := fx.ReportedBaseDigest()
			if err != nil {
				t.Fatal(err)
			}
			if h.Base != base {
				t.Fatalf("Handle.Base = %s, want reported base %s", h.Base, base)
			}
			if h.Worktree() == nil {
				t.Fatal("Attach left no worktree; stamping needs one")
			}
			b, err := os.ReadFile(filepath.Join(h.Worktree().Dir, c.probeFile))
			if err != nil {
				t.Fatalf("base worktree lacks %s: %v", c.probeFile, err)
			}
			if !strings.Contains(string(b), c.probeWant) {
				t.Fatalf("base worktree %s = %q, want it to contain %q", c.probeFile, b, c.probeWant)
			}
			// The localized objects live in the repository's own content
			// store (Article II) — the base tree must resolve there.
			if !repo.ObjectExists(base.Value) {
				t.Fatal("base tree was not localized into the repository's object store")
			}
		})
	}
}

// Fail closed on every malformed boundary (Article VII).
func TestAttach_FailsClosed(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	ctx := context.Background()
	repo := newRepo(t)

	cases := []struct {
		name, locator string
	}{
		{"unknown scheme", "codex://chatgpt/acme/widget-repo/x1"},
		{"malformed locator", "codex://sdk/only-two-segments"},
		{"not a codex locator", "https://example.com/acme/widget-repo/x1"},
		{"unknown task", "codex://sdk/acme/widget-repo/run_MISSING"},
		{"unknown session", "codex://agents-api/acme/widget-repo/session_MISSING"},
		{"unknown PR", "codex://github/acme/widget-repo/999"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := a.Attach(ctx, repo, c.locator, "refs/heads/main")
			if !errs.Is(err, "E_HOST_UNREACHABLE") {
				t.Fatalf("Attach(%s): %v, want E_HOST_UNREACHABLE", c.locator, err)
			}
		})
	}

	// No endpoint configured — unreachable, with the remediation named.
	t.Setenv("JIV_CODEX_ENDPOINT", "")
	if _, err := a.Attach(ctx, repo, "codex://sdk/acme/widget-repo/run_9dK3", ""); err == nil || !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("Attach with no endpoint: %v", err)
	} else if !strings.Contains(err.Error(), "JIV_CODEX_ENDPOINT") {
		t.Fatalf("unconfigured-endpoint error should name the env var: %v", err)
	}

	// Endpoint that refuses connections.
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	t.Setenv("JIV_CODEX_ENDPOINT", url)
	if _, err := a.Attach(ctx, repo, "codex://sdk/acme/widget-repo/run_9dK3", ""); !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("Attach against dead endpoint: %v", err)
	}
}

// AC-3: fetched objects must hash back to the TaskSource's reported digest;
// a tampered tree dies as E_TREE_MISMATCH before anything can reach a claim.
func TestSnapshot_TamperedCandidateFailsClosed(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	ctx := context.Background()
	repo := newRepo(t)

	h, err := a.Attach(ctx, repo, "codex://github/acme/widget-repo/129", "")
	if err != nil {
		t.Fatalf("Attach: %v (the tampered fixture's base side is honest)", err)
	}
	_, err = a.Snapshot(h)
	if !errs.Is(err, "E_TREE_MISMATCH") {
		t.Fatalf("Snapshot on tampered tree: %v, want E_TREE_MISMATCH", err)
	}
	// Nothing reached a claim: the adapter writes no refs of its own.
	out, err := repo.Git("for-each-ref", "refs/jiv/claims/")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("tampered tree left claim refs behind: %s", out)
	}
}

// Snapshot localizes the candidate tree with digest re-verification and is
// idempotent (re-attach on an ephemeral workspace re-fetches, it does not
// assume local state survived).
func TestSnapshot_VerifiesAndIsIdempotent(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	ctx := context.Background()
	repo := newRepo(t)

	fs, err := codexfake.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	var fx *codexfake.Fixture
	for _, f := range fs {
		if f.Name == "agents-api-session.json" {
			fx = f
		}
	}

	h, err := a.Attach(ctx, repo, fx.Locator, "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	cand, err := fx.ReportedCandidateDigest()
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.Snapshot(h)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got != cand {
		t.Fatalf("Snapshot = %s, want reported candidate %s", got, cand)
	}
	if !repo.ObjectExists(cand.Value) {
		t.Fatal("candidate tree was not localized into the object store")
	}
	// Re-snapshot (the claim verb re-attaches) returns the same digest.
	got2, err := a.Snapshot(h)
	if err != nil || got2 != cand {
		t.Fatalf("second Snapshot = %s, %v", got2, err)
	}
}

// A digest the vendor reports but whose objects it no longer serves is
// E_TREE_EXPIRED — fetch-on-demand hit an expired tree.
func TestSnapshot_ExpiredTree(t *testing.T) {
	// Inline double: metadata reports digests, the object service has none.
	metadata := []byte(`{"id":"session_X","object":"agents.session","status":"complete",
		"output":{"final_message":"m","tree":{
			"base":"git-tree-sha1:1111111111111111111111111111111111111111",
			"candidate":"git-tree-sha1:2222222222222222222222222222222222222222"}}}`)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /agents-api/v1/sessions/session_X", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(metadata)
	})
	mux.HandleFunc("GET /agents-api/v1/sessions/session_X/trees", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"base":"git-tree-sha1:1111111111111111111111111111111111111111","candidate":"git-tree-sha1:2222222222222222222222222222222222222222"}`))
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	t.Setenv("JIV_CODEX_ENDPOINT", s.URL)

	a := mustAdapter(t)
	repo := newRepo(t)
	h, err := a.Attach(context.Background(), repo, "codex://agents-api/acme/widget-repo/session_X", "")
	if !errs.Is(err, "E_TREE_EXPIRED") {
		t.Fatalf("Attach with expired base tree: %v, want E_TREE_EXPIRED", err)
	}
	_ = h
}

// The recorded vendor objects are sha1; a sha256 repository cannot localize
// them and the adapter says so instead of mixing object formats.
func TestAttach_Sha256RepositoryRefused(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	dir := filepath.Join(t.TempDir(), "repo256")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init", "-q", "--object-format=sha256", "-b", "main")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git lacks --object-format=sha256: %v\n%s", err, out)
	}
	repo, err := gitstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Attach(context.Background(), repo, "codex://sdk/acme/widget-repo/run_9dK3", "")
	if !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("Attach on sha256 repository: %v, want E_HOST_UNREACHABLE", err)
	}
}

// AC-4: vendor events project onto the allowlisted host.Event shape only —
// argv, stdout-like payloads and reasoning are dropped at the boundary and
// never persisted.
func TestEvents_ProjectsOntoAllowlist(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	repo := newRepo(t)
	ctx := context.Background()

	h, err := a.Attach(ctx, repo, "codex://sdk/acme/widget-repo/run_8fE1", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	events, err := a.Events(h)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("Events returned %d events, want 3", len(events))
	}
	b, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	projected := string(b)
	for _, banned := range []string{"argv", "stdout_tail", "reasoning"} {
		if strings.Contains(projected, banned) {
			t.Fatalf("projected events carry non-allowlisted field %q: %s", banned, projected)
		}
	}
	first := events[0]
	if first.Seq != 1 || first.Tool != "shell" || first.Action != "exec" || first.At == "" {
		t.Fatalf("event 0 lost allowlisted identity: %+v", first)
	}
	if first.Exit == nil {
		t.Fatal("event 0 lost its exit state")
	}
	// The write event keeps its link, allowlist-shaped.
	var write *host.Event
	for i := range events {
		if events[i].Action == "write" {
			write = &events[i]
		}
	}
	if write == nil || len(write.Links) != 1 || write.Links[0].Kind != "blob" || write.Links[0].Digest.Value == "" {
		t.Fatalf("write event lost its allowlisted link: %+v", write)
	}
}

// AC-7 substrate: the product path supplies no event stream — absent means
// nil, nil (coverage degrades to tree-only, FR-204), never an error.
func TestEvents_ProductPathDegrades(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	repo := newRepo(t)

	h, err := a.Attach(context.Background(), repo, "codex://github/acme/widget-repo/128", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	events, err := a.Events(h)
	if err != nil {
		t.Fatalf("Events on the product path: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("product path returned %d events; the PR projection supplies none", len(events))
	}
}

// A vendor stream that violates the allowlist shape (missing identity
// fields) is an error, never a best-effort projection. The trees come from
// the real sdk fixture's object store — this test is about the events
// boundary, not about tree fabrication.
func TestEvents_MalformedStreamFailsClosed(t *testing.T) {
	fx := fixtureByName(t, "sdk-run.json")
	objs, err := fx.Objects()
	if err != nil {
		t.Fatal(err)
	}
	base, err := fx.ReportedBaseDigest()
	if err != nil {
		t.Fatal(err)
	}
	cand, err := fx.ReportedCandidateDigest()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sdk/v1/runs/run_BAD", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"run_BAD","object":"codex.run","status":"complete",` +
			`"final_message":"m","base_tree":"` + base.String() + `","candidate_tree":"` + cand.String() + `"}`))
	})
	mux.HandleFunc("GET /sdk/v1/runs/run_BAD/events", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"seq":1,"at":"2026-09-24T10:00:06Z","action":"exec","exit":{"code":0}}` + "\n"))
	})
	mux.HandleFunc("GET /sdk/v1/runs/run_BAD/trees", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"base":"` + base.String() + `","candidate":"` + cand.String() + `"}`))
	})
	mux.HandleFunc("GET /objects/", func(w http.ResponseWriter, r *http.Request) {
		oid := strings.TrimPrefix(r.URL.Path, "/objects/")
		if b, ok := objs[oid]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	t.Setenv("JIV_CODEX_ENDPOINT", s.URL)

	a := mustAdapter(t)
	repo := newRepo(t)
	h, err := a.Attach(context.Background(), repo, "codex://sdk/acme/widget-repo/run_BAD", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if _, err := a.Events(h); err == nil {
		t.Fatal("Events accepted a stream missing tool identity; fail closed")
	}
}

// AC-5: the adapter exposes the task's final assistant message through the
// RationaleExtractor capability — the first host that can supply C-4's
// second, labelled rationale source.
func TestRationaleExtractor_Capability(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	repo := newRepo(t)
	ctx := context.Background()

	re, ok := a.(host.RationaleExtractor)
	if !ok {
		t.Fatal("codex-cloud does not implement host.RationaleExtractor")
	}
	h, err := a.Attach(ctx, repo, "codex://sdk/acme/widget-repo/run_9dK3", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	text, ok := re.RationaleText(h)
	if !ok || !strings.Contains(text, "Handler returns 400") {
		t.Fatalf("RationaleText = (%q, %v), want the run's final message", text, ok)
	}

	// The product path supplies no final message — say so, never compose one.
	hg, err := a.Attach(ctx, repo, "codex://github/acme/widget-repo/128", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if text, ok := re.RationaleText(hg); ok || text != "" {
		t.Fatalf("product path RationaleText = (%q, %v), want none", text, ok)
	}
}

// AC-7: coverage honesty starts at the source. host.ClassifyCoverage
// derives the class from what the adapter actually delivers, so the
// adapter-level contract is about inputs, not declarations: the sdk and
// agents-api surfaces stream allowlisted events (whose links the
// classifier matches against candidate content digests), the GitHub PR
// projection streams nothing, and the adapter never fabricates capture
// gaps.
func TestCoverageInputs_PerSource(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	repo := newRepo(t)
	ctx := context.Background()

	for locator, wantEvents := range map[string]bool{
		"codex://sdk/acme/widget-repo/run_9dK3":            true,
		"codex://agents-api/acme/widget-repo/session_7fA2": true,
		"codex://github/acme/widget-repo/128":              false,
	} {
		h, err := a.Attach(ctx, repo, locator, "")
		if err != nil {
			t.Fatalf("Attach(%s): %v", locator, err)
		}
		events, err := a.Events(h)
		if err != nil {
			t.Fatalf("Events(%s): %v", locator, err)
		}
		if wantEvents && len(events) == 0 {
			t.Fatalf("Events(%s) = empty, want an allowlisted stream", locator)
		}
		if !wantEvents && len(events) != 0 {
			t.Fatalf("Events(%s) = %d events, want none", locator, len(events))
		}
		// No fabricated gaps: a complete stream and a silent product path
		// both report none — silence is the truth, and only the vendor's
		// own seq numbering may record a loss (FR-502, exercised by
		// TestEvents_LostEventsReportRealGaps).
		gaps, err := host.GapsOf(a, h)
		if err != nil {
			t.Fatalf("GapsOf(%s): %v", locator, err)
		}
		if len(gaps) != 0 {
			t.Fatalf("GapsOf(%s) = %v, want none without a seq discontinuity", locator, gaps)
		}
	}
}

// expectations is the fixture's declared outcomes (fixtures/codex/README.md):
// what the adapter and the coverage classifier must derive from the stream.
type expectations struct {
	Coverage   string            `json:"coverage"`
	Gaps       [][2]string       `json:"gaps"`
	Covered    []string          `json:"covered_paths"`
	Uncovered  []string          `json:"uncovered_paths"`
	Authorship map[string]string `json:"authorship"`
}

func expectOf(t *testing.T, fx *codexfake.Fixture) expectations {
	t.Helper()
	raw, err := json.Marshal(fx.Provenance["expectations"])
	if err != nil {
		t.Fatal(err)
	}
	var e expectations
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// changedFiles derives the changed paths and per-path candidate content
// digests from the fixture's own manifests — never from the implementation.
func changedFiles(t *testing.T, fx *codexfake.Fixture) ([]string, map[string]digest.Digest) {
	t.Helper()
	base := map[string]string{}
	for _, f := range fx.Trees.Base.Files {
		base[f.Path] = f.Content
	}
	var paths []string
	digests := map[string]digest.Digest{}
	for _, f := range fx.Trees.Candidate.Files {
		if base[f.Path] == f.Content {
			continue
		}
		paths = append(paths, f.Path)
		digests[f.Path] = digest.SHA256([]byte(f.Content))
	}
	return paths, digests
}

// FR-502 (spec edge case: host adapter loses events mid-attempt), on the
// vendor's own word: the recorded stream's seq numbering skips the lost
// window, so the adapter reports the real interval — last event before the
// jump to the first after it — coverage classifies partial, and the hunks
// edited inside the lost window carry no link, so their authorship is
// unknown (FR-304), never guessed.
func TestEvents_LostEventsReportRealGaps(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	repo := newRepo(t)
	ctx := context.Background()

	fx := fixtureByName(t, "sdk-run-event-gap.json")
	exp := expectOf(t, fx)

	h, err := a.Attach(ctx, repo, fx.Locator, "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	events, err := a.Events(h)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(events) != 3 || events[0].Seq != 1 || events[1].Seq != 2 || events[2].Seq != 5 {
		t.Fatalf("projected events = %+v, want seq 1, 2, 5 with the loss between 2 and 5", events)
	}
	gaps, err := host.GapsOf(a, h)
	if err != nil {
		t.Fatalf("GapsOf: %v", err)
	}
	if len(gaps) != len(exp.Gaps) || gaps[0] != exp.Gaps[0] {
		t.Fatalf("gaps = %v, recording expects %v (the vendor's own interval)", gaps, exp.Gaps)
	}
	changed, digests := changedFiles(t, fx)
	cand, err := fx.ReportedCandidateDigest()
	if err != nil {
		t.Fatal(err)
	}
	if !repo.ObjectExists(cand.Value) {
		t.Fatal("candidate tree not localized; coverage needs the candidate content")
	}
	coverage, covered := host.ClassifyCoverage(events, gaps, changed, digests)
	if coverage != exp.Coverage {
		t.Fatalf("coverage = %q, recording expects %q", coverage, exp.Coverage)
	}
	for _, p := range exp.Covered {
		if !covered[p] {
			t.Fatalf("path %q should be covered by a surviving event link", p)
		}
	}
	for _, p := range exp.Uncovered {
		if covered[p] {
			t.Fatalf("path %q edited inside the lost window should not be covered", p)
		}
	}
	for p, want := range exp.Authorship {
		got := "unknown"
		if covered[p] {
			got = "agent"
		}
		if got != want {
			t.Fatalf("authorship[%q] = %q, recording expects %q", p, got, want)
		}
	}
}

// A stream whose seq cannot order the run — repeated, decreasing, or missing
// its head — is a protocol violation, not a best-effort projection: gaps
// derived from it would be fabricated intervals, and coverage over it would
// lie (Article VII).
func TestEvents_NonMonotonicSeqFailsClosed(t *testing.T) {
	fx := fixtureByName(t, "sdk-run-event-gap.json")
	objs, err := fx.Objects()
	if err != nil {
		t.Fatal(err)
	}
	base, err := fx.ReportedBaseDigest()
	if err != nil {
		t.Fatal(err)
	}
	cand, err := fx.ReportedCandidateDigest()
	if err != nil {
		t.Fatal(err)
	}
	for name, stream := range map[string]string{
		"repeated seq":    `{"seq":1,"at":"2026-09-24T14:00:10Z","tool":"shell","action":"exec","exit":{"code":0}}` + "\n" + `{"seq":2,"at":"2026-09-24T14:01:05Z","tool":"shell","action":"exec","exit":{"code":0}}` + "\n" + `{"seq":2,"at":"2026-09-24T14:06:30Z","tool":"shell","action":"exec","exit":{"code":0}}`,
		"decreasing seq":  `{"seq":1,"at":"2026-09-24T14:00:10Z","tool":"shell","action":"exec","exit":{"code":0}}` + "\n" + `{"seq":3,"at":"2026-09-24T14:01:05Z","tool":"shell","action":"exec","exit":{"code":0}}` + "\n" + `{"seq":2,"at":"2026-09-24T14:06:30Z","tool":"shell","action":"exec","exit":{"code":0}}`,
		"head never sent": `{"seq":5,"at":"2026-09-24T14:06:30Z","tool":"shell","action":"exec","exit":{"code":0}}`,
	} {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /sdk/v1/runs/run_SEQ", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"id":"run_SEQ","object":"codex.run","status":"complete",` +
					`"final_message":"m","base_tree":"` + base.String() + `","candidate_tree":"` + cand.String() + `"}`))
			})
			mux.HandleFunc("GET /sdk/v1/runs/run_SEQ/events", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(stream))
			})
			mux.HandleFunc("GET /sdk/v1/runs/run_SEQ/trees", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"base":"` + base.String() + `","candidate":"` + cand.String() + `"}`))
			})
			mux.HandleFunc("GET /objects/", func(w http.ResponseWriter, r *http.Request) {
				oid := strings.TrimPrefix(r.URL.Path, "/objects/")
				if b, ok := objs[oid]; ok {
					_, _ = w.Write(b)
					return
				}
				http.NotFound(w, r)
			})
			s := httptest.NewServer(mux)
			t.Cleanup(s.Close)
			t.Setenv("JIV_CODEX_ENDPOINT", s.URL)

			a := mustAdapter(t)
			repo := newRepo(t)
			h, err := a.Attach(context.Background(), repo, "codex://sdk/acme/widget-repo/run_SEQ", "")
			if err != nil {
				t.Fatalf("Attach: %v", err)
			}
			if _, err := a.Events(h); !errs.Is(err, "E_HOST_UNREACHABLE") {
				t.Fatalf("Events on a %s stream: %v, want E_HOST_UNREACHABLE", name, err)
			}
		})
	}
}

// Materialize is a stub naming T-53 (only adopt --from-claim uses it, itself
// unimplemented).
func TestMaterialize_Stub(t *testing.T) {
	a := mustAdapter(t)
	repo := newRepo(t)
	_, err := a.Materialize(repo, digestOfTree(t, repo), "somewhere")
	if !errs.Is(err, "E_NOT_IMPLEMENTED") {
		t.Fatalf("Materialize: %v, want E_NOT_IMPLEMENTED", err)
	}
	if !strings.Contains(err.Error(), "T-53") {
		t.Fatalf("Materialize stub should name T-53: %v", err)
	}
}

// Release removes the provisioned worktree and is idempotent.
func TestRelease_RemovesWorktree(t *testing.T) {
	fakeVendor(t)
	a := mustAdapter(t)
	repo := newRepo(t)
	ctx := context.Background()

	h, err := a.Attach(ctx, repo, "codex://sdk/acme/widget-repo/run_9dK3", "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	dir := h.Worktree().Dir
	if err := a.Release(h); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("worktree %s survived Release", dir)
	}
	if err := a.Release(h); err != nil {
		t.Fatalf("second Release: %v", err)
	}
}

func digestOfTree(t *testing.T, repo *gitstore.Repo) digest.Digest {
	t.Helper()
	head, err := repo.TreeOf("HEAD")
	if err != nil {
		t.Fatalf("TreeOf(HEAD): %v", err)
	}
	return head
}
