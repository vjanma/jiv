// Package forge is the forge-side of the admission protocol (FR-505, Draft
// 0.2 lines 717-721): the status-check endpoint that receives PR events,
// resolves the Jiv-Claim trailer on the head commit, confirms the candidate
// tree, asks the ledger for the policy verdict, and hands back a response
// that is delivered as a check run titled with the FR-508 summary.
//
// The ledger behind the check is the Backend seam: the real ledger server
// arrives with WS6, so the server is built against the interface and tests
// double it. Outcomes are data — every decision (admit, deny, route, and any
// unresolved error) is a 200 with a state; only schema and authorization
// problems are HTTP errors. The gate fails closed (Article VII).
package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/verbs"
)

// CheckRequest is the POST /v0/check request body.
type CheckRequest struct {
	Repo        string `json:"repo"`
	Ref         string `json:"ref"`
	HeadCommit  string `json:"head_commit"`
	DurableRef  string `json:"durable_ref"`
	MergeCommit string `json:"merge_commit,omitempty"`
	Event       string `json:"event"`
}

// The PR events the endpoint accepts. The set is closed: anything else is a
// schema error (fail closed — an unrecognized event must not read as green).
const (
	EventPush           = "push"
	EventPROpened       = "pr_opened"
	EventPRSynchronized = "pr_synchronized"
	EventMerged         = "merged"
)

// Check states, the subset of GitHub conclusions the decision maps onto.
const (
	StateSuccess = "success"
	StateFailure = "failure"
	StatePending = "pending"
)

// RouteRole is the human route carried on a pending decision (FR-503 route).
type RouteRole struct {
	Role string `json:"role"`
}

// CheckResponse is the POST /v0/check response. The summary is the FR-508
// text and doubles as the delivered check run's title. Unmet is always a
// list, never null.
type CheckResponse struct {
	State   string           `json:"state"`
	Summary string           `json:"summary"`
	Claim   string           `json:"claim,omitempty"`
	Policy  *verbs.PolicyRef `json:"policy,omitempty"`
	Unmet   []string         `json:"unmet"`
	Route   *RouteRole       `json:"route,omitempty"`
}

// Evaluation is the policy verdict the backend returns for a claim.
type Evaluation struct {
	Decision  string
	Policy    verbs.PolicyRef
	Unmet     []string
	Satisfied int
	Required  int
	Route     string
}

// ClaimView is the ledger's record of a claim, as far as the check needs it.
type ClaimView struct {
	ID            string
	CandidateTree digest.Digest
}

// Backend is the ledger seam. The real ledger server arrives with WS6; until
// then an implementation hosts this interface the same way the CLI does.
type Backend interface {
	// Claim resolves a claim id to its ledger record.
	Claim(ctx context.Context, id string) (ClaimView, error)
	// Evaluate produces the policy verdict for this check against the claim
	// (stale base, changed policy, receipts — WS2's engine).
	Evaluate(ctx context.Context, req CheckRequest, claim ClaimView) (Evaluation, error)
}

// GitFacts is the repository seam the endpoint reads git truth from.
type GitFacts interface {
	// CommitMessage returns the full commit message of a revision.
	CommitMessage(sha string) (string, error)
	// TreeOf resolves the tree digest a commit points at.
	TreeOf(sha string) (digest.Digest, error)
}

// AuthFunc validates a bearer token minted for the forge (WS3 tokens).
type AuthFunc func(ctx context.Context, bearer string) error

// Server hosts the /v0/check endpoint over a ledger backend.
type Server struct {
	backend Backend
	git     GitFacts
	auth    AuthFunc
}

// NewServer wires the endpoint. All three dependencies are required.
func NewServer(b Backend, g GitFacts, auth AuthFunc) *Server {
	return &Server{backend: b, git: g, auth: auth}
}

// Handler returns the endpoint's HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v0/check", s.handleCheck)
	return mux
}

// validate rejects malformed requests before any git or ledger work.
func (r CheckRequest) validate() error {
	if r.Repo == "" || r.Ref == "" || r.HeadCommit == "" || r.DurableRef == "" || r.Event == "" {
		return errs.New("E_SCHEMA", "check request is missing required fields",
			fmt.Sprintf("repo=%q ref=%q head_commit=%q durable_ref=%q event=%q", r.Repo, r.Ref, r.HeadCommit, r.DurableRef, r.Event),
			"repo, ref, head_commit, durable_ref and event are all required", "")
	}
	switch r.Event {
	case EventPush, EventPROpened, EventPRSynchronized, EventMerged:
	default:
		return errs.New("E_SCHEMA", fmt.Sprintf("unknown event %q", r.Event), r.Event,
			"events are push, pr_opened, pr_synchronized, merged", "")
	}
	return nil
}

// Check resolves the request to a verdict response. Only schema violations
// return an error; every other outcome — including backend failures — is a
// failure response, because a blocked merge is data, not a transport error.
func (s *Server) Check(ctx context.Context, req CheckRequest) (CheckResponse, error) {
	if err := req.validate(); err != nil {
		return CheckResponse{}, err
	}
	return s.evaluate(ctx, req), nil
}

