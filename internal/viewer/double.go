package viewer

// The fixture double stands in for the WS6 HTTP server while it does not
// exist (viewer contract §1): same routes, same frozen shapes, hand-authored
// fixture data only. It is a test double — never a data source for real
// pages outside tests and the preview harness.

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"jiv.dev/jiv"
)

// errorStatus maps the teaching-error codes the double serves to the HTTP
// status the registry would use for them.
var errorStatus = map[string]int{
	"E_NOT_FOUND":       http.StatusNotFound,
	"E_TREE_EXPIRED":    http.StatusConflict,
	"E_NOT_IMPLEMENTED": http.StatusNotImplemented,
}

// readDoubles routes the read endpoints. The why manifest maps why targets
// (claim ids) to fixture names for composed views; a target outside the
// manifest answers as the registry would — the E_NOT_FOUND teaching error —
// so a composed view renders the real failure shape (§3 dag-page).
type readDoubles struct {
	why     map[string]string
	defWhy  string
	compare string
}

// whyFor pins a fixture onto a why call from the body's target. A
// manifest routes by target; a target outside it answers as the registry
// would — the E_NOT_FOUND teaching error — so a composed view renders the
// real failure shape (§3 dag-page). Without a manifest the default
// fixture stands when one is configured; a manifest server with nothing
// configured has no why answer at all, so every lookup misses.
func (d readDoubles) whyFor(r *http.Request) string {
	if len(d.why) > 0 {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return "error-e-not-found"
		}
		var in jiv.WhyInput
		if json.Unmarshal(body, &in) != nil {
			return "error-e-not-found"
		}
		if name, ok := d.why[in.Target]; ok {
			return name
		}
		return "error-e-not-found"
	}
	if d.defWhy == "" {
		return "error-e-not-found"
	}
	return ""
}

func (d readDoubles) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v0/why":
			if r.Method == http.MethodPost {
				if name := d.whyFor(r); name != "" {
					q := r.URL.Query()
					// An explicit fixture pin (preview harness, wire tests)
					// wins over manifest resolution — the manifest only
					// exists to route composed views by target.
					if q.Get("fixture") == "" {
						q.Set("fixture", name)
						r.URL.RawQuery = q.Encode()
					}
				}
			}
			serveRead(w, r, d.defWhy)
		case "/v0/compare":
			serveRead(w, r, d.compare)
		default:
			http.NotFound(w, r)
		}
	})
}

// serveRead serves the named fixture with the status the registry would
// use; error-* fixtures decode their code for the status mapping.
func serveRead(w http.ResponseWriter, r *http.Request, def string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"code":"E_METHOD","message":"POST read endpoints only"}`))
		return
	}
	name := r.URL.Query().Get("fixture")
	if name == "" {
		name = def
	}
	if name == "" {
		http.NotFound(w, r)
		return
	}
	raw, ok := fixture(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	status := http.StatusOK
	if strings.HasPrefix(name, "error-") {
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &e)
		status = http.StatusBadRequest
		if s, ok := errorStatus[e.Code]; ok {
			status = s
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

// DoubleHandler serves the frozen read endpoints from the testdata fixtures:
// every why call reads why-claim-packet unless the `fixture` query parameter
// names another; /v0/compare needs a named fixture (there is no default
// compare output).
func DoubleHandler() http.Handler {
	return readDoubles{defWhy: "why-claim-packet"}.Handler()
}

// ManifestHandler routes composed reads by target: a /v0/why POST looks the
// body's target up in the manifest (claim id → fixture name); /v0/compare
// serves the named compare fixture (empty = not served).
func ManifestHandler(why map[string]string, compare string) http.Handler {
	return readDoubles{why: why, compare: compare}.Handler()
}
