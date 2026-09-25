package viewer

// Tests for the WS7.3 sibling diff, written against the frozen read-API
// contract (contracts/viewer/read-api.md, §3 admit-reject-diff): the page
// renders exactly what /v0/compare returns (FR-704) — Article VI parity
// means no viewer-only comparison or judgment beyond the registry's answer.

import (
	"context"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"jiv.dev/jiv"
)

// compareView fetches the sibling diff for the standard three-claim set.
func compareView(t *testing.T, compareFixture string) CompareAnswer {
	t.Helper()
	srv := httptest.NewServer(ManifestHandler(map[string]string{
		anchorClaim:  "why-claim-packet",
		lostSibling:  "why-dag-sibling-lost",
		staleSibling: "why-dag-sibling-stale",
	}, compareFixture))
	defer srv.Close()
	c := &ReadClient{BaseURL: srv.URL, Token: "tok-diff", Budget: 100000, HTTP: srv.Client()}
	ans, err := c.Compare(context.Background(), []string{anchorClaim, lostSibling, staleSibling})
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	return ans
}

// TestDecodeComparePinsSDKShape pins the viewer's decode to the public SDK's
// CompareOutput: every field the registry emits must survive DecodeCompare
// unchanged.
func TestDecodeComparePinsSDKShape(t *testing.T) {
	raw, ok := fixture("compare-siblings.json")
	if !ok {
		t.Fatal("fixture compare-siblings.json missing")
	}
	ans, err := DecodeCompare(raw)
	if err != nil {
		t.Fatalf("DecodeCompare: %v", err)
	}

	want := jiv.CompareOutput{PerClaim: []jiv.CompareClaimOut{
		{
			Claim:    anchorClaim,
			State:    "admitted",
			Producer: "agent:claude-code",
			Paths:    []string{"src/parser/reader.py", "src/parser/reader_test.py"},
			Entities: []jiv.EntityOut{
				{Path: "src/parser/reader.py", Start: 12, End: 30, Added: 18, Removed: 4},
				{Path: "src/parser/reader_test.py", Start: 5, End: 6, Added: 2, Removed: 0},
			},
			ReceiptsByCheck: map[string]string{"unit-tests": "pass", "lint": "pass; evidence expired"},
			Cost:            intPtr(3),
			Rationale: []jiv.RationaleOut{
				{Kind: "assertion", Source: "producer-supplied", Blob: jiv.BlobRef{Kind: "sha256", Value: "e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4e5c4"}},
				{Kind: "assertion", Source: "adapter-extracted", Blob: jiv.BlobRef{Kind: "sha256", Value: "a11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11ea11e"}},
			},
		},
		{
			Claim:           lostSibling,
			State:           "lost",
			Producer:        "agent:codex-cloud",
			Paths:           []string{"src/parser/reader.py", "src/cli/serve.py"},
			Entities:        []jiv.EntityOut{{Path: "src/parser/reader.py", Start: 12, End: 26, Added: 14, Removed: 6}, {Path: "src/cli/serve.py", Start: 1, End: 1, Added: 0, Removed: 9}},
			ReceiptsByCheck: map[string]string{"unit-tests": "pass", "lint": "pass"},
			Cost:            intPtr(2),
			Rationale: []jiv.RationaleOut{
				{Kind: "assertion", Source: "producer-supplied", Blob: jiv.BlobRef{Kind: "sha256", Value: "c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5c0d5"}},
			},
		},
		{
			Claim:                       staleSibling,
			State:                       "stale",
			Producer:                    "agent:claude-code",
			Paths:                       []string{"src/parser/reader.py"},
			Entities:                    []jiv.EntityOut{},
			ReceiptsByCheck:             map[string]string{},
			Rationale:                   []jiv.RationaleOut{},
			EntitiesEmptyBecause:        "no line-level changes: the tree diff carries no text hunks (binary or metadata-only changes)",
			ReceiptsByCheckEmptyBecause: "no receipt attests this claim; run jiv verify sha256:57a157a157a157a157a157a157a157a157a157a157a157a157a157a157a157a1",
			RationaleEmptyBecause:       "the claim records no rationale; the producer gave none and the host supplies none (C-4)",
		},
	}}
	if !reflect.DeepEqual(ans.Out, want) {
		t.Errorf("decoded CompareOutput drifted from the SDK shape:\n got %+v\nwant %+v", ans.Out, want)
	}
}

