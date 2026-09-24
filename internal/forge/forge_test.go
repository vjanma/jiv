// Tests for the forge status-check contract (FR-505, Draft 0.2 lines 717-721)
// and its delivery as GitHub check runs. The ledger behind the check is the
// Backend seam; tests double it because the real ledger server arrives with
// WS6. The GitHub side is exercised only against recorded doubles — never
// live GitHub.
package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jiv.dev/jiv/contracts-provisional/githubfake"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/verbs"
)

const (
	testClaimID = "claim-1"
	testHead    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testMerge   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testTree    = "1111111111111111111111111111111111111111"
	otherTree   = "2222222222222222222222222222222222222222"
	testToken   = "good-bearer"
)

// fakeGit stands in for the forge repo's git facts.
type fakeGit struct {
	msgs  map[string]string
	trees map[string]digest.Digest
}

func (f *fakeGit) CommitMessage(sha string) (string, error) {
	if m, ok := f.msgs[sha]; ok {
		return m, nil
	}
	return "", errs.New("E_NOT_FOUND", "no such commit", sha, "the revision does not exist in this repository", "")
}

func (f *fakeGit) TreeOf(sha string) (digest.Digest, error) {
	if t, ok := f.trees[sha]; ok {
		return t, nil
	}
	return digest.Digest{}, errs.New("E_NOT_FOUND", "cannot resolve tree", sha, "the revision does not exist in this repository", "")
}

// fakeBackend is the double for the WS6 ledger server.
type fakeBackend struct {
	claims  map[string]ClaimView
	evals   map[string]Evaluation
	evalErr error
}

func (f *fakeBackend) Claim(_ context.Context, id string) (ClaimView, error) {
	if c, ok := f.claims[id]; ok {
		return c, nil
	}
	return ClaimView{}, errs.New("E_NOT_FOUND", "no such claim", id, "the ledger has no claim with this id", "jiv why <claim>")
}

func (f *fakeBackend) Evaluate(_ context.Context, _ CheckRequest, _ ClaimView) (Evaluation, error) {
	if f.evalErr != nil {
		return Evaluation{}, f.evalErr
	}
	if e, ok := f.evals[testClaimID]; ok {
		return e, nil
	}
	return Evaluation{}, errs.New("E_INTERNAL", "no evaluation staged", "", "", "")
}

func testTrees() *fakeGit {
	return &fakeGit{
		msgs: map[string]string{
			testHead:  "make the parser streaming\n\nJiv-Claim: " + testClaimID + "\n",
			testMerge: "merge pull request\n",
		},
		trees: map[string]digest.Digest{testHead: {Kind: digest.KindGitTreeSHA1, Value: testTree}},
	}
}

func admitEval() Evaluation {
	return Evaluation{
		Decision:  "admit",
		Policy:    verbs.PolicyRef{Name: "default", Version: 1, Tier: "standard"},
		Unmet:     []string{},
		Satisfied: 5,
		Required:  5,
	}
}

func denyEval() Evaluation {
	return Evaluation{
		Decision: "deny",
		Policy:   verbs.PolicyRef{Name: "default", Version: 1, Tier: "standard"},
		Unmet:    []string{"require_check format: no receipt", "require_check typecheck: receipt r1 is fail"},
	}
}

func routeEval() Evaluation {
	return Evaluation{
		Decision:  "route",
		Policy:    verbs.PolicyRef{Name: "default", Version: 1, Tier: "payments"},
		Route:     "payments-lead",
		Satisfied: 3,
		Required:  3,
	}
}

func defaultBackend() *fakeBackend {
	return &fakeBackend{
		claims: map[string]ClaimView{testClaimID: {ID: testClaimID, CandidateTree: digest.Digest{Kind: digest.KindGitTreeSHA1, Value: testTree}}},
		evals:  map[string]Evaluation{testClaimID: admitEval()},
	}
}

// newTestServer wires a Server over the fakes with a fixed bearer token.
func newTestServer(b *fakeBackend, g *fakeGit) *Server {
	if b == nil {
		b = defaultBackend()
	}
	if g == nil {
		g = testTrees()
	}
	return NewServer(b, g, func(_ context.Context, tok string) error {
		if tok == testToken {
			return nil
		}
		return errs.New("E_UNAUTHORIZED", "unknown bearer token", tok, "tokens are minted by jiv auth (WS3)", "")
	})
}

func testServerWithEval(ev Evaluation) *Server {
	b := defaultBackend()
	b.evals = map[string]Evaluation{testClaimID: ev}
	return newTestServer(b, nil)
}

