// Package identity implements WS3.2 (FR-301, FR-303): the jiv token —
// signed, scoped, and bound to a human principal and an agent — the OIDC
// exchange that mints it (contracts/identity/tokens.md, frozen at
// contracts-v0.1), and the verifier that gates every ledger write.
//
// The token is the frozen four-claim set (principal, agent_id, scope,
// expiry) with additionalProperties false. Effective permission is the
// intersection of principal rights, agent ceiling, and task scope,
// resolved at verification time — never the union (contract §3).
package identity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/sign"
)

// ScopeGrant mirrors one scope entry of the frozen token claim set
// (contracts/schemas/token.schema.json): a verb over a path glob.
type ScopeGrant struct {
	Verb string `json:"verb"`
	Path string `json:"path"`
}

// Token is the frozen four-claim set. The ledger verifies it on every
// write; expiry is a semantic check against the verifier's clock, not a
// schema check (contract §4).
type Token struct {
	Principal string       `json:"principal"`
	AgentID   string       `json:"agent_id"`
	Scope     []ScopeGrant `json:"scope"`
	Expiry    string       `json:"expiry"`
}

// MintCeiling is the contract §8 recommended default (b): a minted token
// never outlives mint time + 24h, even when the presenting session does.
// Unattended runs that need longer re-authenticate; a deployment that
// needs a different ceiling amends the contract, not this constant.
const MintCeiling = 24 * time.Hour

var (
	principalRe = regexp.MustCompile(`^user:[^\s]+$`)
	agentRe     = regexp.MustCompile(`^agent:[^\s]+/[^\s]+$`)
)

// MintInput carries what the exchange learned into Mint.
type MintInput struct {
	Principal       string // user:<email-or-sub>, resolved by the caller
	PrincipalSource string // "email" | "sub" | "config" — recorded in output only
	AgentID         string
	Scope           []ScopeGrant
	SessionExpiry   time.Time // zero = no session expiry is known
	Now             time.Time // zero = time.Now
}

// Minted is a minted token: the DSSE envelope bytes, the claims, and the
// expiry decision (contract §8). Envelope is the wire form presented as a
// bearer credential and stored at .jiv/token.
type Minted struct {
	Envelope        []byte
	Claims          *Token
	Expiry          time.Time
	BoundedBy       string // "session" or "ceiling"
	PrincipalSource string
	AuditPredicate  map[string]any
}

// EnvelopeDecode parses the minted envelope and returns its payload (the
// token claims) — the round-trip half of the exchange test.
func (m *Minted) EnvelopeDecode() ([]byte, error) {
	env, err := sign.ParseEnvelope(m.Envelope)
	if err != nil {
		return nil, err
	}
	return env.DecodePayload()
}

// Mint signs the token claims with the principal's signer and returns the
// envelope plus the mint-audit predicate. The caller writes the audit
// entry to the ledger (bootstrap context — the mint itself cannot require
// a token, or no token could ever exist).
func Mint(signer sign.Signer, in MintInput) (*Minted, error) {
	if in.Now.IsZero() {
		in.Now = time.Now().UTC()
	}
	expiry, boundedBy := boundExpiry(in.SessionExpiry, in.Now)
	tok := &Token{
		Principal: in.Principal,
		AgentID:   in.AgentID,
		Scope:     append([]ScopeGrant(nil), in.Scope...),
		Expiry:    expiry.UTC().Format(time.RFC3339),
	}
	if err := ValidateTokenClaims(tok); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(tok)
	if err != nil {
		return nil, errs.Internal(err)
	}
	env, err := signer.Sign(payload)
	if err != nil {
		return nil, err
	}
	// Audit predicate per schemas/audit-v0.json (additive WS3.2 fields).
	audit := map[string]any{
		"caller": in.Principal, // the delegating human signs as caller
		"target": "token",
		"nodes":  []any{},
		"at":     in.Now.UTC().Format(time.RFC3339),
		"result": digest.SHA256(env.Bytes()),
		"action": "token-mint",
		"identity": map[string]any{
			"principal": in.Principal,
			"agent":     in.AgentID,
			"boundedBy": boundedBy,
		},
	}
	return &Minted{
		Envelope:        env.Bytes(),
		Claims:          tok,
		Expiry:          expiry.UTC(),
		BoundedBy:       boundedBy,
		PrincipalSource: in.PrincipalSource,
		AuditPredicate:  audit,
	}, nil
}

