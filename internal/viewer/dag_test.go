package viewer

// Tests for the WS7.3 DAG browser, written against the frozen read-API
// contract (contracts/viewer/read-api.md, §3 dag-page): the graph view is a
// composition of /v0/why calls — the anchor claim, then one call per visible
// sibling id the anchor's answer carried (§9.1: the registry has no list
// verb). States render as carried (Article I: ledger state, never git
// metadata); redacted siblings render as locked nodes and are never queried
// (§8.2). Fixtures under testdata/ are hand-authored to the frozen shapes;
// none is copied from implementation output.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	anchorClaim  = "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"
	lostSibling  = "sha256:5105510551055105510551055105510551055105510551055105510551055105"
	staleSibling = "sha256:57a157a157a157a157a157a157a157a157a157a157a157a157a157a157a157a1"
)

// renderPage runs a zero-argument page function and applies the FR-508 lint
// to the result (the WS7.2 render helper is typed to WhyAnswer pages).
func mustRender(t *testing.T, fn func() ([]byte, error)) string {
	t.Helper()
	b, err := fn()
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if err := lintPage(string(b)); err != nil {
		t.Fatalf("FR-508 lint: %v", err)
	}
	return string(b)
}

// recordingManifest serves the fixture double through ManifestHandler while
// recording every /v0/why target the composition queried.
func recordingManifest(t *testing.T, why map[string]string, compare string) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	targets := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v0/why" && r.Method == http.MethodPost {
			body, err := io.ReadAll(r.Body)
			if err == nil {
				r.Body = io.NopCloser(bytes.NewReader(body))
				var in struct {
					Target string `json:"target"`
				}
				if err := json.Unmarshal(body, &in); err == nil && in.Target != "" {
					mu.Lock()
					*targets = append(*targets, in.Target)
					mu.Unlock()
				}
			}
		}
		ManifestHandler(why, compare).ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, targets
}

// dagView composes the DAG for the given manifest and fails the test on any
// composition error.
func dagView(t *testing.T, why map[string]string) (DAGView, *[]string) {
	t.Helper()
	srv, targets := recordingManifest(t, why, "compare-siblings")
	c := &ReadClient{BaseURL: srv.URL, Token: "tok-dag", Budget: 100000, HTTP: srv.Client()}
	view, err := ComposeDAG(context.Background(), c, anchorClaim)
	if err != nil {
		t.Fatalf("ComposeDAG: %v", err)
	}
	return view, targets
}

// §3 dag-page: the composition issues one why call per visible sibling id
// from the anchor's siblings[], in answer order.
func TestComposeDAGWalksVisibleSiblings(t *testing.T) {
	view, targets := dagView(t, map[string]string{
		anchorClaim:  "why-claim-packet",
		lostSibling:  "why-dag-sibling-lost",
		staleSibling: "why-dag-sibling-stale",
	})

	want := []string{anchorClaim, lostSibling, staleSibling}
	got := *targets
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("composition queried %v, want %v", got, want)
	}
	if len(view.Siblings) != 2 {
		t.Fatalf("composition produced %d siblings, want 2", len(view.Siblings))
	}
	if view.Siblings[0].Ans == nil || view.Siblings[0].Ans.Out.Claim.State != "lost" {
		t.Errorf("lost sibling did not decode with its ledger state: %+v", view.Siblings[0])
	}
	if view.Siblings[1].Ans == nil || view.Siblings[1].Ans.Out.Claim.State != "stale" {
		t.Errorf("stale sibling did not decode with its ledger state: %+v", view.Siblings[1])
	}
}

// §8.2: a redacted sibling is never queried — per-node authorization is the
// ledger's decision, and querying to fetch content would walk around it. The
// sibling renders as a locked card carrying only the id and the redacted mark.
func TestDAGLockedSiblingNotQueried(t *testing.T) {
	view, targets := dagView(t, map[string]string{
		anchorClaim: "why-dag-anchor-locked",
		lostSibling: "why-dag-sibling-lost",
		// staleSibling deliberately absent: the anchor's answer marks it
		// redacted, so no why call may be issued for it.
	})

	got := *targets
	if len(got) != 2 || got[0] != anchorClaim || got[1] != lostSibling {
		t.Errorf("composition queried %v; the redacted sibling must not be queried", got)
	}
	if len(view.Siblings) != 2 {
		t.Fatalf("got %d siblings, want 2 (visible + redacted)", len(view.Siblings))
	}
	if view.Siblings[1].ID != staleSibling || !view.Siblings[1].Redacted || view.Siblings[1].Ans != nil {
		t.Errorf("redacted sibling did not stay locked: %+v", view.Siblings[1])
	}
}

// The graph page: intent → claims with ledger states as carried, the anchor's
// FR-508 verdict line, and one audit line per composed call (§8.3: the
// session is itself provenance-visible).
func TestDAGPageRendersGraph(t *testing.T) {
	view, _ := dagView(t, map[string]string{
		anchorClaim:  "why-claim-packet",
		lostSibling:  "why-dag-sibling-lost",
		staleSibling: "why-dag-sibling-stale",
	})
	page := mustRender(t, func() ([]byte, error) { return DAG(view) })

	for _, want := range []string{
		// Intent section: the anchor's intent, its state and id.
		"Stream-parse large CSV inputs without loading the whole file",
		"sha256:1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e",
		// Each claim card: id, state as carried, producer, coverage.
		anchorClaim, "admitted", "agent:claude-code",
		lostSibling, "lost", "agent:codex-cloud",
		staleSibling, "stale", "tree-only",
		// The anchor's admission line, verbatim (FR-508).
		"admitted under policy default@0 (tier gates)",
		// One audit entry per composed call.
		"sha256:4ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad14ad1",
		"sha256:4ad2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2a2",
		"sha256:4ad3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3a3",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("dag page missing %q", want)
		}
	}

	// Article I: the graph is ledger state — no git-metadata provenance.
	for _, banned := range []string{"git log", "blame", "authored by"} {
		if strings.Contains(page, banned) {
			t.Errorf("dag page derives state from git metadata: contains %q", banned)
		}
	}

	// Layout order: intent before the claims section.
	if iIntent := strings.Index(page, "jiv-dag-intent"); iIntent < 0 || iIntent > strings.Index(page, "jiv-dag-list") {
		t.Error("intent section does not precede the claims list")
	}
}