func checkRequestBody(event string) string {
	return fmt.Sprintf(`{"repo":"owner/repo","ref":"refs/heads/pr-7","head_commit":%q,"durable_ref":"refs/heads/main","event":%q}`,
		testHead, event)
}

func checkRequestOf(event string) CheckRequest {
	return CheckRequest{
		Repo:       "owner/repo",
		Ref:        "refs/heads/pr-7",
		HeadCommit: testHead,
		DurableRef: "refs/heads/main",
		Event:      event,
	}
}

// postCheck drives the handler end to end and returns the status plus the
// decoded body as a generic map (asserts on the wire, not the struct).
func postCheck(t *testing.T, srv *Server, body, token string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v0/check", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON: %v\n%s", err, w.Body.String())
	}
	return w, out
}

// mustResponse round-trips the decoded wire body back into a CheckResponse,
// so delivery tests assert on exactly what the endpoint emitted.
func mustResponse(t *testing.T, body map[string]any) CheckResponse {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("re-marshal: %v", err)
	}
	var r CheckResponse
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatalf("round-trip: %v", err)
	}
	return r
}

// recordingClient is the in-process double for the ChecksClient seam.
type recordingClient struct {
	inputs []CheckRunInput
	repos  []string
}

func (c *recordingClient) CreateCheckRun(_ context.Context, repo string, in CheckRunInput) error {
	c.inputs = append(c.inputs, in)
	c.repos = append(c.repos, repo)
	return nil
}

// TestCheckAllFourEventsDeliverCheckRuns walks every PR event through the
// whole surface: POST /v0/check, the decision mapping, and delivery of one
// check run per event carrying the summary as its title (FR-505).
func TestCheckAllFourEventsDeliverCheckRuns(t *testing.T) {
	for _, ev := range []string{EventPush, EventPROpened, EventPRSynchronized, EventMerged} {
		t.Run(ev, func(t *testing.T) {
			srv := newTestServer(nil, nil)
			w, body := postCheck(t, srv, checkRequestBody(ev), testToken)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
			if got := body["state"]; got != StateSuccess {
				t.Fatalf("state = %v, want %q", got, StateSuccess)
			}
			client := &recordingClient{}
			in := Deliver(checkRequestOf(ev), mustResponse(t, body))
			if err := client.CreateCheckRun(context.Background(), "owner/repo", in); err != nil {
				t.Fatalf("CreateCheckRun: %v", err)
			}
			if len(client.inputs) != 1 {
				t.Fatalf("delivered %d check runs, want 1", len(client.inputs))
			}
			if client.inputs[0].Name != CheckName {
				t.Fatalf("check run name %q, want the stable context %q (branch protection keys on it)", client.inputs[0].Name, CheckName)
			}
			if client.inputs[0].Output.Title != body["summary"] {
				t.Fatalf("check run output.title %q, want the response summary %q (spec line 721)", client.inputs[0].Output.Title, body["summary"])
			}
		})
	}
}

// TestCheckMergedTargetsMergeCommit pins the merged-event delivery rule: the
// check run lands on the merge commit when one is given, else on the head.
func TestCheckMergedTargetsMergeCommit(t *testing.T) {
	req := checkRequestOf(EventMerged)
	req.MergeCommit = testMerge
	if got := Deliver(req, CheckResponse{State: StateSuccess, Summary: "s"}).HeadSHA; got != testMerge {
		t.Fatalf("HeadSHA = %q, want merge commit %q", got, testMerge)
	}
	req.MergeCommit = ""
	if got := Deliver(req, CheckResponse{State: StateSuccess, Summary: "s"}).HeadSHA; got != testHead {
		t.Fatalf("HeadSHA = %q, want head commit %q when merge_commit is empty", got, testHead)
	}
	if got := Deliver(checkRequestOf(EventPush), CheckResponse{State: StateSuccess, Summary: "s"}).HeadSHA; got != testHead {
		t.Fatalf("HeadSHA = %q, want head commit for push", got)
	}
}

// TestCheckUnknownEventRejected pins the closed event enum (fail closed).
func TestCheckUnknownEventRejected(t *testing.T) {
	srv := newTestServer(nil, nil)
	body := strings.Replace(checkRequestBody(EventPush), `"event":"push"`, `"event":"pr_closed"`, 1)
	w, m := postCheck(t, srv, body, testToken)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if got := m["code"]; got != "E_SCHEMA" {
		t.Fatalf("code = %v, want E_SCHEMA", got)
	}
}