// evaluate walks the admission protocol (FR-505 lines 717-721): find the
// claim trailer, confirm the candidate tree, run policy.
func (s *Server) evaluate(ctx context.Context, req CheckRequest) CheckResponse {
	msg, err := s.git.CommitMessage(req.HeadCommit)
	if err != nil {
		return failureFromError(err)
	}
	claimID := claimFromTrailer(msg)
	if claimID == "" {
		return failureResponse("no Jiv-Claim trailer on commit %s; claims are stamped with jiv claim --stamp", short(req.HeadCommit))
	}
	claim, err := s.backend.Claim(ctx, claimID)
	if err != nil {
		return failureFromError(err)
	}
	headTree, err := s.git.TreeOf(req.HeadCommit)
	if err != nil {
		return failureFromError(err)
	}
	if headTree != claim.CandidateTree {
		return failureResponse("E_TREE_MISMATCH: commit %s tree %s is not the candidate tree %s of claim %s; the branch moved after the claim was made",
			short(req.HeadCommit), short(headTree.Value), short(claim.CandidateTree.Value), short(claim.ID))
	}
	ev, err := s.backend.Evaluate(ctx, req, claim)
	if err != nil {
		return failureFromError(err)
	}
	return verdictResponse(ev, claimID)
}

// claimFromTrailer extracts the claim id from the Jiv-Claim trailer of a
// commit message. Git trailers are the message's final paragraph; the last
// Jiv-Claim trailer wins.
func claimFromTrailer(msg string) string {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" {
		return ""
	}
	paras := strings.Split(trimmed, "\n\n")
	last := paras[len(paras)-1]
	claim := ""
	for _, line := range strings.Split(last, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Jiv-Claim: "); ok {
			claim = strings.TrimSpace(v)
		}
	}
	return claim
}

// short renders a digest or id for human text (the verbs convention).
func short(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// decisionState maps the policy decision onto the check-run state. Unknown
// decisions fail closed.
func decisionState(decision string) string {
	switch decision {
	case "admit":
		return StateSuccess
	case "route":
		return StatePending
	case "deny":
		return StateFailure
	default:
		return StateFailure
	}
}

// verdictResponse maps the ledger's evaluation onto the response, wording it
// with the shared FR-508 text (Article VI: one wording on every surface).
func verdictResponse(ev Evaluation, claimID string) CheckResponse {
	unmet := ev.Unmet
	if unmet == nil {
		unmet = []string{}
	}
	resp := CheckResponse{
		State:   decisionState(ev.Decision),
		Summary: verbs.DecisionText(ev.Decision, ev.Policy.String(), ev.Policy.Tier, ev.Satisfied, ev.Required, unmet, ev.Route),
		Claim:   claimID,
		Policy:  &ev.Policy,
		Unmet:   unmet,
	}
	if ev.Decision == "route" && ev.Route != "" {
		resp.Route = &RouteRole{Role: ev.Route}
	}
	return resp
}

// failureResponse builds the fail-closed response: the gate blocks and the
// summary names the unmet rule or error (FR-503).
func failureResponse(format string, args ...any) CheckResponse {
	return CheckResponse{State: StateFailure, Summary: fmt.Sprintf(format, args...), Unmet: []string{}}
}

// failureFromError turns a backend or git failure into the fail-closed
// response; the summary carries the named error so the reviewer can act.
func failureFromError(err error) CheckResponse {
	return failureResponse("%s", err.Error())
}

// handleCheck serves POST /v0/check.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, errs.New("E_SCHEMA", "this endpoint accepts POST only", r.Method,
			"the forge posts PR events here as JSON", "curl -X POST .../v0/check -H 'Authorization: Bearer ...' -d '{...}'"))
		return
	}
	auth := r.Header.Get("Authorization")
	bearer, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok || bearer == "" {
		writeError(w, http.StatusUnauthorized, errs.New("E_UNAUTHORIZED", "missing bearer token", "",
			"the forge authenticates with a WS3 agent token", "Authorization: Bearer <token>"))
		return
	}
	if err := s.auth(r.Context(), bearer); err != nil {
		writeError(w, http.StatusUnauthorized, errs.Wrap(err, "E_UNAUTHORIZED", "unknown bearer token", ""))
		return
	}
	var req CheckRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, errs.New("E_SCHEMA", "request body is not a valid check request", err.Error(),
			"the body must be a JSON object with repo, ref, head_commit, durable_ref and event", ""))
		return
	}
	resp, err := s.Check(r.Context(), req)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// statusFor maps error codes onto HTTP statuses. Evaluation outcomes are
// 200s; only schema and authorization problems are HTTP errors.
func statusFor(err error) int {
	switch {
	case errs.Is(err, "E_SCHEMA"):
		return http.StatusBadRequest
	case errs.Is(err, "E_UNAUTHORIZED"):
		return http.StatusUnauthorized
	default:
		return http.StatusInternalServerError
	}
}

// writeJSON writes a JSON response.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes the teaching-error envelope (FR-802) — the errs shape
// itself is the frozen wire form.
func writeError(w http.ResponseWriter, status int, err error) {
	var e *errs.Error
	if !errors.As(err, &e) {
		e = errs.Wrap(err, "E_INTERNAL", "unexpected failure", "")
	}
	writeJSON(w, status, e)
}
