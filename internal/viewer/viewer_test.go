package viewer

// Tests for the WS7.2 viewer pages, written against the frozen read-API
// contract (contracts/viewer/read-api.md, contracts-v0.3) and Draft 0.2 ids.
// Fixtures under testdata/ are hand-authored to the frozen OpenAPI component
// shapes; none is copied from implementation output.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"jiv.dev/jiv"
)

func mustDecode(t *testing.T, name string) WhyAnswer {
	t.Helper()
	raw, ok := fixture(name)
	if !ok {
		t.Fatalf("fixture %s missing", name)
	}
	ans, err := DecodeWhy(raw)
	if err != nil {
		t.Fatalf("DecodeWhy(%s): %v", name, err)
	}
	return ans
}

// render runs a page function and applies the FR-508 lint to the result.
func render(t *testing.T, fn func(WhyAnswer) ([]byte, error), ans WhyAnswer) string {
	t.Helper()
	b, err := fn(ans)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if err := lintPage(string(b)); err != nil {
		t.Fatalf("FR-508 lint: %v", err)
	}
	return string(b)
}

// TestDecodeWhyPinsSDKShape pins the viewer's decode to the public SDK's
// WhyOutput: every field the registry emits must survive DecodeWhy unchanged.
func TestDecodeWhyPinsSDKShape(t *testing.T) {
	c1 := "sha256:" + strings.Repeat("c1a1", 16)
	e1 := "sha256:" + strings.Repeat("fee1", 16)
	out := jiv.WhyOutput{
		Record: "chain",
		Target: c1,
		Resolved: &jiv.ResolvedOut{
			Commit: "9a8b7c6d9a8b7c6d9a8b7c6d9a8b7c6d9a8b7c6d",
			Claim:  c1,
		},
		Admission: &jiv.AdmissionOut{
			Admission: "sha256:" + strings.Repeat("ad1a", 16),
			Decision:  "admit",
			Policy:    jiv.PolicyRef{Name: "default", Version: 0, Tier: "gates"},
			Text:      "admitted under policy default@0 (tier gates)",
			Produced: &jiv.ProducedOut{
				Commit: jiv.Digest{Kind: "git-commit-sha1", Value: strings.Repeat("9a8b7c6d", 5)},
				Ref:    "refs/heads/main",
				Mover:  "human:vj",
			},
			Mode:      "local",
			Created:   "2026-09-24T09:41:00Z",
			Reachable: nil,
		},
		Claim: &jiv.ClaimSummary{
			Claim: c1, State: "admitted", Producer: "agent:claude-code", Principal: "human:vj",
			Host:         "git-worktree:/srv/checkout",
			Base:         jiv.TreeRefOut{Tree: jiv.Digest{Kind: "git-tree-sha1", Value: strings.Repeat("0ba5ed1e", 5)}},
			Candidate:    jiv.TreeRefOut{Tree: jiv.Digest{Kind: "git-tree-sha1", Value: strings.Repeat("cafe1234", 5)}},
			ChangedPaths: []string{"src/parser/reader.py"},
			Coverage:     "events",
			Rationale:    []string{"producer-supplied sha256:" + strings.Repeat("e5c4", 16)},
			Fulfills:     true,
			Supersedes:   "sha256:" + strings.Repeat("5105", 16),
			Created:      "2026-09-24T09:12:00Z",
		},
		Intent: &jiv.IntentSummary{
			Intent: "sha256:" + strings.Repeat("1e2e", 16), Goal: "g", Footprint: []string{"src/**"},
			External: []string{"pkg:ext"}, Principal: "human:vj", State: "open",
			Parent: "sha256:" + strings.Repeat("3e0c", 16), Created: "2026-09-24T09:00:00Z",
		},
		Receipts: []jiv.ReceiptOut{{
			Receipt: e1, Check: "unit-tests", Version: "1", Verifier: "verifier:shell/unit-tests",
			FinalState: "pass", Status: "pass",
			Policy: jiv.PolicyRef{Name: "default", Version: 0}, MemoKey: "check-script:unit-tests@1:x",
			Executions: 1, Reused: false, Evidence: []string{"sha256:" + strings.Repeat("d41d", 16)},
			Issued: "2026-09-24T09:20:00Z", Expires: "2026-09-25T09:20:00Z",
		}},
		Siblings: []jiv.SiblingOut{{Claim: "sha256:" + strings.Repeat("57a1", 16), State: "stale"}},
		Revocation: &jiv.RevocationOut{
			Revocation: "sha256:" + strings.Repeat("3e0c", 16), Reason: "r", Via: "human:vj",
			Scope: map[string]any{"covered": []any{"src/parser/reader.py"}}, Created: "2026-09-24T09:30:00Z",
		},
		Warnings: []string{"w"},
		Audit:    "sha256:" + strings.Repeat("4ad1", 16),
		Chain:    []string{c1, e1},
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	ans, err := DecodeWhy(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := out
	want.Chain = nil // chain is decoded into ChainNodes
	if !reflect.DeepEqual(ans.Out, want) {
		t.Errorf("decoded WhyOutput differs from the SDK shape:\n got %+v\nwant %+v", ans.Out, want)
	}
	if len(ans.Chain) != 2 || ans.Chain[0].ID != c1 || ans.Chain[0].Redacted {
		t.Errorf("chain nodes decoded wrong: %+v", ans.Chain)
	}
}

// AC: claim packet view — intent, producer, authorship (coverage as carried),
// receipts with policy versions and the FR-408 overlay.
func TestClaimPacketRendersFrozenSections(t *testing.T) {
	ans := mustDecode(t, "why-claim-packet.json")
	page := render(t, ClaimPacket, ans)

	for _, want := range []string{
		// Claim summary (§5): producer, principal, host, trees, paths, fulfills.
		"agent:claude-code", "human:vj", "git-worktree:/srv/checkout",
		"0ba5ed1e", "cafe1234", "src/parser/reader.py", "src/parser/reader_test.py",
		// Intent (§4).
		"Stream-parse large CSV inputs without loading the whole file", "src/parser/**",
		// Sibling outcomes (§4).
		"lost", "stale",
		// The audit line every page carries (§8.3).
		"sha256:4ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad1",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("claim packet page missing %q", want)
		}
	}

	// §4 order: admission, claim, intent, receipts, siblings (revocation absent here).
	order := []string{"jiv-admission", "jiv-claim", "jiv-intent", "jiv-receipts", "jiv-siblings"}
	last := -1
	for _, cls := range order {
		i := strings.Index(page, cls)
		if i < 0 {
			t.Fatalf("section class %s missing", cls)
		}
		if i < last {
			t.Errorf("section %s renders out of contract order (§4)", cls)
		}
		last = i
	}
}

// AC: the FR-408 overlay — a receipt whose evidence expired shows the
// ledger's `pass; evidence expired` status with the metadata retained.
func TestReceiptFR408Overlay(t *testing.T) {
	ans := mustDecode(t, "why-claim-packet.json")
	page := render(t, ClaimPacket, ans)

	if !strings.Contains(page, "pass; evidence expired") {
		t.Error("FR-408 overlay wording `pass; evidence expired` not rendered verbatim")
	}
	// Metadata retained alongside the overlay (contract §6.2).
	for _, want := range []string{
		"sha256:eee2eee2eee2eee2eee2eee2eee2eee2eee2eee2eee2eee2eee2eee2eee2eee2",
		"lint@3", "verifier:shell/lint", "2026-09-23T08:00:00Z", "2026-09-24T08:00:00Z",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("expired receipt metadata %q missing", want)
		}
	}
}