// TestCheckAdmitSummaryIsFR508Wording pins FR-508's required text.
func TestCheckAdmitSummaryIsFR508Wording(t *testing.T) {
	srv := testServerWithEval(admitEval())
	resp, err := srv.Check(context.Background(), checkRequestOf(EventPush))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if resp.State != StateSuccess {
		t.Fatalf("state = %q, want %q", resp.State, StateSuccess)
	}
	want := "admitted under policy default@1"
	if !strings.Contains(resp.Summary, want) {
		t.Fatalf("summary %q does not contain %q (FR-508)", resp.Summary, want)
	}
	if resp.Policy == nil || resp.Policy.Name != "default" || resp.Policy.Version != 1 || resp.Policy.Tier != "standard" {
		t.Fatalf("policy = %+v, want {default 1 standard}", resp.Policy)
	}
	if resp.Unmet == nil {
		t.Fatal("unmet must always be a list, never null")
	}
	if resp.Route != nil {
		t.Fatalf("route = %+v, want nil on admit", resp.Route)
	}
}

// TestCheckDenyNamesUnmetRules pins FR-503's deny shape and the check-run
// output carrying the named rules.
func TestCheckDenyNamesUnmetRules(t *testing.T) {
	ev := denyEval()
	srv := testServerWithEval(ev)
	resp, err := srv.Check(context.Background(), checkRequestOf(EventPush))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if resp.State != StateFailure {
		t.Fatalf("state = %q, want %q", resp.State, StateFailure)
	}
	for _, u := range ev.Unmet {
		if !strings.Contains(resp.Summary, u) {
			t.Fatalf("summary %q does not name unmet rule %q", resp.Summary, u)
		}
	}
	if !strings.Contains(resp.Summary, "denied under policy default@1") {
		t.Fatalf("summary %q does not name the policy (FR-508)", resp.Summary)
	}
	if len(resp.Unmet) != 2 {
		t.Fatalf("unmet = %v, want the two named rules", resp.Unmet)
	}
	in := Deliver(checkRequestOf(EventPush), resp)
	if !strings.Contains(in.Output.Summary, ev.Unmet[0]) || !strings.Contains(in.Output.Summary, ev.Unmet[1]) {
		t.Fatalf("check run output %q does not list the unmet rules", in.Output.Summary)
	}
}

// TestCheckRouteCarriesHumanRoute pins FR-503's route-to-human on the
// pending state: the response names the role and the delivered check run
// stays in progress with no conclusion.
func TestCheckRouteCarriesHumanRoute(t *testing.T) {
	srv := testServerWithEval(routeEval())
	resp, err := srv.Check(context.Background(), checkRequestOf(EventPRSynchronized))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if resp.State != StatePending {
		t.Fatalf("state = %q, want %q", resp.State, StatePending)
	}
	if resp.Route == nil || resp.Route.Role != "payments-lead" {
		t.Fatalf("route = %+v, want {payments-lead}", resp.Route)
	}
	if !strings.Contains(resp.Summary, "requires approval by role payments-lead") {
		t.Fatalf("summary %q does not name the human route", resp.Summary)
	}
	in := Deliver(checkRequestOf(EventPRSynchronized), resp)
	if in.Status != "in_progress" || in.Conclusion != "" {
		t.Fatalf("pending delivered as status=%q conclusion=%q; want in_progress with no conclusion", in.Status, in.Conclusion)
	}
	if !strings.Contains(in.Output.Summary, "payments-lead") {
		t.Fatalf("check run output %q does not carry the human route", in.Output.Summary)
	}
}

// TestCheckTreeMismatchFailure pins the admission protocol's step-2 check:
// the head commit's tree must equal the claim's candidate tree.
func TestCheckTreeMismatchFailure(t *testing.T) {
	g := testTrees()
	g.trees[testHead] = digest.Digest{Kind: digest.KindGitTreeSHA1, Value: otherTree}
	srv := newTestServer(defaultBackend(), g)
	resp, err := srv.Check(context.Background(), checkRequestOf(EventPush))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if resp.State != StateFailure {
		t.Fatalf("state = %q, want failure", resp.State)
	}
	if !strings.Contains(resp.Summary, "E_TREE_MISMATCH") {
		t.Fatalf("summary %q does not name E_TREE_MISMATCH", resp.Summary)
	}
}

// TestCheckNoTrailerFailure pins failure for a commit without the claim trailer.
func TestCheckNoTrailerFailure(t *testing.T) {
	g := testTrees()
	g.msgs[testHead] = "no trailer here\n"
	srv := newTestServer(nil, g)
	resp, err := srv.Check(context.Background(), checkRequestOf(EventPush))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if resp.State != StateFailure || !strings.Contains(resp.Summary, "Jiv-Claim") {
		t.Fatalf("resp = %+v; want failure naming the missing Jiv-Claim trailer", resp)
	}
}

