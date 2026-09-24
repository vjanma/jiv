// Viewer read-API contract parity (WS7.1, contracts-v0.3).
//
// contracts/viewer/read-api.md maps every web-viewer query family onto the frozen
// registry (Article VI parity: the viewer gains no endpoint or shape the CLI lacks).
// The mapping is a fenced YAML block (x-jiv-query-map) inside the markdown, and this
// test is its enforcer, in the same spirit as the OpenAPI and CLI parity tests:
//
//   - every mapped endpoint exists in the frozen http/openapi.yaml and its post
//     operation carries the named operationId;
//   - every mapped endpoint is one of the read-only pair /v0/why, /v0/compare —
//     mapping a viewer query onto a mutating verb is the drift this file exists to
//     prevent (read-api.md §2);
//   - every mapped operation is a live registered verb (action.Names()), so the
//     viewer's surface stays pinned to live code, not prose;
//   - every referenced shape is a frozen OpenAPI component schema;
//   - the five query families of BUILD-PLAN §4 are covered exactly, with the
//     composition flags (verdict-list and dag-page are compositions of why calls)
//     pinned per read-api.md §9.1.
package contracts

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"jiv.dev/jiv/internal/action"
)

const viewerReadAPIPath = "contracts/viewer/read-api.md"

type viewerQueryMapEntry struct {
	Query     string   `yaml:"query"`
	Endpoint  string   `yaml:"endpoint"`
	Operation string   `yaml:"operation"`
	Composed  bool     `yaml:"composed"`
	Spec      string   `yaml:"spec"`
	Shapes    []string `yaml:"shapes"`
}

type viewerReadAPIDoc struct {
	QueryMap []viewerQueryMapEntry `yaml:"x-jiv-query-map"`
}

// extractQueryMap parses the single fenced ```yaml block carrying
// x-jiv-query-map from the viewer read-API contract markdown.
func extractQueryMap(t *testing.T) []viewerQueryMapEntry {
	t.Helper()
	lines := strings.Split(mustRead(t, viewerReadAPIPath), "\n")
	for i := 0; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "```yaml" {
			continue
		}
		var block []string
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "```" {
				if !strings.Contains(strings.Join(block, "\n"), "x-jiv-query-map:") {
					break // a different yaml block; keep scanning
				}
				var doc viewerReadAPIDoc
				if err := yaml.Unmarshal([]byte(strings.Join(block, "\n")), &doc); err != nil {
					t.Fatalf("%s: parse x-jiv-query-map block: %v", viewerReadAPIPath, err)
				}
				return doc.QueryMap
			}
			block = append(block, lines[j])
		}
	}
	t.Fatalf("%s: no fenced yaml x-jiv-query-map block found — the contract's query map moved; update the extractor", viewerReadAPIPath)
	return nil
}

// TestViewerReadAPIContractParity enforces the viewer read-API contract against the
// frozen OpenAPI and the live action registry.
func TestViewerReadAPIContractParity(t *testing.T) {
	queries := extractQueryMap(t)
	if len(queries) == 0 {
		t.Fatalf("%s: the x-jiv-query-map block is empty", viewerReadAPIPath)
	}

	// Exactly the five query families of BUILD-PLAN §4 (contracts/viewer/read-api.md):
	// none missing, none invented.
	wantFamilies := []string{"why-chain", "claim-packet", "verdict-list", "dag-page", "admit-reject-diff"}
	want := map[string]bool{}
	for _, q := range wantFamilies {
		want[q] = true
	}
	got := map[string]viewerQueryMapEntry{}
	for _, q := range queries {
		if _, dup := got[q.Query]; dup {
			t.Errorf("query family %q appears twice in the map", q.Query)
		}
		got[q.Query] = q
	}
	for _, q := range wantFamilies {
		if _, ok := got[q]; !ok {
			t.Errorf("viewer query family %q is missing from the map (BUILD-PLAN §4 row %s)", q, viewerReadAPIPath)
		}
	}
	for q := range got {
		if !want[q] {
			t.Errorf("query family %q is not one of the five BUILD-PLAN §4 families; adding one is a plan change, not a contract edit", q)
		}
	}

	doc := decodeYAML(t, openAPIPath)
	paths := asMap(t, doc["paths"], "paths")
	schemas := asMap(t, asMap(t, doc["components"], "components")["schemas"], "components.schemas")

	registered := map[string]bool{}
	for _, n := range action.Names() {
		registered[n] = true
	}

	// The read-only allowlist (read-api.md §2): the viewer's entire registry surface.
	readOnly := map[string]bool{"/v0/why": true, "/v0/compare": true}

	// Composition flags pinned per §9.1: verdict-list and dag-page are compositions
	// of why calls; the other three are single-endpoint queries.
	wantComposed := map[string]bool{
		"why-chain": false, "claim-packet": false, "verdict-list": true,
		"dag-page": true, "admit-reject-diff": false,
	}

	for _, q := range queries {
		q := q
		t.Run("query/"+q.Query, func(t *testing.T) {
			if q.Endpoint == "" || q.Operation == "" {
				t.Fatalf("query %q: endpoint and operation must both be set", q.Query)
			}
			if q.Spec == "" {
				t.Errorf("query %q: spec field must cite its Draft 0.2 anchors (the contract cites spec ids, per contracts/README.md)", q.Query)
			}

			// Read-only rule: no mutating verb, no viewer-only endpoint (Article VI).
			if !strings.HasPrefix(q.Endpoint, "/v0/") {
				t.Errorf("query %q: endpoint %q is not a registry path", q.Query, q.Endpoint)
			}
			if !readOnly[q.Endpoint] {
				t.Errorf("query %q maps %q — outside the read-only allowlist {/v0/why, /v0/compare}; the viewer must never call a mutating verb (read-api.md §2, Article VI)", q.Query, q.Endpoint)
			}

			// The endpoint exists in the frozen OpenAPI with the named operationId.
			op := postOperation(t, paths, q.Endpoint)
			if op["operationId"] != q.Operation {
				t.Errorf("query %q: %s operationId = %v, contract says %q", q.Query, q.Endpoint, op["operationId"], q.Operation)
			}

			// Live-registry pin: the operation is a registered verb today.
			if !registered[q.Operation] {
				t.Errorf("query %q: operation %q is not in action.Names(); the viewer's surface is pinned to the live registry, not prose", q.Query, q.Operation)
			}

			// Shapes are frozen OpenAPI component schemas.
			if len(q.Shapes) == 0 {
				t.Errorf("query %q: shapes must name the response schemas the page renders", q.Query)
			}
			for _, s := range q.Shapes {
				if _, ok := schemas[s]; !ok {
					t.Errorf("query %q: shape %q is not a component schema of the frozen openapi.yaml", q.Query, s)
				}
			}

			// Composition flags.
			if composed, known := wantComposed[q.Query]; known && q.Composed != composed {
				t.Errorf("query %q: composed = %v, want %v (read-api.md §9.1)", q.Query, q.Composed, composed)
			}
		})
	}
}
