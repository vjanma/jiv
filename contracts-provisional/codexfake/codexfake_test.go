// Contract tests for the codexfake vendor double (T-61, PR 1 of 3). Written
// before the implementation, they define the contract the PR 2 adapter codes
// against: provenance fail-closed loading, git-exact tree digests and objects,
// verbatim metadata and event streams over HTTP, and the tampered-tree
// mismatch the E_TREE_MISMATCH path is verified with.
package codexfake_test

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"jiv.dev/jiv/contracts-provisional/codexfake"
	"jiv.dev/jiv/internal/digest"
)

// expectedFixtures pins the corpus: six files, one per story.
var expectedFixtures = map[string]string{
	"agents-api-session.json":            codexfake.SurfaceAgentsAPI,
	"sdk-run.json":                       codexfake.SurfaceSDK,
	"github-pr.json":                     codexfake.SurfaceGitHub,
	"github-pr-tampered-tree.json":       codexfake.SurfaceGitHub,
	"sdk-run-nonallowlisted-fields.json": codexfake.SurfaceSDK,
	"sdk-run-event-gap.json":             codexfake.SurfaceSDK,
}

// Article XII allowlist, restated here so a fixture that sneaks a new field
// into a clean fixture fails this contract instead of reaching the adapter.
var allowlistedEventKeys = map[string]bool{
	"seq": true, "at": true, "tool": true, "tool_version": true,
	"action": true, "exit": true, "links": true,
}

var allowlistedLinkKeys = map[string]bool{"kind": true, "digest": true}

func loadAll(t *testing.T) []*codexfake.Fixture {
	t.Helper()
	fs, err := codexfake.LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded: %v", err)
	}
	byName := map[string]bool{}
	for _, f := range fs {
		byName[f.Name] = true
	}
	if len(fs) != len(expectedFixtures) {
		names := []string{}
		for n := range byName {
			names = append(names, n)
		}
		sort.Strings(names)
		t.Fatalf("embedded corpus has %d fixtures, want %d: %v", len(fs), len(expectedFixtures), names)
	}
	for name := range expectedFixtures {
		if !byName[name] {
			t.Errorf("missing fixture %s", name)
		}
	}
	return fs
}

func TestLoadEmbedded_ProvenanceFailClosed(t *testing.T) {
	fs := loadAll(t)
	for _, f := range fs {
		if f.Source != codexfake.ProvenanceSynthetic {
			t.Errorf("%s: source = %q, want %q", f.Name, f.Source, codexfake.ProvenanceSynthetic)
		}
		if want, ok := expectedFixtures[f.Name]; !ok || f.Surface != want {
			t.Errorf("%s: surface = %q, want %q", f.Name, f.Surface, want)
		}
		if f.Provenance == nil {
			t.Errorf("%s: provenance block missing", f.Name)
		}
		var meta map[string]any
		if err := json.Unmarshal(f.Metadata, &meta); err != nil {
			t.Errorf("%s: metadata is not a JSON object: %v", f.Name, err)
		}
	}
}

// TestFixtureLocationsAreConsistent pins the locator grammar
// codex://<surface>/<owner>/<name>/<task> and the vendor URL mapping.
func TestFixtureLocationsAreConsistent(t *testing.T) {
	fs := loadAll(t)
	for _, f := range fs {
		wantPath := ""
		switch f.Surface {
		case codexfake.SurfaceAgentsAPI:
			wantPath = "/agents-api/v1/sessions/" + f.TaskID()
		case codexfake.SurfaceSDK:
			wantPath = "/sdk/v1/runs/" + f.TaskID()
		case codexfake.SurfaceGitHub:
			wantPath = "/github/repos/" + f.RepoSlug() + "/pulls/" + f.TaskID()
		}
		if got := f.MetadataPath(); got != wantPath {
			t.Errorf("%s: metadata path = %q, want %q", f.Name, got, wantPath)
		}

		evPath, hasEvents := f.EventsPath()
		if f.Surface == codexfake.SurfaceGitHub {
			if hasEvents {
				t.Errorf("%s: product path must not advertise an event stream", f.Name)
			}
			if len(f.Events) != 0 {
				t.Errorf("%s: github fixture carries %d events, want none", f.Name, len(f.Events))
			}
		} else if !hasEvents || evPath != f.MetadataPath()+"/events" {
			t.Errorf("%s: events path = %q (has=%v), want %q", f.Name, evPath, hasEvents, f.MetadataPath()+"/events")
		}

		// The vendor id inside the metadata must agree with the locator.
		var meta map[string]any
		if err := json.Unmarshal(f.Metadata, &meta); err != nil {
			t.Fatalf("%s: metadata: %v", f.Name, err)
		}
		switch f.Surface {
		case codexfake.SurfaceAgentsAPI, codexfake.SurfaceSDK:
			if got, _ := meta["id"].(string); got != f.TaskID() {
				t.Errorf("%s: metadata id = %q, want locator task %q", f.Name, got, f.TaskID())
			}
		case codexfake.SurfaceGitHub:
			num, ok := meta["number"].(float64)
			if !ok || fmt.Sprintf("%.0f", num) != f.TaskID() {
				t.Errorf("%s: metadata number %v does not match locator task %q", f.Name, meta["number"], f.TaskID())
			}
		}
	}
}

