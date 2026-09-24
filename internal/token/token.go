// Package token is the per-run agent token (C-3 v0): a short-lived, scoped
// identity for one agent run, minted from the human's configured principal
// and carried by the adapter to authenticate run-scoped ledger
// submissions. It reuses the existing DSSE/Ed25519 signing stack under a
// dedicated payload type — same envelope discipline as claims and
// receipts. Library only: the verb registry stays at eight (Article X).
//
// In v0 local-dev the human identity is the configured principal (repo
// config / JIV_PRINCIPAL), the same stand-in D-16 uses for Sigstore;
// deriving it from a live OIDC session is a GAPS.md row, not a reopened
// decision. Verify fails closed on tamper, expiry, and scope.
package token

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/sign"
)

// PayloadType is the DSSE payload type for per-run agent tokens.
const PayloadType = "application/vnd.jiv.agent-token+json"

// Claims are the identity a run carries. Principal is the human the run
// acts for; AgentID names the agent (e.g. agent:codex-cloud/run_9dK3);
// Scope lists the verbs and refs this run may touch.
type Claims struct {
	Principal string    `json:"principal"`
	AgentID   string    `json:"agent_id"`
	Scope     []string  `json:"scope"`
	IssuedAt  time.Time `json:"issued_at"`
	Expires   time.Time `json:"expires"`
}

// Mint signs the canonical claims with the existing keystore signer under
// the token payload type. Structurally invalid claims never mint — an
// unsigned lie is still a lie.
func Mint(signer sign.Signer, c Claims) (*sign.Envelope, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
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
// must cover every required verb. Any failure is a named error — fail
// closed, never best-effort (Article VII).
func Verify(env *sign.Envelope, keys *sign.Keystore, now time.Time, required ...string) (Claims, error) {
	payload, _, err := sign.VerifyWithType(env, keys, PayloadType)
	if err != nil {
		return Claims{}, err
	}
	var c Claims
	if err := json.Unmarshal(payload, &strict{&c}); err != nil {
		return Claims{}, errs.New("E_TOKEN_MALFORMED", "token payload is not a well-formed claims document", err.Error(), "", "")
	}
	if now.After(c.Expires) {
		return Claims{}, errs.New("E_TOKEN_EXPIRED", "token expired", c.AgentID, c.Expires.Format(time.RFC3339), "")
	}
	if missing := uncovered(c.Scope, required); len(missing) > 0 {
		return Claims{}, errs.New("E_TOKEN_SCOPE", "token scope does not cover the requested verbs",
			strings.Join(missing, ", "), "token scope: "+strings.Join(c.Scope, ", "), "")
	}
	return c, nil
}

// strict exists only to decode with unknown-field rejection: a signed
// payload carrying fields the token type does not define is malformed, not
// extended.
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
	case c.Principal == "":
		return errs.New("E_TOKEN_MALFORMED", "token claims carry no principal", "", "", "")
	case c.AgentID == "":
		return errs.New("E_TOKEN_MALFORMED", "token claims carry no agent id", "", "", "")
	case len(c.Scope) == 0:
		return errs.New("E_TOKEN_MALFORMED", "token claims carry no scope", "", "", "")
	case !c.Expires.After(c.IssuedAt):
		return errs.New("E_TOKEN_MALFORMED", "token lifetime is inverted", "", "", "")
	}
	return nil
}

func uncovered(scope, required []string) []string {
	var missing []string
	for _, r := range required {
		if !slices.Contains(scope, r) {
			missing = append(missing, r)
		}
	}
	return missing
}
