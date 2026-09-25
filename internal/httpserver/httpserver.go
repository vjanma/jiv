// Package httpserver serves the frozen HTTP contract
// (contracts/http/openapi.yaml) over one repository: the registry's verbs
// and init as POST endpoints answering in registry JSON shapes (Article VI
// — the HTTP boundary adds no capability the CLI lacks), the forge check
// surface (FR-505) with the generic webhook mount (T-42), and the
// teaching-error default response (FR-802). It is the WS6.4 server: local
// single-user mode via `jiv serve`, the container's core behind
// JIV_DATABASE_URL (T-40).
package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/forge"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/identity"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/repo"
	"jiv.dev/jiv/internal/verbs"
)

// maxBody bounds one request body — the ledger's own NFR-06 size bounds
// make anything larger refuse-worthy before it is parsed.
const maxBody = 1 << 20

// Options configures the server.
type Options struct {
	// RequireAuth fails closed: every verb request must present a valid
	// WS3 bearer token (the hosted posture). Local single-user serve
	// leaves this off for CLI parity — an unauthenticated request then
	// carries the server process's own identity, which is normally none.
	RequireAuth bool
	// Store replaces the local SQLite ledger — the container's boot path
	// passes the Postgres backend (T-40) here. The caller owns its
	// lifecycle; the server never closes it.
	Store ledger.Store
	// PinnedDurableTree pins freshness to a fixed digest — the conformance
	// checker's world, not a production feature.
	PinnedDurableTree *digest.Digest
}

// Server is the jiv HTTP server for one repository. The base repository is
// opened once and treated as read-only; every request gets a shallow copy
// carrying its own verifier, so concurrent writers never share auth state.
type Server struct {
	dir   string
	opts  Options
	base  *repo.Repo
	forge *forge.Server
	mux   *http.ServeMux
}

// New opens the served repository and builds the route table. The
// repository must already be initialized (jiv init) unless Options.Store is
// provided by a boot path that provisioned it.
func New(dir string, opts Options) (*Server, error) {
	base, err := openBase(dir, opts)
	if err != nil {
		return nil, err
	}
	if opts.PinnedDurableTree != nil {
		dt := *opts.PinnedDurableTree
		g, gerr := graph.Open(base.Ledger, graph.Options{
			Keys:         base.Keys,
			Now:          base.Now,
			DurableTree:  func(context.Context) (digest.Digest, bool, error) { return dt, true, nil },
			Authorize:    baseAuthorize(base),
		})
		if gerr != nil {
			if opts.Store == nil {
				_ = base.Close() // our own SQLite; a caller store is not ours to close
			}
			return nil, gerr
		}
		base.Graph = g
	}
	s := &Server{dir: dir, opts: opts, base: base}
	s.forge = forge.NewServer(ledgerBackend{dir: dir}, gitFacts{r: base.Git}, s.authBearer)
	mux := http.NewServeMux()
	// The frozen contract's nine paths — exactly what it declares, one
	// route per registry verb (Article VI: no server-only capability).
	mux.HandleFunc("POST /v0/init", s.handleInit)
	for _, v := range action.Names() {
		mux.HandleFunc("POST /v0/"+v, s.verbHandler(v))
	}
	// The forge surfaces the task brief requires (FR-505, T-42) — the
	// frozen OpenAPI omits them; a contract-change issue tracks that.
	mux.Handle("POST /v0/check", s.forge.Handler())
	mux.HandleFunc("POST /v0/webhook", s.handleWebhook)
	// Operational surfaces for the container (not contract paths).
	mux.HandleFunc("GET /healthz", handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	// Anything else teaches instead of baring a 404.
	mux.HandleFunc("/", handleNoRoute)
	s.mux = mux
	return s, nil
}

// openBase opens the served repository over the configured ledger.
func openBase(dir string, opts Options) (*repo.Repo, error) {
	if opts.Store != nil {
		return repo.OpenWithStore(dir, opts.Store)
	}
	return repo.Open(dir)
}

// baseAuthorize preserves the base repo's own verifier (if the process
// presented a token) across the pinned-graph reopen.
func baseAuthorize(base *repo.Repo) func(*graph.Node) error {
	if base.Verifier == nil {
		return nil
	}
	return base.Verifier.AuthorizeNode
}

// ServeHTTP routes one request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// Close releases the server's repository. A caller-supplied Store is not
// closed — its owner does that.
func (s *Server) Close() error {
	if s.opts.Store != nil {
		return nil
	}
	return s.base.Close()
}

// verbHandler binds one registry verb to its contract path.
func (s *Server) verbHandler(verb string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.handleVerb(w, r, verb)
	}
}