func TestFixtures_TreeDigestsMatchManifests(t *testing.T) {
	fs := loadAll(t)
	for _, f := range fs {
		tampered, err := f.Tampered()
		if err != nil {
			t.Fatalf("%s: tampered check: %v", f.Name, err)
		}
		for _, side := range []struct {
			name     string
			reported func() (digest.Digest, error)
			computed func() (digest.Digest, error)
		}{
			{"base", f.ReportedBaseDigest, f.ComputedBaseDigest},
			{"candidate", f.ReportedCandidateDigest, f.ComputedCandidateDigest},
		} {
			rep, err := side.reported()
			if err != nil {
				t.Fatalf("%s: reported %s digest: %v", f.Name, side.name, err)
			}
			comp, err := side.computed()
			if err != nil {
				t.Fatalf("%s: computed %s digest: %v", f.Name, side.name, err)
			}
			if rep.Kind != digest.KindGitTreeSHA1 || comp.Kind != digest.KindGitTreeSHA1 {
				t.Errorf("%s: %s digest kind must be git-tree-sha1 (rep %q comp %q)", f.Name, side.name, rep.Kind, comp.Kind)
			}
			if !tampered && comp.Value != rep.Value {
				t.Errorf("%s: computed %s digest %s != recorded %s", f.Name, side.name, comp.Value, rep.Value)
			}
		}
		if !tampered {
			if t2, _ := f.Tampered(); t2 {
				t.Errorf("%s: Tampered flipped between reads", f.Name)
			}
			continue
		}
		// The tampered fixture is the E_TREE_MISMATCH input: recorded
		// candidate digest is the pristine word, served objects hash
		// elsewhere; the base side stays honest.
		if f.Name != "github-pr-tampered-tree.json" {
			t.Errorf("%s: only the tampered fixture may be tampered", f.Name)
		}
		repC, _ := f.ReportedCandidateDigest()
		compC, _ := f.ComputedCandidateDigest()
		if compC.Value == repC.Value {
			t.Errorf("%s: tampered fixture must report a different digest than it serves", f.Name)
		}
		repB, _ := f.ReportedBaseDigest()
		compB, _ := f.ComputedBaseDigest()
		if repB.Value != compB.Value {
			t.Errorf("%s: base side must be honest (reported %s, computed %s)", f.Name, repB.Value, compB.Value)
		}
	}
}