// The diff page renders what compare produces, aligned by check id (FR-704):
// receipt states in per-claim order, entities with line ranges, cost,
// labelled rationale, and the empty-because notes verbatim.
func TestDiffPageRendersCompareParity(t *testing.T) {
	ans := compareView(t, "compare-siblings")
	page := mustRender(t, func() ([]byte, error) { return Diff(ans) })

	for _, want := range []string{
		// Compared claims: id, state as carried, producer.
		anchorClaim, "admitted", "agent:claude-code",
		lostSibling, "lost", "agent:codex-cloud",
		staleSibling, "stale",
		// Receipt states aligned by check id (first-seen order).
		"unit-tests", "lint", "pass; evidence expired",
		// Entities as line ranges, cost where reported.
		"src/parser/reader.py", "src/cli/serve.py",
		// Rationale entries labelled by source, never composed by jiv.
		"producer-supplied", "adapter-extracted",
		// The empty-because notes, verbatim (§3).
		"no line-level changes: the tree diff carries no text hunks (binary or metadata-only changes)",
		"no receipt attests this claim; run jiv verify sha256:57a157a157a157a157a157a157a157a157a157a157a157a157a157a157a157a1",
		"the claim records no rationale; the producer gave none and the host supplies none (C-4)",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("diff page missing %q", want)
		}
	}

	// The receipt alignment table orders cells by the compared claims' order;
	// check ids sort deterministically (ReceiptsByCheck is a decoded map).
	rows := alignReceiptRows(ans.Out)
	if len(rows) != 2 {
		t.Fatalf("got %d check rows, want 2 (lint, unit-tests)", len(rows))
	}
	if rows[0].Check != "lint" || rows[0].Cells[0] != "pass; evidence expired" || rows[0].Cells[1] != "pass" || rows[0].Cells[2] != "" {
		t.Errorf("lint row misaligned: %+v", rows[0])
	}
	if rows[1].Check != "unit-tests" || rows[1].Cells[0] != "pass" || rows[1].Cells[1] != "pass" || rows[1].Cells[2] != "" {
		t.Errorf("unit-tests row misaligned: %+v", rows[1])
	}

	// Article VI parity: the page adds no judgment of its own.
	for _, banned := range []string{"winner", "recommended", "better", "git log"} {
		if strings.Contains(page, banned) {
			t.Errorf("diff page adds a viewer-only judgment: contains %q", banned)
		}
	}
}

// A claim whose receipts_by_check is empty renders the empty-because note
// instead of a bare, wordless absence (§3 honesty).
func TestDiffPageEmptyBecauseOnly(t *testing.T) {
	ans := compareView(t, "compare-siblings")
	if got := len(ans.Out.PerClaim[2].ReceiptsByCheck); got != 0 {
		t.Fatalf("fixture drift: stale claim carries %d receipts", got)
	}
	page := mustRender(t, func() ([]byte, error) { return Diff(ans) })
	if !strings.Contains(page, "no receipt attests this claim") {
		t.Error("empty receipts_by_check rendered without its why-note")
	}
}

// §10: a failed compare renders the registry's teaching error fields —
// E_TREE_EXPIRED names the tree and the honest recovery (why still answers).
func TestDiffErrorPage(t *testing.T) {
	srv := httptest.NewServer(ManifestHandler(map[string]string{}, "error-e-tree-expired"))
	defer srv.Close()
	c := &ReadClient{BaseURL: srv.URL, Token: "tok", Budget: 100000, HTTP: srv.Client()}
	_, err := c.Compare(context.Background(), []string{anchorClaim, lostSibling})
	var re *ReadError
	if err == nil {
		t.Fatal("Compare over an expired tree: want E_TREE_EXPIRED")
	}
	if !errors.As(err, &re) {
		t.Fatalf("err = %v, want typed ReadError", err)
	}
	page := mustRender(t, func() ([]byte, error) { return DiffError(&re.Err) })
	for _, want := range []string{
		"E_TREE_EXPIRED",
		// The message's apostrophe is HTML-escaped in the rendered page;
		// assert the span that survives escaping.
		"candidate tree is no longer in the content store",
		"its claim ref expired or was swept; the claim record still exists and why answers from it",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("diff error page missing %q", want)
		}
	}
}

// The stub double answers /v0/compare with the named fixture and the status
// the registry would use.
func TestDoubleServesCompare(t *testing.T) {
	srv := httptest.NewServer(ManifestHandler(map[string]string{}, "compare-siblings"))
	defer srv.Close()
	c := &ReadClient{BaseURL: srv.URL, Token: "tok", Budget: 100000, HTTP: srv.Client()}
	ans, err := c.Compare(context.Background(), []string{anchorClaim, lostSibling})
	if err != nil {
		t.Fatalf("Compare through the manifest double: %v", err)
	}
	if len(ans.Out.PerClaim) != 3 {
		t.Errorf("compare double served %d claims, want 3", len(ans.Out.PerClaim))
	}
}

func intPtr(n int) *int { return &n }
