// Codex-cloud E2E (T-61 PR 3, AC-2, AC-8): the full pipeline — adopt →
// claim --stamp → verify → admit — through the real verb layer and its own
// private ledger, against the PR 1 vendor double for all three sources. No
// live vendor call is ever made; the ledger is asserted through the
// ledgermock's helpers pointed at the repository's ledger. Backend-only Go
// work: visual QA is not applicable.
//
// Test list (drafted before wiring, Article IX); each test's failure mode
// is the stage whose behavior broke, surfacing as a named E_* error or a
// mismatched observable:
//   - TestCodexE2EAgentsAPI — hosted session: coverage events, both labelled
//     rationale sources, trailer and claim ref, supersede, receipts, admit.
//   - TestCodexE2ESDK — self-hosted run: same pipeline, the one surface
//     that streams the full run itself.
//   - TestCodexE2EGithub — product path: coverage tree-only at adopt and
//     claim, producer-supplied rationale only, no events evidence blob, and
//     the pipeline still admits (the fixture's recorded check runs through
//     the python double).
//   - TestCodexE2EEventGap — a stream that lost events mid-attempt (the
//     vendor's own seq jump): coverage partial at adopt and claim with the
//     loss interval on the attempt, the gap hunks unknown, and the
//     pipeline still admits.
//   - TestCodexE2EAllowlistOnlyLedger — a raw stream carrying argv, stdout
//     tails and reasoning leaves nothing but allowlisted fields in any
//     ledger statement or evidence blob.
package verbs

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/contracts-provisional/codexfake"
	"jiv.dev/jiv/contracts-provisional/ledgermock"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"

	_ "jiv.dev/jiv/internal/host/codexcloud" // register the codex-cloud adapter
	"jiv.dev/jiv/internal/repo"
)

// codexE2E is one three-source pipeline run's configuration and expected
// honest signals: the fixture to serve, the coverage the source can
// actually deliver, the labelled rationale entries the claim must carry,
// and the file the durable line should hold after admission.
type codexE2E struct {
	fixture     string
	goal        string
	footprint   []string
	rationale   string      // producer-supplied note, as a user would state it
	coverage    string      // expected at adopt AND claim
	authorship  string      // expected claim authorship
	rationales  int         // expected rationale entry count
	gaps        [][2]string // expected attempt gap intervals; empty = none reported
	wantFile    string
	wantContent string
}

