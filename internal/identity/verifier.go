package identity

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/sign"
)

// ---- principal registry (what a principal may delegate) ----

// PrincipalEntry is a principal's delegation rights. Empty delegable
// means the principal may delegate nothing — a registry entry exists to
// be explicit, never permissive.
type PrincipalEntry struct {
	Delegable []ScopeGrant `json:"delegable"`
}

// PrincipalRegistry is .jiv/principals.json, the repo-local statement of
// what each human may delegate. Absent file = empty registry = no one may
// delegate (contract §5: the registry is deployment state, not defaults).
type PrincipalRegistry struct {
	Version    int                       `json:"version"`
	Principals map[string]PrincipalEntry `json:"principals"`
}

// LoadPrincipals reads the principal registry; a missing file is an empty
// (deny-all) registry, a malformed one is a hard error (fail closed,
// Article VII).
func LoadPrincipals(path string) (*PrincipalRegistry, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &PrincipalRegistry{Principals: map[string]PrincipalEntry{}}, nil
	}
	if err != nil {
		return nil, errs.Internal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	var reg PrincipalRegistry
	if err := dec.Decode(&reg); err != nil {
		return nil, errs.New("E_SCHEMA", "principals registry is malformed", path+": "+err.Error(),
			"entries are {\"<principal>\": {\"delegable\": [{\"verb\", \"path\"}]}}", `{"version":1,"principals":{"user:vj@example.com":{"delegable":[{"verb":"intend","path":"**"}]}}}`)
	}
	if reg.Principals == nil {
		reg.Principals = map[string]PrincipalEntry{}
	}
	return &reg, nil
}

// ---- agent registry (the agent ceiling) ----

// AgentRegistration binds an agent id pattern to its ceiling: the widest
// scope any token naming that agent may carry (contract §3).
type AgentRegistration struct {
	Pattern string       `json:"pattern"`
	Ceiling []ScopeGrant `json:"ceiling"`
}

// AgentRegistry is .jiv/agents.json.
type AgentRegistry struct {
	Version int                  `json:"version"`
	Agents  []AgentRegistration `json:"agents"`
}

// LoadAgents reads the agent registry; a missing file is an empty
// registry (no agent may hold a token), a malformed one is a hard error.
func LoadAgents(path string) (*AgentRegistry, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &AgentRegistry{}, nil
	}
	if err != nil {
		return nil, errs.Internal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	var reg AgentRegistry
	if err := dec.Decode(&reg); err != nil {
		return nil, errs.New("E_SCHEMA", "agent registry is malformed", path+": "+err.Error(),
			"entries are {\"pattern\": \"agent:host/*\", \"ceiling\": [{\"verb\", \"path\"}]}", `{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":[{"verb":"intend","path":"**"}]}]}`)
	}
	return &reg, nil
}

// ceilingFor returns the first registration whose pattern matches the
// agent id (glob semantics via policy.Match).
func (ag *AgentRegistry) ceilingFor(agentID string) ([]ScopeGrant, bool) {
	for _, a := range ag.Agents {
		if policy.Match(a.Pattern, agentID) {
			return a.Ceiling, true
		}
	}
	return nil, false
}

// ---- revocation seam ----

// RevocationRecord is what a revocation source knows about one revoked
// token identity pair. WS3.3 (T-52, revocation) supplies the real list;
// v0 ships the seam.
type RevocationRecord struct {
	Principal string // the token's principal (self-describing record)
	AgentID   string // the token's agent identity
	RevokedAt time.Time
	Reason    string
	Node      string // the ledger node carrying the record (WS3.3; empty for non-ledger sources)
}

// RevocationLookup reports whether a principal+agent pair has been
// revoked. nil means no revocation source is configured.
type RevocationLookup func(principal, agentID string) (*RevocationRecord, bool)

// ---- the verifier ----

// Verifier is the write-side identity gate. It is bound to one presented
// token and consults the intersection rule (contract §3) on every ledger
// append: effective permission = principal rights ∩ agent ceiling ∩ task
// scope, each resolved at verification time.
type Verifier struct {
	tok   *Token
	pr    *PrincipalRegistry
	ag    *AgentRegistry
	now   func() time.Time
	revs  RevocationLookup
	Local bool // trustLocalDev the token was accepted under (contract §7)
}

