// Contract tests for the per-run agent token (T-61, C-3 v0). Written before
// the implementation per Article IX. The token is a library primitive over
// the existing DSSE/Ed25519 stack: a short-lived, scoped identity for one
// agent run, minted from the human's configured principal. Verify fails
// closed on tamper, expiry, and scope.
package token_test

import (
	"testing"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/sign"
	"jiv.dev/jiv/internal/token"
)

func keystore(t *testing.T) *sign.Keystore {
	t.Helper()
	ks, err := sign.OpenKeystore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return ks
}

func mintClaims() token.Claims {
	now := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	return token.Claims{
		Principal: "user:vj@example.com",
		AgentID:   "agent:codex-cloud/run_9dK3",
		Scope:     []string{"claim", "admit", "refs/jiv/claims/acme/widget-repo/*"},
		IssuedAt:  now,
		Expires:   now.Add(15 * time.Minute),
	}
}

// Mint/Verify round trip: the claims that went in come back out, and the
// envelope carries the token payload type over the same DSSE discipline as
// claims and receipts.
func TestMintVerifyRoundTrip(t *testing.T) {
	ks := keystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	want := mintClaims()
	env, err := token.Mint(signer, want)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if env.PayloadType != token.PayloadType {
		t.Fatalf("envelope payload type = %q, want %q", env.PayloadType, token.PayloadType)
	}
	now := want.IssuedAt.Add(time.Minute)
	got, err := token.Verify(env, ks, now, "claim", "admit")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got.Principal != want.Principal || got.AgentID != want.AgentID ||
		got.IssuedAt != want.IssuedAt || got.Expires != want.Expires ||
		len(got.Scope) != len(want.Scope) {
		t.Fatalf("Verify = %+v, want %+v", got, want)
	}
	for i := range want.Scope {
		if got.Scope[i] != want.Scope[i] {
			t.Fatalf("Verify scope[%d] = %q, want %q", i, got.Scope[i], want.Scope[i])
		}
	}
}

// An expired token is refused even with a valid signature.
func TestVerify_FailsClosedOnExpiry(t *testing.T) {
	ks := keystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	c := mintClaims()
	env, err := token.Mint(signer, c)
	if err != nil {
		t.Fatal(err)
	}
	after := c.Expires.Add(time.Second)
	if _, err := token.Verify(env, ks, after); !errs.Is(err, "E_TOKEN_EXPIRED") {
		t.Fatalf("Verify after expiry: %v, want E_TOKEN_EXPIRED", err)
	}
}

// A token whose scope does not cover the requested verbs is refused.
func TestVerify_FailsClosedOnScope(t *testing.T) {
	ks := keystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	c := mintClaims()
	env, err := token.Mint(signer, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := token.Verify(env, ks, c.IssuedAt.Add(time.Minute), "admit", "ledger:write"); !errs.Is(err, "E_TOKEN_SCOPE") {
		t.Fatalf("Verify out of scope: %v, want E_TOKEN_SCOPE", err)
	}
}

// A tampered payload is refused: the signature no longer matches.
func TestVerify_FailsClosedOnTamper(t *testing.T) {
	ks := keystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	env, err := token.Mint(signer, mintClaims())
	if err != nil {
		t.Fatal(err)
	}
	env.Payload = swapBase64PayloadByte(t, env.Payload)
	if _, err := token.Verify(env, ks, time.Now()); !errs.Is(err, "E_BAD_SIGNATURE") {
		t.Fatalf("Verify tampered: %v, want E_BAD_SIGNATURE", err)
	}
}

// A token signed by an identity the verifier has no key for is refused.
func TestVerify_FailsClosedOnUnknownSigner(t *testing.T) {
	minter := keystore(t)
	signer, err := minter.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	env, err := token.Mint(signer, mintClaims())
	if err != nil {
		t.Fatal(err)
	}
	verifier := keystore(t) // no key for user:vj@example.com
	if _, err := token.Verify(env, verifier, time.Now()); !errs.Is(err, "E_UNKNOWN_SIGNER") {
		t.Fatalf("Verify with foreign keystore: %v, want E_UNKNOWN_SIGNER", err)
	}
}

// A signature-valid payload that is not a well-formed claims document is
// refused (unknown fields are not smuggled through decoding).
func TestVerify_FailsClosedOnMalformedClaims(t *testing.T) {
	ks := keystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	// Signed directly through the token payload type — the signature is
	// honest, the claims are not.
	env, err := sign.SignWithType(signer, token.PayloadType,
		[]byte(`{"principal":"user:vj@example.com","agent_id":"agent:x","scope":["claim"],
			"issued_at":"2026-09-24T12:00:00Z","expires":"2026-09-24T12:15:00Z","argv":["rm","-rf"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := token.Verify(env, ks, time.Date(2026, 9, 24, 12, 1, 0, 0, time.UTC)); !errs.Is(err, "E_TOKEN_MALFORMED") {
		t.Fatalf("Verify malformed claims: %v, want E_TOKEN_MALFORMED", err)
	}
}

// Structurally invalid claims never mint: empty principal or agent id,
// inverted lifetime.
func TestMint_RejectsInvalidClaims(t *testing.T) {
	ks := keystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		mut  func(*token.Claims)
	}{
		{"no principal", func(c *token.Claims) { c.Principal = "" }},
		{"no agent id", func(c *token.Claims) { c.AgentID = "" }},
		{"no scope", func(c *token.Claims) { c.Scope = nil }},
		{"expires before issuance", func(c *token.Claims) { c.Expires = c.IssuedAt.Add(-time.Minute) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			claims := mintClaims()
			c.mut(&claims)
			if _, err := token.Mint(signer, claims); err == nil {
				t.Fatal("Mint accepted invalid claims")
			}
		})
	}
}

// An envelope carrying a non-token payload type is not a token.
func TestVerify_RejectsForeignPayloadType(t *testing.T) {
	ks := keystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	env, err := sign.SignWithType(signer, "application/vnd.jiv.policy+yaml", []byte("kind: default"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := token.Verify(env, ks, time.Now()); err == nil {
		t.Fatal("Verify accepted a policy envelope as a token")
	}
}

func swapBase64PayloadByte(t *testing.T, payload string) string {
	t.Helper()
	// Flip one base64 character; decoding still succeeds, the bytes differ.
	b := []byte(payload)
	for i := len(b) - 1; i >= 0; i-- {
		switch {
		case b[i] == 'A':
			b[i] = 'B'
			return string(b)
		case b[i] == 'B':
			b[i] = 'A'
			return string(b)
		}
	}
	t.Fatal("could not flip a base64 character")
	return ""
}
