package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/identity"
	"jiv.dev/jiv/internal/repo"
)

// runAuth is the auth bootstrap family (like init): `jiv auth login`
// exchanges a human OIDC session for a scoped, per-run agent token
// (WS3.2, FR-301; contracts/identity/tokens.md). It is not one of the
// eight agent-facing verbs (Article X), and it never presents a token:
// the mint cannot require the thing it creates.
func runAuth(args []string, stdout, stderr io.Writer, human bool) int {
	if len(args) == 0 || args[0] != "login" {
		return fail(stdout, human, errs.New("E_SCHEMA", "unknown auth command", strings.Join(args, " "),
			"auth currently exposes exactly one command, login: exchange an OIDC session for a scoped agent token",
			"jiv auth login --issuer https://accounts.example.com --agent agent:claude-code/run-1 --scope '[...]'"))
	}
	flags := map[string]string{}
	for i := 1; i < len(args); i++ {
		key, val, hasVal := strings.Cut(strings.TrimPrefix(args[i], "--"), "=")
		if !hasVal {
			if i+1 >= len(args) {
				return fail(stdout, human, errs.New("E_SCHEMA", "--"+key+" needs a value", args[i],
					"auth login takes --issuer, --agent, --scope, --scope-file, --id-token, --client-id, --timeout",
					"jiv auth login --issuer https://accounts.example.com --agent agent:claude-code/run-1 --scope '[...]'"))
			}
			val = args[i+1]
			i++
		}
		switch key {
		case "issuer", "agent", "scope", "scope-file", "id-token", "client-id", "timeout":
			flags[key] = val
		default:
			return fail(stdout, human, errs.New("E_SCHEMA", "unknown flag for auth login", "--"+key,
				"auth login takes --issuer, --agent, --scope, --scope-file, --id-token, --client-id, --timeout",
				"jiv auth login --issuer https://accounts.example.com --agent agent:claude-code/run-1 --scope '[...]'"))
		}
	}
	timeout := 5 * time.Minute
	if v, ok := flags["timeout"]; ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fail(stdout, human, errs.New("E_SCHEMA", "--timeout takes a duration", v,
				"loopback sign-in waits this long for the browser", "jiv auth login --timeout 2m ..."))
		}
		timeout = d
	}
	clientID := flags["client-id"]
	if clientID == "" {
		clientID = "jiv-cli"
	}
	r, err := repo.OpenBootstrap(".")
	if err != nil {
		return fail(stdout, human, err)
	}
	defer func() { _ = r.Close() }()
	// Login validates the registries the minted token will be verified
	// against (fail closed): a malformed ceiling would mint a token that
	// could never authorize a write.
	if _, err := identity.LoadPrincipals(filepath.Join(r.JivDir, "principals.json")); err != nil {
		return fail(stdout, human, err)
	}
	if _, err := identity.LoadAgents(filepath.Join(r.JivDir, "agents.json")); err != nil {
		return fail(stdout, human, err)
	}
	scope, err := parseScope(flags["scope"], flags["scope-file"])
	if err != nil {
		return fail(stdout, human, err)
	}
	agentID := flags["agent"]
	if agentID == "" {
		return fail(stdout, human, errs.New("E_SCHEMA", "--agent is required", "agent is empty",
			"the token names the agent identity it delegates to", "--agent agent:claude-code/run-1"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	md, err := identity.Discover(ctx, http.DefaultClient, flags["issuer"])
	if err != nil {
		return fail(stdout, human, err)
	}
	var res *identity.ExchangeResult
	if idToken := flags["id-token"]; idToken != "" {
		// Headless: the caller already holds an ID token (CI, scripts).
		res, err = identity.ExchangeIDToken(ctx, http.DefaultClient, md, clientID, idToken, r.Now())
	} else {
		logf := func(format string, a ...any) {
			fmt.Fprintf(stderr, format+"\n", a...) //nolint:errcheck // progress log
		}
		res, err = identity.ExchangeLoopback(ctx, http.DefaultClient, md, clientID, nil, logf)
	}
	if err != nil {
		return fail(stdout, human, err)
	}
	principal, source := identity.PrincipalFromClaims(res.Claims)
	if principal != r.Principal() {
		return fail(stdout, human, errs.New("E_SCOPE_EXCEEDED", "the authenticated principal is not this repository's principal",
			fmt.Sprintf("authenticated %s, repo principal %s", principal, r.Principal()),
			"delegation starts from the human jiv knows for this repository (contract §3); sign in as the configured principal or update config",
			"jiv init --principal "+principal+" to adopt the authenticated identity, or sign in as "+r.Principal()))
	}
	signer, err := r.Signer(principal)
	if err != nil {
		return fail(stdout, human, err)
	}
	minted, err := identity.Mint(signer, identity.MintInput{
		Principal:       principal,
		PrincipalSource: source,
		AgentID:         agentID,
		Scope:           scope,
		SessionExpiry:   res.SessionExpiry,
		Now:             r.Now(),
	})
	if err != nil {
		return fail(stdout, human, err)
	}
	// The mint is an audit entry (contract §4), appended in the bootstrap
	// context: no token gates it, or no first token could ever exist.
	audit, err := r.Graph.Write(ctx, signer, "audit",
		[]map[string]any{graph.SubjectOf("token", digest.SHA256(minted.Envelope))}, minted.AuditPredicate)
	if err != nil {
		return fail(stdout, human, err)
	}
	if err := r.WriteToken(minted.Envelope); err != nil {
		return fail(stdout, human, err)
	}
	out := map[string]any{
		"token":            string(minted.Envelope),
		"token_path":       ".jiv/token",
		"principal":        principal,
		"principal_source": source,
		"agent_id":         agentID,
		"scope":            minted.Claims.Scope,
		"expiry":           minted.Claims.Expiry,
		"bounded_by":       minted.BoundedBy,
		"audit":            audit.ID,
		"note":             "every ledger write in this repository now verifies this token: scope, principal rights, agent ceiling, and expiry are checked per append",
	}
	b, err := json.Marshal(out)
	if err != nil {
		return fail(stdout, human, errs.Internal(err))
	}
	emit(stdout, human, b)
	return 0
}

// parseScope reads the requested grant list from --scope (JSON) or
// --scope-file, rejecting unknown fields (fail closed).
func parseScope(scopeRaw, scopeFile string) ([]identity.ScopeGrant, error) {
	raw := scopeRaw
	if scopeFile != "" {
		b, err := os.ReadFile(scopeFile)
		if err != nil {
			return nil, errs.New("E_NOT_FOUND", "--scope-file could not be read", scopeFile, "", "")
		}
		raw = string(b)
	}
	if raw == "" {
		return nil, errs.New("E_SCHEMA", "no scope requested", "--scope is empty",
			"a token grants verbs over path globs; request exactly what the agent needs",
			`--scope '[{"verb":"intend","path":"src/**"}]'`)
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var scope []identity.ScopeGrant
	if err := dec.Decode(&scope); err != nil {
		return nil, errs.New("E_SCHEMA", "--scope is not a list of {verb, path} grants", err.Error(),
			"each grant is a verb from the eight-verb registry and a path glob (contract §3)",
			`--scope '[{"verb":"intend","path":"src/**"},{"verb":"claim","path":"src/**"}]'`)
	}
	return scope, nil
}