// AC: verdict view with the exact `admitted under policy <name>@<version>`
// wording (FR-508), rendered verbatim from the ledger's text, with the policy
// reference taken from the response's policy field (contract §6.1).
func TestVerdictRendersFR508TextVerbatim(t *testing.T) {
	ans := mustDecode(t, "why-claim-packet.json")
	page := render(t, Verdict, ans)

	want := "admitted under policy default@0 (tier gates)"
	if !strings.Contains(page, want) {
		t.Errorf("verdict page missing the ledger's FR-508 text %q", want)
	}
	if !strings.Contains(page, `data-policy="default@0"`) {
		t.Error("verdict text lacks the policy adjacency from the response's policy field (§6.1)")
	}
	if !strings.Contains(page, "jiv-decision-admit") {
		t.Error("decision badge not rendered from the closed enum")
	}
}

func TestVerdictWithoutAdmission(t *testing.T) {
	ans := mustDecode(t, "why-tree-only.json")
	page := render(t, Verdict, ans)
	if !strings.Contains(page, "no admission recorded for this claim") {
		t.Error("unadmitted claim must render an honest absence, not an empty verdict")
	}
}

// §8.2: a redacted stub renders as a locked node — position and edges stay
// visible, content is only the id plus the redacted mark, and the viewer
// neither styles it as absent nor guesses its kind.
func TestLockedNodeForRedactedStub(t *testing.T) {
	ans := mustDecode(t, "why-redacted.json")
	page := render(t, ClaimPacket, ans)

	locked := "sha256:9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d9e9d"
	if !strings.Contains(page, locked) {
		t.Error("redacted node id missing from the chain strip")
	}
	if !strings.Contains(page, "jiv-locked") {
		t.Error("redacted node not styled as locked")
	}
	// Position preserved: within the chain strip, claim id before the locked
	// node, intent id after. (The claim and intent ids also appear in their
	// own sections, so the check runs on the strip alone.)
	strip := page[strings.Index(page, "jiv-chain-list"):]
	claim := strings.Index(strip, "sha256:c1a1c1a1")
	intent := strings.Index(strip, "sha256:1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e")
	at := strings.Index(strip, locked)
	if !(claim >= 0 && claim < at && at < intent) {
		t.Error("locked node position not preserved in the chain strip")
	}
	// No kind guessed from position: the locked line names no node kind.
	for _, line := range strings.Split(page, "\n") {
		if strings.Contains(line, "jiv-locked") {
			for _, kind := range []string{"Claim", "Intent", "Receipt", "Admission"} {
				if strings.Contains(line, kind) {
					t.Errorf("locked node guesses a kind: %q in %q", kind, strings.TrimSpace(line))
				}
			}
		}
	}
}

