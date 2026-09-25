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

// runAuth is the auth bootstrap family (like init). It is not one of the
// eight agent-facing verbs (Article X), and it never presents a token:
// the bootstrap commands cannot require the thing they create.
func runAuth(args []string, stdout, stderr io.Writer, human bool) int {
	if len(args) == 0 {
		return fail(stdout, human, errs.New("E_SCHEMA", "unknown auth command", "",
			"auth exposes login (exchange an OIDC session for a scoped agent token, WS3.2) and revoke (revoke one principal's agent pair, WS3.3)",
			"jiv auth login --issuer https://accounts.example.com --agent agent:claude-code/run-1 --scope '[...]'"))
	}
	switch args[0] {
	case "login":
		return runAuthLogin(args[1:], stdout, stderr, human)
	case "revoke":
		return runAuthRevoke(args[1:], stdout, stderr, human)
	default:
		return fail(stdout, human, errs.New("E_SCHEMA", "unknown auth command", strings.Join(args, " "),
			"auth exposes login (exchange an OIDC session for a scoped agent token, WS3.2) and revoke (revoke one principal's agent pair, WS3.3)",
			"jiv auth login --issuer https://accounts.example.com --agent agent:claude-code/run-1 --scope '[...]'"))
	}
}

// runAuthLogin exchanges a human OIDC session for a scoped, per-run agent
// token (WS3.2, FR-301; contracts/identity/tokens.md).
func runAuthLogin(args []string, stdout, stderr io.Writer, human bool) int {
	flags := map[string]string{}
	for i := 0; i < len(args); i++ {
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

// runAuthRevoke revokes one principal's agent token pair (WS3.3, T-52,
// contract §5): a signed audit record with action token-revoke, appended
// in the bootstrap context like the mint — no token gates the write that
// takes a token away. The revocation list rides the ledger, so every
// verifier that opens the repository sees it; a signature made before
// the revocation stays valid and why displays it (spec edge case).
func runAuthRevoke(args []string, stdout, stderr io.Writer, human bool) int {
	flags := map[string]string{}
	for i := 0; i < len(args); i++ {
		key, val, hasVal := strings.Cut(strings.TrimPrefix(args[i], "--"), "=")
		if !hasVal {
			if i+1 >= len(args) {
				return fail(stdout, human, errs.New("E_SCHEMA", "--"+key+" needs a value", args[i],
					"auth revoke takes --agent and --reason",
					"jiv auth revoke --agent agent:claude-code/run-1 --reason 'session ended'"))
			}
			val = args[i+1]
			i++
		}
		switch key {
		case "agent", "reason":
			flags[key] = val
		default:
			return fail(stdout, human, errs.New("E_SCHEMA", "unknown flag for auth revoke", "--"+key,
				"auth revoke takes --agent and --reason",
				"jiv auth revoke --agent agent:claude-code/run-1 --reason 'session ended'"))
		}
	}
	agentID := flags["agent"]
	if agentID == "" {
		return fail(stdout, human, errs.New("E_SCHEMA", "--agent names the pair to revoke", "--agent is empty",
			"revocation is per principal+agent pair (contract §5): the token minted for that pair stops authorizing writes; --agent takes the agent: id",
			"jiv auth revoke --agent agent:claude-code/run-1 --reason 'session ended'"))
	}
	if !strings.HasPrefix(agentID, "agent:") {
		return fail(stdout, human, errs.New("E_SCHEMA", "--agent takes an agent: id", agentID,
			"the revocation names the token pair's agent identity, which is always agent:<host>/<run>",
			"jiv auth revoke --agent agent:claude-code/run-1 --reason 'session ended'"))
	}
	reason := flags["reason"]
	if reason == "" {
		return fail(stdout, human, errs.New("E_SCHEMA", "--reason is required", "--reason is empty",
			"the revocation is audit state other verifiers read; a revocation without a reason cannot be audited",
			"jiv auth revoke --agent agent:claude-code/run-1 --reason 'session ended'"))
	}
	r, err := repo.OpenBootstrap(".")
	if err != nil {
		return fail(stdout, human, err)
	}
	defer func() { _ = r.Close() }()
	signer, err := r.Signer(r.Principal())
	if err != nil {
		return fail(stdout, human, err)
	}
	revokedAt := r.NowString()
	n, err := r.Graph.Write(context.Background(), signer, "audit",
		[]map[string]any{graph.SubjectOf("token", digest.SHA256([]byte("token:"+agentID)))},
		map[string]any{
			"caller":   r.Principal(),
			"target":   "token:" + agentID,
			"nodes":    []any{},
			"at":       revokedAt,
			"result":   digest.SHA256([]byte("token-revocation " + r.Principal() + " " + agentID)),
			"action":   "token-revoke",
			"identity": map[string]any{"principal": r.Principal(), "agent": agentID},
			"detail":   reason,
		})
	if err != nil {
		return fail(stdout, human, err)
	}
	b, err := json.Marshal(map[string]any{
		"principal":  r.Principal(),
		"agent_id":   agentID,
		"revoked_at": revokedAt,
		"reason":     reason,
		"revocation": n.ID,
		"note":       "writes attempted by this token pair after the revocation time are refused with E_TOKEN_REVOKED; signatures made before it stay valid and display in why (spec edge case)",
	})
	if err != nil {
		return fail(stdout, human, errs.Internal(err))
	}
	emit(stdout, human, b)
	return 0
}