// TestTreeBuilderMatchesGit pins the double's pure-Go tree encoding against
// real git: the root digest must equal `git write-tree` over the same
// manifest, and every emitted object must rehash identically under
// `git hash-object`.
func TestTreeBuilderMatchesGit(t *testing.T) {
	files := []codexfake.TreeFile{
		{Path: "README.md", Mode: "100644", Content: "# widget-repo\n\ntree builder cross-check\n"},
		{Path: "src/handler.py", Mode: "100644", Content: "def handle():\n    return {}\n"},
		{Path: "src/deep/nested/util.py", Mode: "100644", Content: "def util():\n    return 1\n"},
		{Path: "bin/run.sh", Mode: "100755", Content: "#!/bin/sh\nset -e\n"},
	}
	manifest := map[string]any{
		"source":  codexfake.ProvenanceSynthetic,
		"surface": codexfake.SurfaceSDK,
		"locator": "codex://sdk/acme/widget-repo/run_TREE",
		"provenance": map[string]any{
			"authored": "2026-09-24",
			"note":     "inline builder cross-check fixture",
		},
		"metadata": map[string]any{"id": "run_TREE"},
		"trees": map[string]any{
			"base":      map[string]any{"digest": "git-tree-sha1:" + strings.Repeat("a", 40), "files": files},
			"candidate": map[string]any{"digest": "git-tree-sha1:" + strings.Repeat("b", 40), "files": files},
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	f, err := codexfake.Parse("builder-check.json", raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// Real git over the same manifest.
	dir := t.TempDir()
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = dir, env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q")
	for _, tf := range files {
		p := filepath.Join(dir, tf.Path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(tf.Content), 0o644); err != nil {
			t.Fatal(err)
		}
		if tf.Mode == "100755" {
			if err := os.Chmod(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "--", tf.Path)
	}
	gitDigest := strings.TrimSpace(git("write-tree"))

	comp, err := f.ComputedCandidateDigest()
	if err != nil {
		t.Fatal(err)
	}
	if comp.Value != gitDigest {
		t.Fatalf("computed candidate digest %s != git write-tree %s", comp.Value, gitDigest)
	}

	// Every emitted object rehashes identically under real git.
	objs, err := f.Objects()
	if err != nil {
		t.Fatal(err)
	}
	if len(objs) == 0 {
		t.Fatal("no objects emitted")
	}
	for h, stream := range objs {
		typ, body, ok := strings.Cut(string(stream), "\x00")
		if !ok || (!strings.HasPrefix(typ, "blob ") && !strings.HasPrefix(typ, "tree ")) {
			t.Fatalf("object %s: not a git object stream: %q", h, typ)
		}
		cmd := exec.Command("git", "hash-object", "-t", strings.Fields(typ)[0], "--stdin")
		cmd.Dir, cmd.Env, cmd.Stdin = dir, env, strings.NewReader(body)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git hash-object %s: %v", h, err)
		}
		if strings.TrimSpace(string(out)) != h {
			t.Errorf("object %s rehashes as %q under git", h, strings.TrimSpace(string(out)))
		}
	}
}

func TestServer_ServesMetadataVerbatim(t *testing.T) {
	fs := loadAll(t)
	s, err := codexfake.New(fs...)
	if err != nil {
		t.Fatalf("codexfake.New: %v", err)
	}
	t.Cleanup(s.Close)

	for _, f := range fs {
		resp, err := http.Get(s.URL() + f.MetadataPath())
		if err != nil {
			t.Fatalf("GET %s: %v", f.MetadataPath(), err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d", f.MetadataPath(), resp.StatusCode)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != string(f.Metadata) {
			t.Errorf("GET %s: metadata not served verbatim", f.MetadataPath())
		}
	}
}

func TestServer_ServesEventStreams(t *testing.T) {
	fs := loadAll(t)
	s, err := codexfake.New(fs...)
	if err != nil {
		t.Fatalf("codexfake.New: %v", err)
	}
	t.Cleanup(s.Close)

	for _, f := range fs {
		evPath, hasEvents := f.EventsPath()
		if !hasEvents {
			resp, err := http.Get(s.URL() + f.MetadataPath() + "/events")
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("%s: events endpoint must 404 on the product path, got %d", f.Name, resp.StatusCode)
			}
			continue
		}
		resp, err := http.Get(s.URL() + evPath)
		if err != nil {
			t.Fatalf("GET %s: %v", evPath, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d", evPath, resp.StatusCode)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		lines := strings.Split(strings.TrimRight(string(body), "\n"), "\n")
		if len(lines) != len(f.Events) {
			t.Fatalf("%s: served %d event lines, want %d", f.Name, len(lines), len(f.Events))
		}
		for i, line := range lines {
			if line != string(f.Events[i]) {
				t.Errorf("%s: event %d not served verbatim", f.Name, i)
			}
		}
	}
}

// TestServer_EventFieldAllowlist pins the corpus to the Article XII discipline:
// clean fixtures carry only allowlisted keys; the non-allowlisted variant
// declares its extra fields in provenance and the double serves them verbatim
// (projection is the adapter's job, not the double's).
func TestServer_EventFieldAllowlist(t *testing.T) {
	fs := loadAll(t)
	for _, f := range fs {
		want := map[string]bool{}
		if exp, ok := f.Provenance["expectations"].(map[string]any); ok {
			if extras, ok := exp["non_allowlisted_fields"].([]any); ok {
				for _, e := range extras {
					want[fmt.Sprint(e)] = true
				}
			}
		}
		for i, raw := range f.Events {
			var ev map[string]any
			if err := json.Unmarshal(raw, &ev); err != nil {
				t.Fatalf("%s: event %d: %v", f.Name, i, err)
			}
			for k := range ev {
				if !allowlistedEventKeys[k] && !want[k] {
					t.Errorf("%s: event %d carries undeclared field %q", f.Name, i, k)
				}
			}
			for k := range want {
				if _, ok := ev[k]; !ok {
					t.Errorf("%s: event %d missing declared non-allowlisted field %q", f.Name, i, k)
				}
			}
			links, _ := ev["links"].([]any)
			for _, l := range links {
				lm, _ := l.(map[string]any)
				for k := range lm {
					if !allowlistedLinkKeys[k] {
						t.Errorf("%s: event %d link carries undeclared field %q", f.Name, i, k)
					}
				}
			}
		}
	}
}

func TestServer_ServesObjectsContentAddressed(t *testing.T) {
	fs := loadAll(t)
	s, err := codexfake.New(fs...)
	if err != nil {
		t.Fatalf("codexfake.New: %v", err)
	}
	t.Cleanup(s.Close)

	served := 0
	for _, f := range fs {
		objs, err := f.Objects()
		if err != nil {
			t.Fatalf("%s: objects: %v", f.Name, err)
		}
		for h, want := range objs {
			resp, err := http.Get(s.URL() + "/objects/" + h)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /objects/%s: status %d", h, resp.StatusCode)
			}
			sum := sha1.Sum(body)
			if got := hex.EncodeToString(sum[:]); got != h {
				t.Fatalf("GET /objects/%s: body hashes to %s", h, got)
			}
			if string(body) != string(want) {
				t.Fatalf("GET /objects/%s: body differs from the fixture manifest", h)
			}
			served++
		}
	}
	if served == 0 {
		t.Fatal("no objects served")
	}
}

func TestServer_TamperedTreeServedUnderReportedDigest(t *testing.T) {
	fs := loadAll(t)
	s, err := codexfake.New(fs...)
	if err != nil {
		t.Fatalf("codexfake.New: %v", err)
	}
	t.Cleanup(s.Close)

	fx, ok := s.Fixture("github-pr-tampered-tree.json")
	if !ok {
		t.Fatal("tampered fixture missing from server")
	}
	reported, err := fx.ReportedCandidateDigest()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(s.URL() + "/objects/" + reported.Value)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /objects/%s: status %d", reported.Value, resp.StatusCode)
	}
	sum := sha1.Sum(body)
	got := hex.EncodeToString(sum[:])
	if got == reported.Value {
		t.Fatal("tampered fixture served bytes that hash to the reported digest — the mismatch is the point")
	}
	comp, _ := fx.ComputedCandidateDigest()
	if got != comp.Value {
		t.Fatalf("tampered fixture serves bytes hashing to %s, want manifest digest %s", got, comp.Value)
	}
}

// TestServer_TreesProjectionView pins the recorded tree projection the
// github source resolves its base/candidate digests from: the digests served
// are exactly the fixture's recorded words, tampered variant included — the
// mismatch between that word and the served objects is the E_TREE_MISMATCH
// input, so the view must repeat the recorded (pristine) digest verbatim.
func TestServer_TreesProjectionView(t *testing.T) {
	fs := loadAll(t)
	s, err := codexfake.New(fs...)
	if err != nil {
		t.Fatalf("codexfake.New: %v", err)
	}
	t.Cleanup(s.Close)

	for _, f := range fs {
		resp, err := http.Get(s.URL() + f.TreesPath())
		if err != nil {
			t.Fatalf("GET %s: %v", f.TreesPath(), err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d", f.TreesPath(), resp.StatusCode)
		}
		var view map[string]string
		if err := json.Unmarshal(body, &view); err != nil {
			t.Fatalf("%s: trees view is not a JSON object: %v", f.Name, err)
		}
		base, err := f.ReportedBaseDigest()
		if err != nil {
			t.Fatal(err)
		}
		cand, err := f.ReportedCandidateDigest()
		if err != nil {
			t.Fatal(err)
		}
		if view["base"] != base.String() {
			t.Errorf("%s: trees view base = %q, want recorded %q", f.Name, view["base"], base.String())
		}
		if view["candidate"] != cand.String() {
			t.Errorf("%s: trees view candidate = %q, want recorded %q", f.Name, view["candidate"], cand.String())
		}
	}
}

func TestServer_UnknownPaths404(t *testing.T) {
	s, err := codexfake.New(loadAll(t)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	for _, p := range []string{
		"/agents-api/v1/sessions/session_MISSING",
		"/sdk/v1/runs/run_MISSING",
		"/github/repos/acme/widget-repo/pulls/999",
		"/objects/0000000000000000000000000000000000000000",
		"/objects/not-a-digest",
	} {
		resp, err := http.Get(s.URL() + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", p, resp.StatusCode)
		}
	}
}

func TestServer_ConstructionFailClosed(t *testing.T) {
	fs := loadAll(t)

	// Duplicate locator.
	if _, err := codexfake.New(fs[0], fs[0]); err == nil {
		t.Error("New accepted the same fixture twice")
	}

	// A subset serves only its own paths.
	all, err := codexfake.New(fs[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(all.Close)
	resp, err := http.Get(all.URL() + fs[len(fs)-1].MetadataPath())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("subset server returned %d for an unconstructed fixture, want 404", resp.StatusCode)
	}
}

func TestParse_RejectsInvalidFixtures(t *testing.T) {
	valid := map[string]any{
		"source":  codexfake.ProvenanceSynthetic,
		"surface": codexfake.SurfaceSDK,
		"locator": "codex://sdk/acme/widget-repo/run_OK",
		"provenance": map[string]any{
			"authored": "2026-09-24",
			"note":     "inline rejection check",
		},
		"metadata": map[string]any{"id": "run_OK"},
		"trees": map[string]any{
			"base": map[string]any{
				"digest": "git-tree-sha1:" + strings.Repeat("a", 40),
				"files":  []map[string]any{{"path": "x.py", "content": "x = 1\n"}},
			},
			"candidate": map[string]any{
				"digest": "git-tree-sha1:" + strings.Repeat("b", 40),
				"files":  []map[string]any{{"path": "x.py", "content": "x = 2\n"}},
			},
		},
	}
	mk := func(t *testing.T, mutate func(map[string]any)) string {
		t.Helper()
		m := map[string]any{}
		for k, v := range valid {
			m[k] = v
		}
		mutate(m)
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := codexfake.Parse("reject-check.json", raw); err == nil {
			return ""
		}
		return "rejected"
	}

	cases := map[string]func(map[string]any){
		"non-synthetic provenance": func(m map[string]any) { m["source"] = "recorded-live" },
		"unknown surface":          func(m map[string]any) { m["surface"] = "chatgpt" },
		"bad locator":              func(m map[string]any) { m["locator"] = "codex://sdk/run_OK" },
		"path escape": func(m map[string]any) {
			m["trees"] = map[string]any{
				"base":      map[string]any{"digest": validTree("a"), "files": []map[string]any{{"path": "../x.py", "content": "x = 1\n"}}},
				"candidate": map[string]any{"digest": validTree("b"), "files": []map[string]any{{"path": "x.py", "content": "x = 2\n"}}},
			}
		},
		"unknown mode": func(m map[string]any) {
			m["trees"] = map[string]any{
				"base":      map[string]any{"digest": validTree("a"), "files": []map[string]any{{"path": "x.py", "mode": "0600", "content": "x = 1\n"}}},
				"candidate": map[string]any{"digest": validTree("b"), "files": []map[string]any{{"path": "x.py", "content": "x = 2\n"}}},
			}
		},
		"malformed digest": func(m map[string]any) {
			m["trees"] = map[string]any{
				"base":      map[string]any{"digest": "sha256:nope", "files": []map[string]any{{"path": "x.py", "content": "x = 1\n"}}},
				"candidate": map[string]any{"digest": validTree("b"), "files": []map[string]any{{"path": "x.py", "content": "x = 2\n"}}},
			}
		},
		"github with events": func(m map[string]any) {
			m["surface"] = codexfake.SurfaceGitHub
			m["locator"] = "codex://github/acme/widget-repo/1"
			m["events"] = []map[string]any{{"seq": 1, "at": "2026-09-24T10:00:00Z", "tool": "shell", "tool_version": "codex-shell/1", "action": "exec", "exit": map[string]any{"code": 0}}}
		},
	}
	for name, mutate := range cases {
		if got := mk(t, mutate); got != "rejected" {
			t.Errorf("%s: Parse accepted an invalid fixture", name)
		}
	}
}

func validTree(seed string) string {
	return "git-tree-sha1:" + strings.Repeat(seed, 40)
}