// §7.1: record none renders "no jiv record" with the response's reason and
// no provenance inferred from commit metadata.
func TestNoRecordRendersHonestAbsence(t *testing.T) {
	ans := mustDecode(t, "why-no-record.json")
	page := render(t, ClaimPacket, ans)

	if !strings.Contains(page, "no jiv record") {
		t.Error("FR-702 wording `no jiv record` missing")
	}
	if !strings.Contains(page, "carries no Jiv-Claim trailer; jiv does not infer provenance from commit metadata (FR-702)") {
		t.Error("the response's why reason not rendered verbatim")
	}
	if !strings.Contains(page, "9a8b7c6d9a8b7c6d9a8b7c6d9a8b7c6d9a8b7c6d") {
		t.Error("resolved commit from the response missing")
	}
	for _, banned := range []string{"authored by", "blame", "git log"} {
		if strings.Contains(page, banned) {
			t.Errorf("no-record page infers provenance: contains %q", banned)
		}
	}
}

// §7.2: force-push — the admission commit renders as not reachable from the
// durable line, alongside the warnings the response carries.
func TestForcePushWarning(t *testing.T) {
	ans := mustDecode(t, "why-force-pushed.json")
	page := render(t, Verdict, ans)

	if !strings.Contains(page, "not reachable from the durable line") {
		t.Error("force-push reachability state not rendered")
	}
	if !strings.Contains(page, "force-push or rewrite after admission") {
		t.Error("ledger warning not rendered verbatim")
	}
	if !strings.Contains(page, "jiv-unreachable") {
		t.Error("unreachable admission not visibly marked")
	}
}

// §7.4: coverage renders as carried — a tree-only attempt is never styled as
// event-verified.
func TestCoverageHonesty(t *testing.T) {
	tree := render(t, Trace, mustDecode(t, "why-tree-only.json"))
	if !strings.Contains(tree, "tree-only") {
		t.Error("coverage value not rendered as carried")
	}
	if !strings.Contains(tree, "jiv-coverage-tree-only") {
		t.Error("tree-only coverage not marked with its own class")
	}
	if strings.Contains(tree, "jiv-coverage-events") {
		t.Error("tree-only attempt styled as event-verified")
	}
	if !strings.Contains(tree, "viewer contract §9.2") {
		t.Error("authorship gap not disclosed (§9.2)")
	}

	events := render(t, Trace, mustDecode(t, "why-claim-packet.json"))
	if !strings.Contains(events, "jiv-coverage-events") {
		t.Error("events coverage not marked")
	}
}

// AC: trace timeline built from allowlisted elements only — coverage, C-4
// rationale assertions and receipt events; nothing else is rendered
// (Article XII, contract §9.3).
func TestTraceTimelineAllowlistOnly(t *testing.T) {
	ans := mustDecode(t, "why-claim-packet.json")
	page := render(t, Trace, ans)

	// C-4 rationale assertions, each with its provenance label.
	if !strings.Contains(page, "producer-supplied sha256:e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4") {
		t.Error("producer-supplied rationale entry not rendered verbatim")
	}
	if !strings.Contains(page, "adapter-extracted sha256:a11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11e") {
		t.Error("adapter-extracted rationale entry not rendered verbatim")
	}
	if !strings.Contains(page, "jiv-badge-producer-supplied") || !strings.Contains(page, "jiv-badge-adapter-extracted") {
		t.Error("rationale entries not labelled as assertions by source")
	}
	if !strings.Contains(page, "jiv-badge-assertion") {
		t.Error("entries not labelled as assertions (C-4)")
	}

	// Receipt events: executions, memoization, expiry window.
	for _, want := range []string{"executions 1", "D-22", "unit-tests@1", "lint@3"} {
		if !strings.Contains(page, want) {
			t.Errorf("trace timeline missing receipt event %q", want)
		}
	}

	// The honest gap note (§9.3).
	if !strings.Contains(page, "viewer contract §9.3") {
		t.Error("§9.3 gap note missing")
	}

	// Nothing outside the allowlist: no transcript, prompt or tool I/O text.
	for _, banned := range []string{"transcript", "prompt", "stdout", "stdin", "jiv-authorship"} {
		if strings.Contains(page, banned) {
			t.Errorf("trace page renders beyond the allowlist: contains %q", banned)
		}
	}
}

