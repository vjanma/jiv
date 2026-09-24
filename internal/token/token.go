// Package token is the per-run agent token (C-3 v0): a short-lived, scoped
// identity for one agent run, minted from the human's configured principal
// and carried by the adapter to authenticate run-scoped ledger
// submissions. The claim set is exactly the frozen WS3.1 contract
// (contracts/schemas/token.schema.json): principal, agent_id, scope,
// expiry — nothing else. It reuses the existing DSSE/Ed25519 signing stack
// under a dedicated payload type — same envelope discipline as claims and
// receipts. Library only: the verb registry stays at eight (Article X).
//
// Enforcement follows the contract's documented split: Mint enforces the
// syntactic claim set (identity and grant shapes, no clock), Verify fails
// closed on the semantic rules — expiry against the verifier's clock and
// scope coverage. In v0 local-dev the human identity is the configured
// principal (repo config / JIV_PRINCIPAL), the same stand-in D-16 uses for
// Sigstore; deriving it from a live OIDC session is a GAPS.md row, not a
// reopened decision.
package token

import (
	"bytes"
	"encoding/json"
	"regexp"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/sign"
)

// PayloadType is the DSSE payload type for per-run agent tokens.
const PayloadType = "application/vnd.jiv.agent-token+json"

// identityPattern is the frozen identity form of token.schema.json:
// a lowercase prefix, a colon, and a suffix without whitespace.
var identityPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*:[^\s]+$`)

// verbs is the closed grant set: the eight registry verbs. init is the
// bootstrap command and can never be granted (Article X, token.schema.json).
var verbs = map[string]bool{
	"intend": true, "adopt": true, "claim": true, "verify": true,
	"compare": true, "admit": true, "revoke": true, "why": true,
}

// ScopeEntry is one grant: a registry verb and the path glob it covers,
// matched with the policy glob rules; "**" covers the whole tree.
type ScopeEntry struct {
	Verb string `json:"verb"`
	Path string `json:"path"`
}

// Claims are the identity a run carries, exactly the frozen WS3.1 claim
// set. Principal is the human the run acts for; AgentID names the agent
// (e.g. agent:codex-cloud/run_9dK3) whose registration carries its ceiling;
// Scope is the task scope. Effective permission is principal ∩ agent
// ceiling ∩ task scope — never the union.
type Claims struct {
	Principal string       `json:"principal"`
	AgentID   string       `json:"agent_id"`
	Scope     []ScopeEntry `json:"scope"`
	Expiry    time.Time    `json:"expiry"`
}

// Mint signs the canonical claims with the existing keystore signer under
// the token payload type. Structurally invalid claims never mint — an
// unsigned lie is still a lie. Expiry is normalized to UTC so the wire
// form matches the frozen pattern.
func Mint(signer sign.Signer, c Claims) (*sign.Envelope, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	c.Expiry = c.Expiry.UTC()
	payload, err := json.Marshal(c)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return sign.SignWithType(signer, PayloadType, payload)
}

// Verify checks the envelope end to end and returns the claims: the
// payload type must be the token type, the signature must verify against
// the keystore, the claims must decode strictly (unknown fields are not
// smuggled through), the token must be unexpired at now, and the scope
// must cover every required verb-and-path grant. Any failure is a named
// error — fail closed, never best-effort (Article VII).
func Verify(env *sign.Envelope, keys *sign.Keystore, now time.Time, required ...ScopeEntry) (Claims, error) {
	payload, _, err := sign.VerifyWithType(env, keys, PayloadType)
	if err != nil {
		return Claims{}, err
	}
	var c Claims
	if err := json.Unmarshal(payload, &strict{&c}); err != nil {
		return Claims{}, errs.New("E_TOKEN_MALFORMED", "token payload is not a well-formed claims document", err.Error(), "", "")
	}
	if now.After(c.Expiry) {
		return Claims{}, errs.New("E_TOKEN_EXPIRED", "token expired", c.AgentID, c.Expiry.Format(time.RFC3339), "")
	}
	if missing := uncovered(c.Scope, required); len(missing) > 0 {
		return Claims{}, errs.New("E_TOKEN_SCOPE", "token scope does not cover the requested grants",
			describe(missing), "token scope: "+describe(c.Scope), "")
	}
	return c, nil
}

// strict exists only to decode with unknown-field rejection: a signed
// payload carrying fields the frozen claim set does not define is
// malformed, not extended.
type strict struct {
	c *Claims
}

func (s *strict) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(s.c)
}

func (c Claims) validate() error {
	switch {
	case !identityPattern.MatchString(c.Principal):
		return errs.New("E_TOKEN_MALFORMED", "token claims carry an invalid principal",
			c.Principal, "want prefix:identity, e.g. user:vj@example.com (token.schema.json)", "")
	case !identityPattern.MatchString(c.AgentID):
		return errs.New("E_TOKEN_MALFORMED", "token claims carry an invalid agent id",
			c.AgentID, "want prefix:identity, e.g. agent:codex-cloud/run_9dK3", "")
	case len(c.Scope) == 0:
		return errs.New("E_TOKEN_MALFORMED", "token claims carry no scope", "", "", "")
	case c.Expiry.IsZero():
		return errs.New("E_TOKEN_MALFORMED", "token claims carry no expiry", "", "", "")
	}
	for _, s := range c.Scope {
		if !verbs[s.Verb] {
			return errs.New("E_TOKEN_MALFORMED", "token scope grants a verb outside the registry",
				s.Verb, "grants are the eight verbs of Article X; init is bootstrap, never a grant", "")
		}
		if s.Path == "" {
			return errs.New("E_TOKEN_MALFORMED", "token scope grant carries no path", s.Verb, "", "")
		}
	}
	return nil
}

// uncovered reports which required grants no scope entry covers: same
// verb, and a path glob that matches the required path.
func uncovered(scope, required []ScopeEntry) []ScopeEntry {
	var missing []ScopeEntry
	for _, r := range required {
		covered := false
		for _, s := range scope {
			if s.Verb == r.Verb && policy.Match(s.Path, r.Path) {
				covered = true
				break
			}
		}
		if !covered {
			missing = append(missing, r)
		}
	}
	return missing
}

func describe(entries []ScopeEntry) string {
	out := ""
	for i, s := range entries {
		if i > 0 {
			out += ", "
		}
		out += s.Verb + ":" + s.Path
	}
	return out
}
