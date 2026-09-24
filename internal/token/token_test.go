// Contract tests for the per-run agent token (T-61, C-3 v0). Written before
// the implementation per Article IX. The token is a library primitive over
// the existing DSSE/Ed25519 stack: a short-lived, scoped identity for one
// agent run, minted from the human's configured principal. The claim set is
// exactly the frozen WS3.1 contract (contracts/schemas/token.schema.json,
// merged to main after these tests were first written — updated here to
// that shape). Verify fails closed on tamper, expiry, and scope.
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
	return token.Claims{
		Principal: "user:vj@example.com",
		AgentID:   "agent:codex-cloud/run_9dK3",
		Scope:     []token.ScopeEntry{{Verb: "claim", Path: "**"}, {Verb: "admit", Path: "src/**"}},
		Expiry:    time.Date(2026, 9, 24, 12, 15, 0, 0, time.UTC),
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
	now := want.Expiry.Add(-time.Minute)
	got, err := token.Verify(env, ks, now, token.ScopeEntry{Verb: "claim", Path: "src/a.go"})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got.Principal != want.Principal || got.AgentID != want.AgentID ||
		!got.Expiry.Equal(want.Expiry) || len(got.Scope) != len(want.Scope) {
		t.Fatalf("Verify = %+v, want %+v", got, want)
	}
	for i := range want.Scope {
		if got.Scope[i] != want.Scope[i] {
			t.Fatalf("Verify scope[%d] = %+v, want %+v", i, got.Scope[i], want.Scope[i])
		}
	}
}

// An expired token is refused even with a valid signature: expiry is the
// verifier's semantic check (token.schema.json).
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
	after := c.Expiry.Add(time.Second)
	if _, err := token.Verify(env, ks, after); !errs.Is(err, "E_TOKEN_EXPIRED") {
		t.Fatalf("Verify after expiry: %v, want E_TOKEN_EXPIRED", err)
	}
}

// A token whose scope does not cover the requested grants is refused: a
// grant the token does not carry is never unioned in.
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
	now := c.Expiry.Add(-time.Minute)
	// revoke is not granted at all; admit is granted only under src/**.
	for _, required := range []token.ScopeEntry{
		{Verb: "revoke", Path: "src/**"},
		{Verb: "admit", Path: "docs/x.md"},
	} {
		if _, err := token.Verify(env, ks, now, required); !errs.Is(err, "E_TOKEN_SCOPE") {
			t.Fatalf("Verify %+v out of scope: %v, want E_TOKEN_SCOPE", required, err)
		}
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
// refused: the frozen claim set is closed, unknown fields are not smuggled
// through decoding.
func TestVerify_FailsClosedOnMalformedClaims(t *testing.T) {
	ks := keystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	// Signed directly through the token payload type — the signature is
	// honest, the claims are not (argv is not part of the claim set).
	env, err := sign.SignWithType(signer, token.PayloadType,
		[]byte(`{"principal":"user:vj@example.com","agent_id":"agent:x",`+
			`"scope":[{"verb":"claim","path":"**"}],`+
			`"expiry":"2026-09-24T12:15:00Z","argv":["rm","-rf"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := token.Verify(env, ks, time.Date(2026, 9, 24, 12, 1, 0, 0, time.UTC)); !errs.Is(err, "E_TOKEN_MALFORMED") {
		t.Fatalf("Verify malformed claims: %v, want E_TOKEN_MALFORMED", err)
	}
}

// Structurally invalid claims never mint: identities off the frozen
// pattern, grants outside the registry, missing expiry.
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
		{"principal without a prefix", func(c *token.Claims) { c.Principal = "vj@example.com" }},
		{"no agent id", func(c *token.Claims) { c.AgentID = "" }},
		{"agent id without a prefix", func(c *token.Claims) { c.AgentID = "codex-cloud/run_9dK3" }},
		{"no scope", func(c *token.Claims) { c.Scope = nil }},
		{"grant of the bootstrap command", func(c *token.Claims) { c.Scope[0].Verb = "init" }},
		{"grant with no path", func(c *token.Claims) { c.Scope[0].Path = "" }},
		{"no expiry", func(c *token.Claims) { c.Expiry = time.Time{} }},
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