// FR-703 on the graph page: a redacted sibling renders as a locked card with
// the shape preserved — its position in the intent's claim list stays
// visible, the content is only the id and the redacted mark.
func TestDAGLockedCard(t *testing.T) {
	view, _ := dagView(t, map[string]string{
		anchorClaim: "why-dag-anchor-locked",
		lostSibling: "why-dag-sibling-lost",
	})
	page := mustRender(t, func() ([]byte, error) { return DAG(view) })

	if !strings.Contains(page, staleSibling) {
		t.Error("redacted sibling id missing from the dag page")
	}
	if !strings.Contains(page, "jiv-locked") {
		t.Error("redacted sibling not styled as locked")
	}
	for _, line := range strings.Split(page, "\n") {
		if strings.Contains(line, "jiv-locked") {
			for _, kind := range []string{"Claim", "Intent", "Receipt", "Admission"} {
				if strings.Contains(line, kind) {
					t.Errorf("locked card guesses a kind: %q in %q", kind, strings.TrimSpace(line))
				}
			}
			if strings.Contains(line, "lost") || strings.Contains(line, "stale") || strings.Contains(line, "admitted") {
				t.Errorf("locked card carries content, not just the id: %q", strings.TrimSpace(line))
			}
		}
	}
}

// §10: a sibling whose composed why fails renders the registry's teaching
// error fields on its card — never a silent absence.
func TestDAGSiblingErrorRendered(t *testing.T) {
	view, _ := dagView(t, map[string]string{
		anchorClaim: "why-claim-packet",
		// No sibling entries: both composed calls fail as the registry would.
	})
	if len(view.Siblings) != 2 {
		t.Fatalf("got %d siblings, want 2", len(view.Siblings))
	}
	for i, s := range view.Siblings {
		if s.Err == nil || s.Err.Code != "E_NOT_FOUND" {
			t.Errorf("sibling %d lost its teaching error: %+v", i, s)
		}
	}
	page := mustRender(t, func() ([]byte, error) { return DAG(view) })
	if !strings.Contains(page, "E_NOT_FOUND") {
		t.Error("dag page does not render the failed sibling's error code")
	}
}

// The anchor's own failure propagates as the typed ReadError (the caller
// asked for a DAG over an unknown claim; there is nothing to compose).
func TestComposeDAGAnchorErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(ManifestHandler(map[string]string{}, ""))
	defer srv.Close()
	c := &ReadClient{BaseURL: srv.URL, Token: "tok", Budget: 100000, HTTP: srv.Client()}
	_, err := ComposeDAG(context.Background(), c, anchorClaim)
	var re *ReadError
	if err == nil || !errors.As(err, &re) || re.Err.Code != "E_NOT_FOUND" {
		t.Fatalf("ComposeDAG on an unknown anchor: err = %v, want typed E_NOT_FOUND ReadError", err)
	}
}

// Position decode by form (§8.2): the redacted stub {id, redacted: true}
// keeps the node's id; the full object keeps its summary; unknown forms fail
// closed.
func TestDecodeWhyPositionsByForm(t *testing.T) {
	ans := mustDecode(t, "why-dag-anchor-locked.json")

	if len(ans.Siblings) != 2 {
		t.Fatalf("decoded %d sibling positions, want 2", len(ans.Siblings))
	}
	if ans.Siblings[0].ID != lostSibling || ans.Siblings[0].Redacted || ans.Siblings[0].State != "lost" {
		t.Errorf("visible sibling decoded wrong: %+v", ans.Siblings[0])
	}
	if ans.Siblings[1].ID != staleSibling || !ans.Siblings[1].Redacted || ans.Siblings[1].State != "" {
		t.Errorf("redacted sibling decoded wrong: %+v", ans.Siblings[1])
	}
	if ans.Claim == nil || ans.Claim.ID != anchorClaim || ans.Claim.Redacted {
		t.Errorf("claim position decoded wrong: %+v", ans.Claim)
	}
	if ans.Intent == nil || ans.Intent.ID != "sha256:1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e1e2e" || ans.Intent.Redacted {
		t.Errorf("intent position decoded wrong: %+v", ans.Intent)
	}
	if ans.Admission == nil || ans.Admission.ID != "sha256:ad1aad1aad1aad1aad1aad1aad1aad1aad1aad1aad1aad1aad1aad1aad1aad1a" {
		t.Errorf("admission position decoded wrong: %+v", ans.Admission)
	}
	if ans.Intent.Summary == nil || ans.Intent.Summary.Goal == "" {
		t.Error("intent summary lost through the by-form decode")
	}

	// Fail closed: the wire carries a form neither full nor stub.
	raw, err := json.Marshal(map[string]any{
		"record": "chain",
		"target": anchorClaim,
		"claim":  map[string]any{"id": anchorClaim, "redacted": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeWhy(raw); err == nil {
		t.Error("DecodeWhy accepted {id, redacted: false} — neither a full node nor a stub")
	}
}