// TestCheckUnknownClaimFailure pins failure when the trailer names a claim
// the ledger does not have.
func TestCheckUnknownClaimFailure(t *testing.T) {
	srv := newTestServer(&fakeBackend{claims: map[string]ClaimView{}, evals: map[string]Evaluation{}}, testTrees())
	resp, err := srv.Check(context.Background(), checkRequestOf(EventPush))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if resp.State != StateFailure || !strings.Contains(resp.Summary, testClaimID) {
		t.Fatalf("resp = %+v; want failure naming the unknown claim", resp)
	}
}

// TestCheckStaleIsFailure pins the fail-closed rule for backend errors: the
// gate must block, never report success on an unresolved evaluation.
func TestCheckStaleIsFailure(t *testing.T) {
	b := &fakeBackend{
		claims:  map[string]ClaimView{testClaimID: {ID: testClaimID, CandidateTree: digest.Digest{Kind: digest.KindGitTreeSHA1, Value: testTree}}},
		evalErr: errs.New("E_STALE", "claim's base is not the durable line's tree", "", "", ""),
	}
	srv := newTestServer(b, testTrees())
	resp, err := srv.Check(context.Background(), checkRequestOf(EventPush))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if resp.State != StateFailure || !strings.Contains(resp.Summary, "E_STALE") {
		t.Fatalf("resp = %+v; want failure carrying E_STALE", resp)
	}
}

// TestCheckEndpointConventions pins the frozen OpenAPI conventions: POST
// only, bearer required, unknown fields and malformed bodies rejected with
// the teaching-error envelope (FR-802), outcomes carried as 200s.
func TestCheckEndpointConventions(t *testing.T) {
	srv := newTestServer(nil, nil)
	handler := srv.Handler()

	post := func(body, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v0/check", strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	codeOf := func(w *httptest.ResponseRecorder) string {
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		return e.Code
	}

	if w := post(checkRequestBody(EventPush), ""); w.Code != http.StatusUnauthorized {
		t.Errorf("no bearer: status = %d, want 401", w.Code)
	} else if got := codeOf(w); got != "E_UNAUTHORIZED" {
		t.Errorf("no bearer: code = %q, want E_UNAUTHORIZED", got)
	}
	if w := post(`{"repo":1}`, testToken); w.Code != http.StatusBadRequest {
		t.Errorf("bad body: status = %d, want 400", w.Code)
	} else if got := codeOf(w); got != "E_SCHEMA" {
		t.Errorf("bad body: code = %q, want E_SCHEMA", got)
	}
	if w := post(`{"repo":"o/r","ref":"x","head_commit":"h","durable_ref":"d","event":"push","bogus":1}`, testToken); w.Code != http.StatusBadRequest {
		t.Errorf("unknown field: status = %d, want 400 (fail closed, rule 7)", w.Code)
	} else if got := codeOf(w); got != "E_SCHEMA" {
		t.Errorf("unknown field: code = %q, want E_SCHEMA", got)
	}
	if w := post(`{"repo":"o/r","ref":"r","head_commit":"h"}`, testToken); w.Code != http.StatusBadRequest {
		t.Errorf("missing fields: status = %d, want 400", w.Code)
	} else if got := codeOf(w); got != "E_SCHEMA" {
		t.Errorf("missing fields: code = %q, want E_SCHEMA", got)
	}
	get := httptest.NewRequest(http.MethodGet, "/v0/check", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, get)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: status = %d, want 405", w.Code)
	} else if got := codeOf(w); got != "E_SCHEMA" {
		t.Errorf("GET: code = %q, want E_SCHEMA", got)
	}
	// An evaluation outcome is data, not an HTTP error: every decision is a 200.
	if w := post(checkRequestBody(EventPush), testToken); w.Code != http.StatusOK {
		t.Errorf("happy path: status = %d, want 200", w.Code)
	}
}

// TestCheckUnknownTokenRejected drives auth through the AuthFunc seam.
func TestCheckUnknownTokenRejected(t *testing.T) {
	srv := newTestServer(nil, nil)
	w, m := postCheck(t, srv, checkRequestBody(EventPush), "wrong-token")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if got := m["code"]; got != "E_UNAUTHORIZED" {
		t.Fatalf("code = %v, want E_UNAUTHORIZED", got)
	}
}

