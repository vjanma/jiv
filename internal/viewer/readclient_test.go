package viewer

// Tests for the fixture double and the read client (contract §10): the
// double stands in for the WS6 HTTP server until it exists, and the client
// is the only path the pages take to reach a read response.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestDoubleServesFrozenShapes(t *testing.T) {
	h := DoubleHandler()
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := srv.Client().Post(srv.URL+"/v0/why?fixture=why-claim-packet", "application/json", strings.NewReader(`{"target":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("double status %d", resp.StatusCode)
	}
	ans, err := DecodeWhy(readAll(t, resp.Body))
	if err != nil {
		t.Fatalf("double response is not a decodable /v0/why body: %v", err)
	}
	if ans.Out.Admission == nil || ans.Out.Claim == nil {
		t.Fatal("packet fixture lost its packet sections through the double")
	}
}

func TestDoubleGuardsRouteAndMethod(t *testing.T) {
	srv := httptest.NewServer(DoubleHandler())
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL + "/v0/why?fixture=why-claim-packet") // GET, not POST
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET /v0/why: got %d, want 405", resp.StatusCode)
	}

	resp, err = srv.Client().Post(srv.URL+"/v0/claim", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown path: got %d, want 404", resp.StatusCode)
	}

	resp, err = srv.Client().Post(srv.URL+"/v0/why?fixture=nope", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown fixture: got %d, want 404", resp.StatusCode)
	}
}

// The double serves error fixtures as the registry would: a failed /v0/why
// is a non-2xx response carrying the teaching-error shape (§10).
func TestDoubleServesErrorsAsStatus(t *testing.T) {
	srv := httptest.NewServer(DoubleHandler())
	defer srv.Close()

	resp, err := srv.Client().Post(srv.URL+"/v0/why?fixture=error-e-not-found", "application/json", strings.NewReader(`{"target":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("error fixture status: got %d, want 404", resp.StatusCode)
	}
}

func TestReadClientAgainstDouble(t *testing.T) {
	var mu sync.Mutex
	var got *http.Request
	var body []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r
		body = readAll(t, r.Body)
		mu.Unlock()
		DoubleHandler().ServeHTTP(w, r)
	}))
	defer srv.Close()

	c := &ReadClient{BaseURL: srv.URL, Token: "tok-abc", Budget: 2000, HTTP: srv.Client()}
	ans, err := c.Why(context.Background(), "sha256:"+strings.Repeat("c1a1", 16))
	if err != nil {
		t.Fatalf("Why: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if got.Method != http.MethodPost || got.URL.Path != "/v0/why" {
		t.Errorf("client called %s %s, want POST /v0/why", got.Method, got.URL.Path)
	}
	if got.URL.Query().Get("budget") != "2000" {
		t.Errorf("client did not send the budget query parameter (contract §10): %s", got.URL.RawQuery)
	}
	if got.Header.Get("Authorization") != "Bearer tok-abc" {
		t.Errorf("client sent Authorization %q, want Bearer token", got.Header.Get("Authorization"))
	}
	if !strings.Contains(string(body), `"target"`) {
		t.Errorf("client request body not a WhyIn shape: %s", body)
	}

	// End to end: the double's response decodes and renders as a packet page.
	page, err := ClaimPacket(ans)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "admitted under policy default@0 (tier gates)") {
		t.Error("page rendered through the double lost the FR-508 verdict text")
	}
	if err := lintPage(string(page)); err != nil {
		t.Fatalf("FR-508 lint: %v", err)
	}
}

func TestReadClientSurfacesTeachingError(t *testing.T) {
	// Wrap the double so the /v0/why endpoint fails the way the registry
	// would: 404 with the teaching-error shape.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		q.Set("fixture", "error-e-not-found")
		r.URL.RawQuery = q.Encode()
		DoubleHandler().ServeHTTP(w, r)
	}))
	defer srv.Close()

	c := &ReadClient{BaseURL: srv.URL, Token: "tok", Budget: 0, HTTP: srv.Client()}
	_, err := c.Why(context.Background(), "sha256:dead")
	var re *ReadError
	if err == nil {
		t.Fatal("expected a typed ReadError from a non-2xx response")
	}
	re, ok := err.(*ReadError)
	if !ok {
		t.Fatalf("error is %T, want *ReadError (typed errors preserve code/what_failed/why/example)", err)
	}
	if re.Err.Code != "E_NOT_FOUND" {
		t.Errorf("error code %q, want E_NOT_FOUND", re.Err.Code)
	}
	if re.Err.Message == "" {
		t.Error("error lost its message field")
	}
}

func TestWhyAnswerFromResponseShape(t *testing.T) {
	// The steering decode: omitted + how survive the response boundary.
	ans := mustDecode(t, "why-steered.json")
	if ans.Steering == nil {
		t.Fatal("_steering not decoded")
	}
	if got := strings.Join(ans.Steering.Omitted, ","); got != "receipts,siblings,chain" {
		t.Errorf("steering omitted list wrong: %q", got)
	}
	if !strings.Contains(ans.Steering.How, "--budget") {
		t.Errorf("steering how wrong: %q", ans.Steering.How)
	}
}

func readAll(t *testing.T, r io.Reader) []byte {
	t.Helper()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