// run drives the whole pipeline for one source: intend → adopt → claim
// (stamped) → superseding claim → verify → negative admits → admit, then
// asserts the ledger through the ledgermock. Everything the source cannot
// deliver is asserted as an honest absence, never a silent degradation.
func (e codexE2E) run(t *testing.T) {
	fx := fixtureByName(t, e.fixture)
	h := codexRepo(t, fx)
	codexVendor(t)
	ctx := context.Background()
	candDigest, err := fx.ReportedCandidateDigest()
	if err != nil {
		t.Fatal(err)
	}
	baseDigest, err := fx.ReportedBaseDigest()
	if err != nil {
		t.Fatal(err)
	}

	I := h.must("intend", IntendIn{Goal: e.goal, Footprint: e.footprint})["intent"].(string)
	adopt := h.must("adopt", AdoptIn{Host: "codex-cloud", Locator: fx.Locator, Intent: I})
	A := adopt["attempt"].(string)
	if adopt["coverage"] != e.coverage {
		t.Fatalf("adopt coverage = %v, want %s (the source's honest signal)", adopt["coverage"], e.coverage)
	}

	claim1 := h.must("claim", ClaimIn{Attempt: A, Stamp: true, Rationale: e.rationale})
	C1 := claim1["claim"].(string)
	assertStampedClaim(t, h, claim1, C1, candDigest.Value)

	claim2 := h.must("claim", ClaimIn{
		Attempt: A, Stamp: true, Fulfills: true,
		Rationale: "user: superseding claim with the stamped tree",
	})
	C2 := claim2["claim"].(string)
	if got := claim2["supersedes"]; got != C1 {
		t.Fatalf("second claim supersedes %v, want %s", got, C1)
	}
	assertStampedClaim(t, h, claim2, C2, candDigest.Value)

	assertRationale(t, h, C2, fx, e.rationales)
	assertEventsEvidence(t, h, e.coverage != "tree-only")
	if got := claim2["authorship"]; got != e.authorship {
		t.Fatalf("claim authorship = %v, want %q", got, e.authorship)
	}
	assertAttemptGaps(t, h, C2, e.gaps)

	v := h.must("verify", VerifyIn{Claims: []string{C1, C2}})
	per := v["per_claim"].([]any)
	if len(per) != 2 {
		t.Fatalf("verify returned %d per-claim results, want 2", len(per))
	}
	for i, want := range []string{C1, C2} {
		p := per[i].(map[string]any)
		if p["claim"] != want {
			t.Fatalf("per_claim[%d] claim = %v, want %s", i, p["claim"], want)
		}
		if !strings.HasPrefix(p["state"].(string), "verified under policy default@0") {
			t.Fatalf("per_claim[%d] state = %v", i, p["state"])
		}
	}
	if per[0].(map[string]any)["memo_hits"].(float64) != 0 {
		t.Fatalf("first verification memo_hits = %v, want 0", per[0].(map[string]any)["memo_hits"])
	}
	if per[1].(map[string]any)["memo_hits"].(float64) != 1 {
		t.Fatalf("superseding verification memo_hits = %v, want 1 (the superseded claim's check)", per[1].(map[string]any)["memo_hits"])
	}
	// The receipt on the superseded claim's real run is what the memo reused.
	receipts := per[0].(map[string]any)["receipts"].([]any)
	if len(receipts) != 1 || receipts[0].(map[string]any)["final_state"] != "pass" {
		t.Fatalf("claim receipts: %v", receipts)
	}

	// Negative admits: a foreign tree, a commit without the trailer, and a
	// commit with a mismatched trailer each reject with E_TREE_MISMATCH —
	// the admission guard binds trailer → claim → tree (AC-8) — and none of
	// them may touch the ledger.
	cand := candDigest.Value
	negatives := map[string]string{
		"foreign tree":       git(t, h.dir, "commit-tree", baseDigest.Value, "-m", "foreign tree, not the claim's candidate"),
		"absent trailer":     git(t, h.dir, "commit-tree", cand, "-m", "no jiv trailer here"),
		"mismatched trailer": git(t, h.dir, "commit-tree", cand, "-m", "Jiv-Claim: claim:000000000000000000000000"),
	}
	for name, sha := range negatives {
		if _, err := h.run("admit", AdmitIn{Claim: C2, Mode: "local", Commit: sha}); !errs.Is(err, "E_TREE_MISMATCH") {
			t.Fatalf("admit against %s: err = %v, want E_TREE_MISMATCH", name, err)
		}
	}

	adm := h.must("admit", AdmitIn{Claim: C2, Mode: "local"})
	if adm["decision"] != "admit" {
		t.Fatalf("admit decision = %v", adm["decision"])
	}
	wantCommit := claim2["commit"].(map[string]any)["value"].(string)
	if got := adm["produced"].(map[string]any)["commit"].(map[string]any)["value"]; got != wantCommit {
		t.Fatalf("admitted commit = %v, want the stamped commit %s", got, wantCommit)
	}
	if in := adm["intent"].(map[string]any); in["state"] != "fulfilled" {
		t.Fatalf("intent state after admit = %v, want fulfilled", in["state"])
	}
	if head := git(t, h.dir, "rev-parse", "HEAD"); head != wantCommit {
		t.Fatalf("durable line head = %s, want the admitted commit %s", head, wantCommit)
	}
	// The durable line carries the candidate content after the fast-forward.
	if b, err := os.ReadFile(filepath.Join(h.dir, e.wantFile)); err != nil {
		t.Fatal(err)
	} else if !strings.Contains(string(b), e.wantContent) {
		t.Fatalf("durable %s lost the change after admission", e.wantFile)
	}

	// The superseded claim can never admit (its state says superseded).
	if state, err := h.repo.Graph.ClaimState(ctx, C1); err != nil {
		t.Fatal(err)
	} else if state != "superseded" {
		t.Fatalf("superseded claim state = %s", state)
	}
	if _, err := h.run("admit", AdmitIn{Claim: C1, Mode: "local"}); !errs.Is(err, "E_STALE") {
		t.Fatalf("admit of the superseded claim: err = %v, want E_STALE", err)
	}

	// The ledger: asserted through the ledgermock's helpers pointed at the
	// verb path's own ledger — the mock wraps the real ledger, and here the
	// real ledger is the repository's private one.
	lm := &ledgermock.Mock{Ledger: h.repo.Ledger, Graph: h.repo.Graph}
	lm.AssertChainValid(t)
	lm.AssertReadsTombstoneFree(t)
	lm.AssertAppendOrder(t, "intent", "attempt", "claim", "claim",
		"policy-node", "receipt", "receipt", "admission")
	assertAllowlistedLedger(t, h)
}