// TestDeliverSummaryIsTitle pins the delivery rule "delivered as a Check Run
// with the summary as the title" and the pending mapping.
func TestDeliverSummaryIsTitle(t *testing.T) {
	resp := CheckResponse{State: StateSuccess, Summary: "admitted under policy default@1 (tier standard, 5 of 5 checks)"}
	in := Deliver(checkRequestOf(EventPush), resp)
	if in.Name != CheckName {
		t.Fatalf("check run name = %q, want the stable context %q", in.Name, CheckName)
	}
	if in.Output.Title != resp.Summary {
		t.Fatalf("output title = %q, want the summary (spec line 721)", in.Output.Title)
	}
	if in.Status != "completed" || in.Conclusion != "success" {
		t.Fatalf("status/conclusion = %q/%q, want completed/success", in.Status, in.Conclusion)
	}

	in = Deliver(checkRequestOf(EventPush), CheckResponse{State: StatePending, Summary: "routed"})
	if in.Status != "in_progress" || in.Conclusion != "" {
		t.Fatalf("pending: status/conclusion = %q/%q, want in_progress/empty", in.Status, in.Conclusion)
	}
	in = Deliver(checkRequestOf(EventPush), CheckResponse{State: StateFailure, Summary: "denied"})
	if in.Status != "completed" || in.Conclusion != "failure" {
		t.Fatalf("failure: status/conclusion = %q/%q, want completed/failure", in.Status, in.Conclusion)
	}
}

// TestDecisionTextParity pins the shared FR-508 wording to the exact strings
// the admit verb has always emitted (Article VI: one wording, both surfaces).
func TestDecisionTextParity(t *testing.T) {
	cases := []struct{ decision, got, want string }{
		{"admit", verbs.DecisionText("admit", "default@1", "standard", 5, 5, nil, ""),
			"admitted under policy default@1 (tier standard, 5 of 5 checks)"},
		{"route", verbs.DecisionText("route", "default@1", "standard", 3, 3, nil, "payments-lead"),
			"routed under policy default@1 (tier standard): requires approval by role payments-lead"},
		{"deny", verbs.DecisionText("deny", "default@1", "standard", 0, 2, []string{"require_check format"}, ""),
			"denied under policy default@1 (tier standard): unmet require_check format"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("DecisionText(%s) = %q, want %q", c.decision, c.got, c.want)
		}
	}
}

// TestSummary508Lint is the Article III lint for this surface: no summary or
// delivered check-run text may say verified/correct/safe (FR-508).
func TestSummary508Lint(t *testing.T) {
	for name, ev := range map[string]Evaluation{
		"admit": admitEval(),
		"deny":  denyEval(),
		"route": routeEval(),
	} {
		srv := testServerWithEval(ev)
		resp, err := srv.Check(context.Background(), checkRequestOf(EventPush))
		if err != nil {
			t.Fatalf("%s: Check: %v", name, err)
		}
		in := Deliver(checkRequestOf(EventPush), resp)
		for _, s := range []string{resp.Summary, in.Output.Title, in.Output.Summary} {
			for _, word := range []string{"verified", "correct", "safe"} {
				if strings.Contains(strings.ToLower(s), word) {
					t.Errorf("%s: text %q contains forbidden word %q (Article III)", name, s, word)
				}
			}
		}
	}
}

// TestLiveChecksClientPostsToGitHub exercises the delivery client end to end
// against the githubfake httptest harness — never live GitHub.
func TestLiveChecksClientPostsToGitHub(t *testing.T) {
	fake := githubfake.New()
	defer fake.Close()
	client := &LiveChecksClient{BaseURL: fake.URL, Token: "forge-token"}
	in := Deliver(checkRequestOf(EventPush), CheckResponse{State: StateSuccess, Summary: "admitted under policy default@1"})
	if err := client.CreateCheckRun(context.Background(), "owner/repo", in); err != nil {
		t.Fatalf("CreateCheckRun: %v", err)
	}
	calls := fake.Calls()
	if len(calls) != 1 {
		t.Fatalf("recorded %d calls, want 1", len(calls))
	}
	c := calls[0]
	if c.Repo != "owner/repo" || c.Token != "forge-token" {
		t.Fatalf("call repo/token = %q/%q, want owner/repo/forge-token", c.Repo, c.Token)
	}
	if c.Input.HeadSHA != testHead || c.Input.Conclusion != "success" || c.Input.Name != in.Name {
		t.Fatalf("recorded input = %+v, want the delivered mapping", c.Input)
	}

	// An API failure surfaces as a named error, not a silent swallow.
	fake.SetError(http.StatusForbidden)
	if err := client.CreateCheckRun(context.Background(), "owner/repo", in); err == nil {
		t.Fatal("CreateCheckRun succeeded against a failing API; want an error")
	} else if !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("error = %v, want E_HOST_UNREACHABLE", err)
	}
}