// handleVerb runs one registry verb against the request's repository view.
func (s *Server) handleVerb(w http.ResponseWriter, r *http.Request, verb string) {
	reqRepo, err := s.requestRepo(bearerOf(r))
	if err != nil {
		writeError(w, http.StatusUnauthorized, err)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, errs.Wrap(err, "E_SCHEMA", "unreadable request body", "send JSON in the verb's In shape"))
		return
	}
	out, err := verbs.Registry().Invoke(&action.Call{Ctx: r.Context(), Env: &verbs.Env{Repo: reqRepo}}, verb, body)
	if err != nil {
		var e *errs.Error
		if !errors.As(err, &e) {
			e = errs.Wrap(err, "E_INTERNAL", "unexpected failure", "")
		}
		writeError(w, statusFor(e.Code), e)
		return
	}
	writeJSON(w, http.StatusOK, json.RawMessage(out))
}

// requestRepo returns a request-scoped view of the served repository. A
// presented bearer credential is verified per request and attached to the
// copy — never to the shared base.
func (s *Server) requestRepo(bearer string) (*repo.Repo, error) {
	req := *s.base
	if bearer == "" {
		if s.opts.RequireAuth {
			return nil, errUnauthorized()
		}
		return &req, nil
	}
	v, err := s.verifierFor([]byte(bearer))
	if err != nil {
		return nil, err
	}
	req.Verifier = v
	req.Graph = s.base.Graph.WithAuthorize(v.AuthorizeNode)
	return &req, nil
}

// verifierFor verifies one presented token envelope against the served
// repository's identity registries (WS3.2) — the same construction
// repo.Open applies to a presented token file.
func (s *Server) verifierFor(envelope []byte) (*identity.Verifier, error) {
	pr, err := identity.LoadPrincipals(filepath.Join(s.base.JivDir, "principals.json"))
	if err != nil {
		return nil, err
	}
	ag, err := identity.LoadAgents(filepath.Join(s.base.JivDir, "agents.json"))
	if err != nil {
		return nil, err
	}
	return identity.NewVerifier(envelope, s.base.Keys, true, pr, ag, s.base.Now, nil)
}

// authBearer is the forge surface's credential check.
func (s *Server) authBearer(_ context.Context, bearer string) error {
	if bearer == "" {
		return errUnauthorized()
	}
	_, err := s.verifierFor([]byte(bearer))
	return err
}