// §4: revocation renders when the response carries one, in contract order.
func TestRevocationSection(t *testing.T) {
	ans := mustDecode(t, "why-revoked.json")
	page := render(t, ClaimPacket, ans)

	for _, want := range []string{
		"wrong attribution on the stamped commit", "human:vj",
		"src/parser/reader.py",
		"sha256:3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c3e0c",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("revocation section missing %q", want)
		}
	}
	iAdm := strings.Index(page, "jiv-admission")
	iRev := strings.Index(page, "jiv-revocation")
	if !(iAdm >= 0 && iRev > iAdm) {
		t.Error("revocation not rendered after the admission (§4 order)")
	}
}

// §10: a steering message renders verbatim where the truncated response
// carries one.
func TestSteeringRenderedVerbatim(t *testing.T) {
	ans := mustDecode(t, "why-steered.json")
	page := render(t, ClaimPacket, ans)

	if !strings.Contains(page, "rerun jiv why with a larger --budget, or request one field at a time") {
		t.Error("steering message not rendered verbatim")
	}
	if !strings.Contains(page, "receipts") || !strings.Contains(page, "siblings") {
		t.Error("omitted fields not named")
	}
	if !strings.Contains(page, "jiv-steering") {
		t.Error("steering note not marked")
	}
}

// §10/FR-802: errors render with their teaching fields, never a generic page.
func TestErrorPageRendersFields(t *testing.T) {
	raw, ok := fixture("error-e-not-found.json")
	if !ok {
		t.Fatal("error fixture missing")
	}
	var e jiv.Error
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	b, err := ErrorPage(&e)
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	if err := lintPage(page); err != nil {
		t.Fatalf("FR-508 lint: %v", err)
	}
	for _, want := range []string{"E_NOT_FOUND", "target is neither a path:line at refs/heads/main, a commit, nor a claim id", "jiv why src/parser/reader.py:1"} {
		if !strings.Contains(page, want) {
			t.Errorf("error page missing %q", want)
		}
	}
}

// DecodeWhy fails closed on chain-entry forms it does not recognize (§8.2:
// ids, or {id, redacted: true} — nothing is guessed).
func TestDecodeWhyRejectsUnknownChainForm(t *testing.T) {
	base := mustDecode(t, "why-redacted.json")
	raw, err := json.Marshal(base.Out)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"kinded object":    `"chain": [{"id": "sha256:` + strings.Repeat("9e9d", 16) + `", "kind": "claim"}]`,
		"redacted false":   `"chain": [{"id": "sha256:` + strings.Repeat("9e9d", 16) + `", "redacted": false}]`,
		"id only object":   `"chain": [{"id": "sha256:` + strings.Repeat("9e9d", 16) + `"}]`,
		"number entry":     `"chain": [42]`,
		"no id in stub":    `"chain": [{"redacted": true}]`,
		"extra stub field": `"chain": [{"id": "sha256:` + strings.Repeat("9e9d", 16) + `", "redacted": true, "kind": "claim"}]`,
	}
	for name, chain := range cases {
		doc := strings.TrimSuffix(string(raw), "}")
		doc += `, ` + chain + `}`
		if _, err := DecodeWhy([]byte(doc)); err == nil {
			t.Errorf("%s: DecodeWhy accepted an unknown chain-entry form", name)
		}
	}
}

// FR-508 lint, applied to the viewer package the way verbs_test applies it to
// the verbs and CLI: no string literal says verified, correct or safe without
// "policy" adjacent.
func TestNoUnqualifiedVerdictWordsInViewerLiterals(t *testing.T) {
	word := regexp.MustCompile(`(?i)\b(verified|correct|safe)\b`)
	lit := regexp.MustCompile("`[^`]*`|\"(?:[^\"\\\\]|\\\\.)*\"")
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range lit.FindAllString(string(src), -1) {
			bare := strings.Trim(s, "`\"")
			if strings.HasPrefix(bare, "(") {
				continue // the linter's own regex patterns are code, not output text
			}

			if word.MatchString(s) && !strings.Contains(strings.ToLower(s), "policy") {
				t.Errorf("%s: literal %s uses a verdict word without a policy adjacent (FR-508)", f, s)
			}
		}
	}
}
