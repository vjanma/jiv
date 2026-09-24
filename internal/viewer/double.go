package viewer

// The fixture double stands in for the WS6 HTTP server while it does not
// exist (viewer contract §1): same routes, same frozen shapes, hand-authored
// fixture data only. It is a test double — never a data source for real
// pages outside tests and the preview harness.

import (
	"net/http"
	"strings"
)

// DoubleHandler serves the frozen read endpoints from the testdata fixtures.
// The fixture name arrives as the `fixture` query parameter; the error-*
// fixtures are served with the status the registry would use (404 for
// E_NOT_FOUND).
func DoubleHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v0/why" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusMethodNotAllowed)
			_, _ = w.Write([]byte(`{"code":"E_METHOD","message":"POST /v0/why only"}`))
			return
		}
		name := r.URL.Query().Get("fixture")
		if name == "" {
			name = "why-claim-packet"
		}
		raw, ok := fixture(name)
		if !ok {
			http.NotFound(w, r)
			return
		}
		status := http.StatusOK
		if strings.HasPrefix(name, "error-") {
			status = http.StatusNotFound
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(raw)
	})
}
