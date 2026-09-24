// Codex-cloud adapter integration through the verbs (T-61, PR 2). Written
// before the implementation per Article IX: coverage honesty at adopt and
// claim, the second labelled rationale source, and allowlist-only evidence
// reaching the ledger. Runs against the PR 1 vendor double — no live calls.
// The E2E through verify and admit is PR 3 (AC-2, AC-8).
package verbs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/contracts-provisional/codexfake"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	_ "jiv.dev/jiv/internal/host/codexcloud" // register the adapter under test
)

// codexVendor serves the embedded fixture corpus and points the adapter's
// endpoint env at it.
func codexVendor(t *testing.T) {
	t.Helper()
	fs, err := codexfake.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	s, err := codexfake.New(fs...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	t.Setenv("JIV_CODEX_ENDPOINT", s.URL())
}

// fixtureByName fetches an embedded fixture by file name.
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

// The sdk source streams allowlisted events and a final assistant message:
// coverage stays events end to end, the rationale carries both labelled
// sources, and nothing outside the allowlist reaches the ledger (AC-4, AC-5).
func TestCodexSDKClaimEventsAndRationale(t *testing.T) {
	h := newHarness(t)
	codexVendor(t)
	fx := fixtureByName(t, "sdk-run.json")

	I := h.must("intend", IntendIn{Goal: "harden parser against malformed events", Footprint: []string{"src/**"}})["intent"].(string)
	attempt := h.must("adopt", AdoptIn{Host: "codex-cloud", Locator: fx.Locator, Intent: I})
	A := attempt["attempt"].(string)
	if attempt["coverage"] != "events" {
		t.Fatalf("adopt coverage = %v, want events (the sdk source streams them)", attempt["coverage"])
	}

	claim := h.must("claim", ClaimIn{Attempt: A, Stamp: true, Rationale: "user: follow the handler change with tests"})
	if claim["coverage"] != "events" {
		t.Fatalf("claim coverage = %v, want events", claim["coverage"])
	}
	if claim["authorship"] != "agent (events)" {
		t.Fatalf("claim authorship = %v", claim["authorship"])
	}
	C := claim["claim"].(string)

	// Rationale: two entries, labelled by source — producer-supplied and
	// adapter-extracted (the run's final message), never composed text.
	node, err := h.repo.Graph.Get(context.Background(), C)
	if err != nil {
		t.Fatal(err)
	}
	rationale := node.Pred()["rationale"].([]any)
	if len(rationale) != 2 {
		t.Fatalf("rationale entries = %d, want 2 (producer + adapter)", len(rationale))
	}
	sources := map[string]string{}
	var adapterBlob digest.Digest
	for _, e := range rationale {
		entry := e.(map[string]any)
		src, _ := entry["source"].(string)
		sources[src] = src
		blob, _ := entry["blob"].(map[string]any)
		if entry["kind"] != "assertion" || blob == nil || blob["value"] == "" {
			t.Fatalf("rationale entry malformed: %v", entry)
		}
		if src == "adapter-extracted" {
			adapterBlob = digest.Digest{Kind: blob["kind"].(string), Value: blob["value"].(string)}
		}
	}
	if _, ok := sources["producer-supplied"]; !ok {
		t.Fatalf("no producer-supplied rationale entry: %v", rationale)
	}
	if _, ok := sources["adapter-extracted"]; !ok {
		t.Fatalf("no adapter-extracted rationale entry: %v", rationale)
	}
	// The adapter-extracted blob is the run's final assistant message,
	// verbatim — no jiv-composed summary.
	wantMeta := map[string]any{}
	if err := json.Unmarshal(fx.Metadata, &wantMeta); err != nil {
		t.Fatal(err)
	}
	blobBytes, err := h.repo.ReadEvidence(adapterBlob)
	if err != nil {
		t.Fatalf("ReadEvidence(adapter rationale): %v", err)
	}
	if string(blobBytes) != wantMeta["final_message"].(string) {
		t.Fatalf("adapter rationale = %q, want the run's final message %q", blobBytes, wantMeta["final_message"])
	}

	// Trace capture: the allowlisted event stream is persisted as evidence,
	// projected onto host.Event fields only. argv, stdout tails and reasoning
	// are dropped at the boundary and absent from the ledger (AC-4). The blob
	// lives in the evidence store by content address — no frozen surface
	// references it yet (QUESTIONS.md O4), so scan the store for it.
	entries, err := os.ReadDir(filepath.Join(h.repo.JivDir, "evidence"))
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	found := false
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(h.repo.JivDir, "evidence", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var candidate []map[string]any
		if json.Unmarshal(b, &candidate) == nil && len(candidate) > 0 {
			if _, ok := candidate[0]["seq"]; ok {
				raw, found = b, true
				break
			}
		}
	}
	if !found {
		t.Fatal("no persisted events evidence blob in the evidence store")
	}
	var projected []map[string]any
	if err := json.Unmarshal(raw, &projected); err != nil {
		t.Fatalf("events evidence is not a JSON event list: %v", err)
	}
	if len(projected) != 3 {
		t.Fatalf("events evidence holds %d events, want 3", len(projected))
	}
	for _, ev := range projected {
		for _, banned := range []string{"argv", "stdout_tail", "reasoning"} {
			if _, has := ev[banned]; has {
				t.Fatalf("ledger event evidence carries non-allowlisted field %q: %v", banned, ev)
			}
		}
		if ev["tool"] == "" || ev["at"] == "" || ev["action"] == "" {
			t.Fatalf("event lost allowlisted identity: %v", ev)
		}
	}
	// The claim statement itself never carries the dropped fields either.
	stmt := string(node.StatementJSON())
	for _, banned := range []string{"argv", "stdout_tail", "reasoning"} {
		if strings.Contains(stmt, banned) {
			t.Fatalf("claim statement mentions %q", banned)
		}
	}
}

// The product path (GitHub PR projection) supplies no events and no final
// message: coverage is tree-only at adopt AND claim, the rationale stays
// producer-supplied only, and no events evidence is recorded (AC-7).
func TestCodexGithubClaimTreeOnly(t *testing.T) {
	h := newHarness(t)
	codexVendor(t)
	fx := fixtureByName(t, "github-pr.json")

	I := h.must("intend", IntendIn{Goal: "land the PR projection change", Footprint: []string{"src/**"}})["intent"].(string)
	attempt := h.must("adopt", AdoptIn{Host: "codex-cloud", Locator: fx.Locator, Intent: I})
	A := attempt["attempt"].(string)
	if attempt["coverage"] != "tree-only" {
		t.Fatalf("adopt coverage = %v, want tree-only (the product path supplies no stream)", attempt["coverage"])
	}

	claim := h.must("claim", ClaimIn{Attempt: A, Stamp: true, Rationale: "user: reviewed the diff on GitHub"})
	if claim["coverage"] != "tree-only" {
		t.Fatalf("claim coverage = %v, want tree-only — never inherited events (AC-7)", claim["coverage"])
	}
	if claim["authorship"] != "unknown (tree-only)" {
		t.Fatalf("claim authorship = %v", claim["authorship"])
	}
	if _, has := claim["events_evidence"]; has {
		t.Fatalf("product-path claim recorded events evidence: %v", claim["events_evidence"])
	}
	C := claim["claim"].(string)
	node, err := h.repo.Graph.Get(context.Background(), C)
	if err != nil {
		t.Fatal(err)
	}
	rationale := node.Pred()["rationale"].([]any)
	if len(rationale) != 1 {
		t.Fatalf("rationale entries = %d, want 1 (producer only; the adapter supplies none)", len(rationale))
	}
	entry := rationale[0].(map[string]any)
	if entry["source"] != "producer-supplied" {
		t.Fatalf("rationale source = %v, want producer-supplied", entry["source"])
	}
}

// The adapter fails closed on malformed locators and unreachable vendors —
// adopt surfaces the named error, never a best-effort attempt node.
func TestCodexAdoptFailsClosed(t *testing.T) {
	h := newHarness(t)
	codexVendor(t)
	I := h.must("intend", IntendIn{Goal: "x", Footprint: []string{"src/**"}})["intent"].(string)

	for _, locator := range []string{
		"codex://sdk/acme/widget-repo/run_MISSING",
		"codex://github/acme/widget-repo/999",
		"codex://chatgpt/acme/widget-repo/x1",
		"codex://sdk/only-two-segments",
	} {
		if _, err := h.run("adopt", AdoptIn{Host: "codex-cloud", Locator: locator, Intent: I}); !errs.Is(err, "E_HOST_UNREACHABLE") {
			t.Fatalf("adopt(%s): %v, want E_HOST_UNREACHABLE", locator, err)
		}
	}

	// No vendor endpoint configured: unreachable, with the remediation named.
	t.Setenv("JIV_CODEX_ENDPOINT", "")
	_, err := h.run("adopt", AdoptIn{Host: "codex-cloud", Locator: "codex://sdk/acme/widget-repo/run_9dK3", Intent: I})
	if !errs.Is(err, "E_HOST_UNREACHABLE") || !strings.Contains(err.Error(), "JIV_CODEX_ENDPOINT") {
		t.Fatalf("adopt with no endpoint: %v", err)
	}
}