// TestCodexE2EAgentsAPI proves the hosted-session path: the session's event
// stream covers both changed files (coverage events), and the claim carries
// both labelled rationale sources (AC-2, AC-5).
func TestCodexE2EAgentsAPI(t *testing.T) {
	codexE2E{
		fixture:     "agents-api-session.json",
		goal:        "stream file reading without loading files into memory",
		footprint:   []string{"src/**"},
		rationale:   "user: stream the parser so large inputs stay out of memory",
		coverage:    "events",
		authorship:  "agent (events)",
		rationales:  2,
		wantFile:    "src/parser/reader.py",
		wantContent: "yield",
	}.run(t)
}

// TestCodexE2ESDK proves the self-hosted path — the one surface that
// streams the run itself: full allowlisted coverage end to end.
func TestCodexE2ESDK(t *testing.T) {
	codexE2E{
		fixture:     "sdk-run.json",
		goal:        "return actionable errors and validate range inputs",
		footprint:   []string{"src/**"},
		rationale:   "user: follow the handler change with a range guard",
		coverage:    "events",
		authorship:  "agent (events)",
		rationales:  2,
		wantFile:    "src/handler.py",
		wantContent: "missing field",
	}.run(t)
}

// TestCodexE2EEventGap proves the FR-502 edge case end to end: the run's
// own seq numbering skips the window in which one changed file was edited —
// coverage is partial at adopt and claim, the claim's attempt carries the
// vendor's own loss interval, the gap hunks are unknown, and the pipeline
// still admits on the surviving evidence.
func TestCodexE2EEventGap(t *testing.T) {
	codexE2E{
		fixture:     "sdk-run-event-gap.json",
		goal:        "retry client timeouts without hanging requests",
		footprint:   []string{"src/**"},
		rationale:   "user: cap the backoff so retries give up in time",
		coverage:    "partial",
		authorship:  "mixed (partial)",
		rationales:  2,
		gaps:        [][2]string{{"2026-09-24T14:01:05Z", "2026-09-24T14:06:30Z"}},
		wantFile:    "src/tools/backoff.py",
		wantContent: "min(n * 2, 30)",
	}.run(t)
}

// TestCodexE2EGithub proves the product path: the PR projection supplies
// trees and a final message but no event stream — coverage is honestly
// tree-only at adopt and claim, rationale is producer-supplied only, no
// events evidence blob exists, and the pipeline still admits (AC-7).
func TestCodexE2EGithub(t *testing.T) {
	codexE2E{
		fixture:     "github-pr.json",
		goal:        "add a health endpoint to the service",
		footprint:   []string{"src/**"},
		rationale:   "user: reviewed the diff on GitHub",
		coverage:    "tree-only",
		authorship:  "unknown (tree-only)",
		rationales:  1,
		wantFile:    "src/api.py",
		wantContent: "POST",
	}.run(t)
}