// handleInit bootstraps the served repository (idempotent — repo.Init is).
// A server booted over a caller-supplied store refuses: re-running local
// init there would create a competing SQLite ledger beside the provisioned
// backend.
func (s *Server) handleInit(w http.ResponseWriter, r *http.Request) {
	if s.opts.Store != nil {
		writeError(w, http.StatusUnprocessableEntity, errs.New("E_SCHEMA",
			"this server runs over a provisioned ledger backend",
			"POST /v0/init on a server started with JIV_DATABASE_URL", "",
			"provision the backend before boot (jiv-database provision); /v0/init is the local bootstrap"))
		return
	}
	_, out, err := repo.Init(s.dir, repo.InitOptions{})
	if err != nil {
		writeError(w, statusFor(errs.Code(err)), err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleWebhook serves the generic webhook mount (T-42): until WS8.4 adds
// vendor payload translation it accepts the same CheckRequest body as
// /v0/check and answers with the same verdict shape.
func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, errs.Wrap(err, "E_SCHEMA", "unreadable request body", "send the CheckRequest JSON"))
		return
	}
	var creq forge.CheckRequest
	if err := json.Unmarshal(body, &creq); err != nil {
		writeError(w, http.StatusBadRequest, errs.Wrap(err, "E_SCHEMA", "request body is not a CheckRequest", `{"repo": "local", "ref": "refs/heads/main", "head_commit": "<sha>", "durable_ref": "refs/heads/main", "event": "push"}`))
		return
	}
	resp, err := s.forge.Check(r.Context(), creq)
	if err != nil {
		writeError(w, statusFor(errs.Code(err)), err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleNoRoute is the teaching 404 for every path the contract does not
// declare. An attempt to POST an unregistered verb under /v0/ is a
// vocabulary refusal (Article X — the verb set is closed at eight), not a
// routing fault.
func handleNoRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v0/") {
		verb := strings.TrimPrefix(r.URL.Path, "/v0/")
		if verb != "" && !strings.Contains(verb, "/") && !action.IsVerb(verb) {
			writeError(w, http.StatusNotFound, errs.New("E_UNKNOWN_VERB", "not a jiv verb: "+verb, verb,
				"the verb vocabulary is closed at eight — a ninth verb is refused, not routed, guessed or tolerated (Article X, Article VI)",
				"POST /v0/intend with {\"goal\": \"...\", \"footprint\": [\"src/**\"]}"))
			return
		}
	}
	writeError(w, http.StatusNotFound, errs.New("E_SCHEMA", "no such path: "+r.Method+" "+r.URL.Path, r.URL.Path,
		"the served contract exposes exactly the registry's verbs at /v0/<verb> — there is no server-only capability",
		"POST /v0/intend with {\"goal\": \"...\", \"footprint\": [\"src/**\"]}"))
}

// handleHealth is liveness: the process is up.
func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleReady probes the ledger and refuses to lie when it is unreachable.
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if _, err := s.base.Graph.Head(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ledgerBackend adapts the served repository to forge's Backend seam. Each
// call opens the repository fresh: check traffic is infrequent and this
// keeps the forge path independent of the per-request repo-view dance.
type ledgerBackend struct {
	dir string
}

func (b ledgerBackend) Claim(ctx context.Context, id string) (forge.ClaimView, error) {
	r, err := repo.Open(b.dir)
	if err != nil {
		return forge.ClaimView{}, err
	}
	defer r.Close() //nolint:errcheck // read-only open
	cl, err := r.Graph.Get(ctx, id)
	if err != nil {
		return forge.ClaimView{}, err
	}
	if cl.Kind != "claim" {
		return forge.ClaimView{}, errs.New("E_NOT_FOUND", "node is a "+cl.Kind+", not a claim", id, "", "jiv why <claim-id>")
	}
	cand, err := cl.SubjectDigest()
	if err != nil {
		return forge.ClaimView{}, err
	}
	return forge.ClaimView{ID: cl.ID, CandidateTree: cand}, nil
}

func (b ledgerBackend) Evaluate(ctx context.Context, _ forge.CheckRequest, claim forge.ClaimView) (forge.Evaluation, error) {
	r, err := repo.Open(b.dir)
	if err != nil {
		return forge.Evaluation{}, err
	}
	defer r.Close() //nolint:errcheck // read-only open
	v, err := verbs.EvaluateVerdict(ctx, r, claim.ID)
	if err != nil {
		return forge.Evaluation{}, err
	}
	return forge.Evaluation{
		Decision: v.Decision, Policy: v.Policy, Unmet: v.Unmet,
		Satisfied: v.Satisfied, Required: v.Required, Route: v.Route,
	}, nil
}

// gitFacts adapts the served repository's git store to forge's GitFacts.
type gitFacts struct {
	r *gitstore.Repo
}

func (g gitFacts) CommitMessage(sha string) (string, error) { return g.r.CommitMessage(sha) }
func (g gitFacts) TreeOf(sha string) (digest.Digest, error) { return g.r.TreeOf(sha) }

// bearerOf extracts the presented credential, if any.
func bearerOf(r *http.Request) string {
	if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return strings.TrimSpace(t)
	}
	return ""
}

// errUnauthorized is the fail-closed teaching error for a refused
// credential.
func errUnauthorized() error {
	return errs.New("E_UNAUTHORIZED",
		"a valid jiv token is required for this server",
		"the request presented no verifiable bearer credential",
		"every served write runs under a per-run agent identity; the server refuses unauthenticated writes",
		"jiv auth login  (then send the token envelope as 'Authorization: Bearer <envelope>')")
}

// statusFor maps ledger error codes onto HTTP statuses. Well-formed but
// refused requests are 422; only schema, auth, and resolution failures get
// the earlier statuses.
func statusFor(code string) int {
	switch code {
	case "E_SCHEMA":
		return http.StatusBadRequest
	case "E_UNAUTHORIZED":
		return http.StatusUnauthorized
	case "E_SCOPE_EXCEEDED", "E_FORBIDDEN":
		return http.StatusForbidden
	case "E_NO_NODE", "E_NOT_FOUND":
		return http.StatusNotFound
	case "E_INTERNAL":
		return http.StatusInternalServerError
	default:
		return http.StatusUnprocessableEntity
	}
}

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