// NewVerifier parses and verifies a presented bearer token envelope and
// binds it to the registries. The returned Verifier gates writes through
// AuthorizeNode.
func NewVerifier(envelopeJSON []byte, keys sign.KeyResolver, trustLocalDev bool, pr *PrincipalRegistry, ag *AgentRegistry, now func() time.Time, revs RevocationLookup) (*Verifier, error) {
	tok, err := ParseTokenEnvelope(envelopeJSON, keys, trustLocalDev)
	if err != nil {
		return nil, err
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	if pr == nil {
		pr = &PrincipalRegistry{Principals: map[string]PrincipalEntry{}}
	}
	if ag == nil {
		ag = &AgentRegistry{}
	}
	return &Verifier{tok: tok, pr: pr, ag: ag, now: now, revs: revs, Local: trustLocalDev}, nil
}

// Token exposes the verified claims.
func (v *Verifier) Token() *Token { return v.tok }

// Principal is the human the token acts for.
func (v *Verifier) Principal() string { return v.tok.Principal }

// AgentID is the agent identity the token was minted for.
func (v *Verifier) AgentID() string { return v.tok.AgentID }

// AuthorizeNode decides one append (contract §3, §4). Order matters and
// is deliberately blunt: expiry and revocation first (nothing about a
// dead token matters), then the three-factor intersection. Every refusal
// is E_SCOPE_EXCEEDED except expiry (E_TOKEN_EXPIRED) and revocation
// (E_TOKEN_REVOKED) so callers can distinguish "re-authenticate" from
// "narrow the scope".
func (v *Verifier) AuthorizeNode(n *graph.Node) error {
	now := v.now()
	exp, err := time.Parse(time.RFC3339, v.tok.Expiry)
	if err != nil || !exp.After(now) {
		return errs.New("E_TOKEN_EXPIRED", "the token's expiry is not after the verifier's clock",
			fmt.Sprintf("expiry %s, now %s", v.tok.Expiry, now.UTC().Format(time.RFC3339)),
			"expiry is checked by the verifier against its own clock on every write (contract §4), never at parse time",
			"run jiv auth login to mint a fresh token")
	}
	if v.revs != nil {
		if rec, ok := v.revs(v.tok.Principal, v.tok.AgentID); ok && now.After(rec.RevokedAt) {
			return errs.New("E_TOKEN_REVOKED", "the token was revoked", rec.Reason,
				"revoked tokens are refused on every write; earlier signatures stay valid but display in why (spec edge case)", "run jiv auth login")
		}
	}
	verbs, ok := verbsForKind(n.Kind)
	if !ok {
		return scopeErr(fmt.Sprintf("node kind %s is not attributable to a verb", n.Kind), "task scope")
	}
	paths := nodePaths(n)
	granted := false
	for _, g := range v.tok.Scope {
		if !contains(verbs, g.Verb) {
			continue
		}
		if covers(g.Path, paths) {
			granted = true
			break
		}
	}
	if !granted {
		return scopeErr(fmt.Sprintf("no task-scope grant covers %s over %v", n.Kind, displayPaths(paths)), "task scope")
	}
	if !within(v.pr.Principals[v.tok.Principal].Delegable, verbs, paths) {
		return scopeErr(fmt.Sprintf("the principal's registry does not delegate %v over %v", verbs, displayPaths(paths)), "principal rights")
	}
	ceiling, ok := v.ag.ceilingFor(v.tok.AgentID)
	if !ok {
		return scopeErr(fmt.Sprintf("agent %s is not registered in .jiv/agents.json (fail closed)", v.tok.AgentID), "agent ceiling")
	}
	if !within(ceiling, verbs, paths) {
		return scopeErr(fmt.Sprintf("the agent's ceiling does not cover %v over %v", verbs, displayPaths(paths)), "agent ceiling")
	}
	return nil
}

func scopeErr(what, factor string) error {
	return errs.New("E_SCOPE_EXCEEDED", what, "factor: "+factor,
		"effective permission is the intersection of task scope, principal rights, and the agent ceiling, resolved at verification time (contract §3); refusals record nothing (Article VII)",
		"run jiv auth login with a scope that covers this write, or widen the registry entry")
}

// verbsForKind maps node kinds to the verb(s) whose append they belong to
// (Article X's eight verbs). admission and policy-node are produced by two
// verbs each; audit entries are reads' by-product (why).
func verbsForKind(kind string) ([]string, bool) {
	switch kind {
	case "intent", "event", "lease":
		return []string{"intend"}, true
	case "attempt":
		return []string{"adopt"}, true
	case "claim":
		return []string{"claim"}, true
	case "receipt":
		return []string{"verify"}, true
	case "admission":
		return []string{"admit", "revoke"}, true // revoke records its revert's admission
	case "revocation":
		return []string{"revoke"}, true
	case "policy-node":
		return []string{"verify", "admit"}, true
	case "audit":
		return []string{"why"}, true
	}
	return nil, false
}

// nodePaths mirrors the invariants' path extraction (internal/graph/
// invariants.go): a node touches what its predicate says it touches.
func nodePaths(n *graph.Node) []string {
	p := map[string]any(n.Predicate)
	var paths []string
	if fp, ok := p["footprint"].([]any); ok {
		for _, v := range fp {
			if s, ok := v.(string); ok {
				paths = append(paths, s)
			}
		}
	}
	if as, ok := p["authorship"].([]any); ok {
		for _, a := range as {
			if m, ok := a.(map[string]any); ok {
				if s, ok := m["path"].(string); ok {
					paths = append(paths, s)
				}
			}
		}
	}
	if s, ok := p["path"].(string); ok && s != "" {
		paths = append(paths, s)
	}
	return paths
}

// covers reports whether one grant's path glob covers every path the node
// touches. A node with no paths (audit, admission) needs no path grant.
func covers(glob string, paths []string) bool {
	for _, p := range paths {
		if !policy.Match(glob, p) {
			return false
		}
	}
	return true
}

// within reports whether the set (principal delegable or agent ceiling)
// contains a grant covering the verbs and paths. Set globs are matched
// against the grant glob read as a path; a ceiling of ** therefore
// contains every grant, and a single-segment ceiling never contains a
// ** grant — the conservative direction (Article VII).
func within(set []ScopeGrant, verbs []string, paths []string) bool {
	for _, g := range set {
		if !contains(verbs, g.Verb) {
			continue
		}
		if !covers(g.Path, paths) {
			continue
		}
		if setGlobCovers(g.Path, paths) {
			return true
		}
	}
	return false
}

// setGlobCovers guards the glob-in-glob case: the set entry must reach
// everything the grant's glob can name. Equality and ** always do; a
// narrower literal glob never contains a ** grant.
func setGlobCovers(setGlob string, paths []string) bool {
	if setGlob == "**" || len(paths) == 0 {
		return true
	}
	for _, p := range paths {
		if strings.Contains(p, "**") && p != setGlob {
			return false
		}
	}
	return true
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

func displayPaths(paths []string) string {
	if len(paths) == 0 {
		return "(no paths)"
	}
	return strings.Join(paths, ", ")
}