// TestCodexE2EAllowlistOnlyLedger proves AC-4 end to end: the raw session
// stream carries argv, stdout tails and reasoning; nothing but the
// allowlisted projection reaches any ledger statement or evidence blob.
func TestCodexE2EAllowlistOnlyLedger(t *testing.T) {
	codexE2E{
		fixture:     "sdk-run-nonallowlisted-fields.json",
		goal:        "deploy the release without exposing environment secrets",
		footprint:   []string{"src/**"},
		rationale:   "user: keep the deploy log free of environment details",
		coverage:    "events",
		authorship:  "agent (events)",
		rationales:  2,
		wantFile:    "src/deploy.py",
		wantContent: "deploying {VERSION}",
	}.run(t)
}

// codexRepo builds a jiv repository whose durable line begins at the
// fixture's base tree: the cloud adapter takes the base from the vendor
// task, so admit's staleness guard (FR-504) requires the repository's
// durable tree to agree with it. Repo-local git identity keeps the
// adapter's commit-tree and stamp plumbing working without ambient global
// config (the adapter's own tests use the same pattern).
func codexRepo(t *testing.T, fx *codexfake.Fixture) *harness {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	for _, f := range fx.Trees.Base.Files {
		p := filepath.Join(dir, f.Path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if f.Mode == "100755" {
			mode = 0o755
		}
		if err := os.WriteFile(p, []byte(f.Content), mode); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "user.email", "vj@example.com")
	git(t, dir, "config", "user.name", "vj")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "vendor base")
	if fx.Surface == codexfake.SurfaceGitHub {
		pythonDouble(t)
	}
	t.Setenv("JIV_PRINCIPAL", "user:vj@example.com")
	r, _, err := repo.Init(dir, repo.InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	if fx.Surface != codexfake.SurfaceGitHub {
		// The sdk and agents-api manifests carry no check script; the
		// repository's own ci check asserts the recorded candidate content,
		// the same job sampleRepo's script does for the quickstart. The
		// github surface ships its script committed with the fixture.
		if err := os.WriteFile(filepath.Join(r.JivDir, "checks", "ci.sh"), []byte(checkScript(fx)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return &harness{t: t, dir: dir, repo: r}
}

// checkScript is the repository's own ci check for fixtures that ship no
// script of their own: it asserts the recorded candidate content, keyed by
// fixture name — an unknown fixture is a test-authoring error, never a
// pass-through.
func checkScript(fx *codexfake.Fixture) string {
	switch fx.Name {
	case "agents-api-session.json":
		return "#!/bin/sh\nset -e\ngrep -q 'yield line' src/parser/reader.py\ngrep -q 'assert list(read' src/parser/test_reader.py\necho ci ok\n"
	case "sdk-run.json":
		return "#!/bin/sh\nset -e\ngrep -q 'missing field' src/handler.py\ngrep -q 'lo must not exceed hi' src/tools/util.py\necho ci ok\n"
	case "sdk-run-event-gap.json":
		return "#!/bin/sh\nset -e\ngrep -q 'except Timeout' src/client.py\ngrep -q 'min(n \\* 2, 30)' src/tools/backoff.py\necho ci ok\n"
	case "sdk-run-nonallowlisted-fields.json":
		return "#!/bin/sh\nset -e\ngrep -q 'deploying {VERSION} to {env}' src/deploy.py\necho ci ok\n"
	}
	return ""
}

// pythonDouble puts a python3 shim first on PATH: the github fixture's
// recorded check runs `python3 -m pytest src/`, and pytest is neither a
// dependency of this repository nor of its CI. The shim answers those
// module runs like a recorded CI double (T-32's discipline — never live
// CI) and passes everything else through to the real interpreter.
func pythonDouble(t *testing.T) {
	t.Helper()
	real, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	sh := "#!/bin/sh\ncase \"$2\" in\npytest|pyflakes) echo 'codex e2e check double: 2 passed'; exit 0 ;;\nesac\nexec \"" + real + "\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// assertStampedClaim checks the stamp path's observable output: the trailer
// matches the claim id in the output and in the stamped commit's message,
// and the claim ref lands at refs/jiv/claims/<id> pointing at the candidate
// tree (AC-8).
func assertStampedClaim(t *testing.T, h *harness, out map[string]any, claimID, candidateHex string) {
	t.Helper()
	want := "Jiv-Claim: " + claimID
	if got := out["trailer"]; got != want {
		t.Fatalf("claim trailer = %v, want %q", got, want)
	}
	commit := out["commit"].(map[string]any)["value"].(string)
	if msg := git(t, h.dir, "log", "-1", "--format=%B", commit); !strings.Contains(msg, want) {
		t.Fatalf("stamped commit %s message does not carry %q:\n%s", commit, want, msg)
	}
	ref := out["tree_ref"].(string)
	if !strings.HasPrefix(ref, "refs/jiv/claims/") {
		t.Fatalf("claim ref = %q, want the refs/jiv/claims/ namespace", ref)
	}
	if got := git(t, h.dir, "rev-parse", "--verify", ref); got != candidateHex {
		t.Fatalf("claim ref %s points at %s, want the candidate tree %s", ref, got, candidateHex)
	}
}

// assertRationale checks the claim's rationale entries: labelled by source,
// and the adapter-extracted one reconstructing to the recorded final
// assistant message — never jiv-composed text (AC-5).
func assertRationale(t *testing.T, h *harness, claimID string, fx *codexfake.Fixture, want int) {
	t.Helper()
	node, err := h.repo.Graph.Get(context.Background(), claimID)
	if err != nil {
		t.Fatal(err)
	}
	rationale, ok := node.Pred()["rationale"].([]any)
	if !ok || len(rationale) != want {
		t.Fatalf("claim %s rationale entries = %d, want %d", claimID, len(rationale), want)
	}
	sources := map[string]bool{}
	var adapterBlob digest.Digest
	for _, e := range rationale {
		entry := e.(map[string]any)
		src, _ := entry["source"].(string)
		sources[src] = true
		blob, _ := entry["blob"].(map[string]any)
		if entry["kind"] != "assertion" || blob == nil || blob["value"] == "" {
			t.Fatalf("rationale entry malformed: %v", entry)
		}
		if src == "adapter-extracted" {
			adapterBlob = digest.Digest{Kind: blob["kind"].(string), Value: blob["value"].(string)}
		}
	}
	if want == 2 && (!sources["producer-supplied"] || !sources["adapter-extracted"]) {
		t.Fatalf("claim %s rationale sources %v, want both producer-supplied and adapter-extracted", claimID, sources)
	}
	if want == 1 && (!sources["producer-supplied"] || sources["adapter-extracted"]) {
		t.Fatalf("claim %s rationale sources %v, want producer-supplied only (the surface supplies no final message)", claimID, sources)
	}
	if sources["adapter-extracted"] {
		wantMsg := finalMessageOf(t, fx)
		blobBytes, err := h.repo.ReadEvidence(adapterBlob)
		if err != nil {
			t.Fatalf("ReadEvidence(adapter rationale): %v", err)
		}
		if string(blobBytes) != wantMsg {
			t.Fatalf("adapter rationale = %q, want the recorded final message %q", blobBytes, wantMsg)
		}
	}
}

// assertAttemptGaps checks the claim's attempt predicate against the gaps
// the host reported: the vendor's own loss interval when the stream
// skipped events, and no gaps key at all when the host reports none
// (FR-502 — silence is never turned into a fabricated interval).
func assertAttemptGaps(t *testing.T, h *harness, claimID string, want [][2]string) {
	t.Helper()
	node, err := h.repo.Graph.Get(context.Background(), claimID)
	if err != nil {
		t.Fatal(err)
	}
	attempt, ok := node.Pred()["attempt"].(map[string]any)
	if !ok {
		t.Fatalf("claim %s carries no attempt predicate", claimID)
	}
	got, has := attempt["gaps"]
	if len(want) == 0 {
		if has {
			t.Fatalf("claim %s reports gaps %v, want none (the host reports no loss)", claimID, got)
		}
		return
	}
	if !has {
		t.Fatalf("claim %s carries no gap intervals, want %v", claimID, want)
	}
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("claim %s gaps = %s, want %s (the vendor's own loss interval)", claimID, gotJSON, wantJSON)
	}
}

// finalMessageOf extracts the recorded final assistant message from the
// fixture's metadata: top-level for the sdk surface, output.final_message
// for agents-api.
func finalMessageOf(t *testing.T, fx *codexfake.Fixture) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(fx.Metadata, &m); err != nil {
		t.Fatal(err)
	}
	if fm, ok := m["final_message"].(string); ok {
		return fm
	}
	if out, ok := m["output"].(map[string]any); ok {
		if fm, ok := out["final_message"].(string); ok {
			return fm
		}
	}
	t.Fatalf("fixture %s records no final message", fx.Name)
	return ""
}

// assertEventsEvidence checks the events blob's presence (or the product
// path's honest absence) and its allowlisted shape (AC-4, AC-7).
func assertEventsEvidence(t *testing.T, h *harness, want bool) {
	t.Helper()
	projected, found := findEventsBlob(t, h)
	if found != want {
		t.Fatalf("events evidence blob present = %v, want %v", found, want)
	}
	if !want {
		return
	}
	if len(projected) != 3 {
		t.Fatalf("events evidence holds %d events, want 3", len(projected))
	}
	for _, ev := range projected {
		for _, banned := range []string{"argv", "stdout_tail", "reasoning"} {
			if _, has := ev[banned]; has {
				t.Fatalf("events evidence carries non-allowlisted field %q: %v", banned, ev)
			}
		}
		if ev["tool"] == "" || ev["at"] == "" || ev["action"] == "" {
			t.Fatalf("event lost allowlisted identity: %v", ev)
		}
	}
}

// findEventsBlob scans the evidence store for the persisted event stream —
// a JSON list whose first element carries the allowlist's seq field. found
// is false when no blob is an event stream (the product path's honest
// absence, FR-204).
func findEventsBlob(t *testing.T, h *harness) ([]map[string]any, bool) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(h.repo.JivDir, "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(h.repo.JivDir, "evidence", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var list []map[string]any
		if json.Unmarshal(b, &list) == nil && len(list) > 0 {
			if _, ok := list[0]["seq"]; ok {
				return list, true
			}
		}
	}
	return nil, false
}

// assertAllowlistedLedger walks every ledger statement and evidence blob:
// fields the raw vendor stream carried outside the Article XII allowlist
// (argv, stdout tails, reasoning) reach neither (AC-4).
func assertAllowlistedLedger(t *testing.T, h *harness) {
	t.Helper()
	if err := h.repo.Graph.Scan(context.Background(), "", func(n *graph.Node) error {
		for _, banned := range []string{"argv", "stdout_tail", "reasoning"} {
			if strings.Contains(string(n.StatementJSON()), banned) {
				t.Errorf("ledger statement %s (%s) mentions %q", n.ID, n.Kind, banned)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(h.repo.JivDir, "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(h.repo.JivDir, "evidence", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if json.Unmarshal(b, &v) == nil && hasBannedKey(v) {
			t.Errorf("evidence blob %s carries a non-allowlisted field", e.Name())
		}
	}
}

// hasBannedKey reports whether decoded JSON carries any key outside the
// Article XII allowlist that the raw vendor stream provided.
func hasBannedKey(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for k, sub := range t {
			switch k {
			case "argv", "stdout_tail", "reasoning":
				return true
			}
			if hasBannedKey(sub) {
				return true
			}
		}
	case []any:
		for _, sub := range t {
			if hasBannedKey(sub) {
				return true
			}
		}
	}
	return false
}