// boundExpiry is the contract §8 decision: bounded by the presenting
// session when that is shorter, never longer than mint time + MintCeiling.
func boundExpiry(session, now time.Time) (time.Time, string) {
	ceiling := now.Add(MintCeiling)
	if session.IsZero() {
		return ceiling, "ceiling"
	}
	if session.Before(ceiling) {
		return session, "session"
	}
	return ceiling, "ceiling"
}

// ValidateTokenClaims enforces the frozen token.schema.json semantics:
// exactly four claims, identity-shaped principal and agent_id, scope verbs
// drawn from the eight-verb registry, and an RFC 3339 expiry.
func ValidateTokenClaims(t *Token) error {
	if !principalRe.MatchString(t.Principal) {
		return errs.New("E_SCHEMA", "token principal is not a user identity", t.Principal,
			"the principal is the human the agent acts for: user:<email-or-sub> (contract §3)", `"principal":"user:vj@example.com"`)
	}
	if !agentRe.MatchString(t.AgentID) {
		return errs.New("E_SCHEMA", "token agent_id is not an agent identity", t.AgentID,
			"agent identities are agent:<host>/<run> (contract §3)", `"agent_id":"agent:claude-code/run-42"`)
	}
	if len(t.Scope) == 0 {
		return errs.New("E_SCHEMA", "token scope is empty", "scope: []",
			"a token grants at least one verb over at least one path", `--scope '[{"verb":"intend","path":"src/**"}]'`)
	}
	for _, g := range t.Scope {
		if !action.IsVerb(g.Verb) {
			return errs.New("E_SCHEMA", "token scope verb is not a jiv verb", g.Verb,
				"scope verbs come from the eight-verb registry (Article X)", "jiv help")
		}
		if g.Path == "" {
			return errs.New("E_SCHEMA", "token scope entry has no path", g.Verb,
				"every scope entry bounds a verb to a path glob", `{"verb":"intend","path":"src/**"}`)
		}
	}
	if _, err := time.Parse(time.RFC3339, t.Expiry); err != nil {
		return errs.New("E_SCHEMA", "token expiry is not RFC 3339", t.Expiry,
			"expiry is an absolute time the verifier checks against its own clock", `"expiry":"2026-09-25T12:00:00Z"`)
	}
	return nil
}

// ParseTokenEnvelope verifies a presented bearer credential (contract §6):
// one signature over the four claims, made by the principal the token
// names — a token signed by anyone else is forged. issuer local-dev is
// accepted only where trustLocalDev is set (local mode); the shared
// deployment drops it (contract §7).
func ParseTokenEnvelope(envelopeJSON []byte, keys sign.KeyResolver, trustLocalDev bool) (*Token, error) {
	env, err := sign.ParseEnvelope(envelopeJSON)
	if err != nil {
		return nil, err
	}
	if len(env.Signatures) != 1 {
		return nil, errs.New("E_BAD_SIGNATURE", "a jiv token carries exactly one signature",
			fmt.Sprintf("%d signatures", len(env.Signatures)),
			"the token is signed by its principal's key; multi-sig tokens are not in the contract", "")
	}
	payload, signers, err := sign.Verify(env, keys)
	if err != nil {
		return nil, err
	}
	if !trustLocalDev && env.Signatures[0].Issuer == sign.IssuerLocalDev {
		return nil, errs.New("E_ISSUER_UNTRUSTED", "token signed by the local-dev issuer, which this deployment does not trust",
			env.Signatures[0].Issuer,
			"shared deployments verify tokens from real issuers only (contract §7); local-dev keys stand in only on this machine",
			"authenticate with jiv auth login against the deployment's issuer")
	}
	var tok Token
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&tok); err != nil {
		return nil, errs.New("E_SCHEMA", "token payload is not the frozen four-claim set", err.Error(),
			"claims are exactly principal, agent_id, scope, expiry (contracts/schemas/token.schema.json)", "")
	}
	if len(signers) != 1 || signers[0] != tok.Principal {
		return nil, errs.New("E_BAD_SIGNATURE", "token is not signed by its own principal",
			fmt.Sprintf("signed by %v, claims principal %s", signers, tok.Principal),
			"a token signed by anyone but the principal it names is forged (Article VII)", "")
	}
	if err := ValidateTokenClaims(&tok); err != nil {
		return nil, err
	}
	return &tok, nil
}

// Verbs returns the distinct verbs in the scope, in first-seen order.
func Verbs(scope []ScopeGrant) []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range scope {
		if !seen[g.Verb] {
			seen[g.Verb] = true
			out = append(out, g.Verb)
		}
	}
	return out
}
