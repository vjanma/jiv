package identity

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/sign"
)

var t0 = time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)

func testKeystore(t *testing.T) *sign.Keystore {
	t.Helper()
	ks, err := sign.OpenKeystore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return ks
}

func mintFor(t *testing.T, ks *sign.Keystore, principal string, in MintInput) *Minted {
	t.Helper()
	signer, err := ks.SignerFor(principal)
	if err != nil {
		t.Fatal(err)
	}
	if in.Now.IsZero() {
		in.Now = t0
	}
	if in.AgentID == "" {
		in.AgentID = "agent:claude-code/run-42"
	}
	m, err := Mint(signer, in)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func fullScope() []ScopeGrant {
	return []ScopeGrant{{Verb: "intend", Path: "**"}, {Verb: "claim", Path: "src/**"}, {Verb: "verify", Path: "src/**"}, {Verb: "why", Path: "**"}}
}

// AC: the minted token's payload decodes to exactly the frozen four-claim
// set (contracts/identity/tokens.md §2) and the envelope verifies against
// the keystore with the signer equal to the principal.
func TestMintProducesExactlyFourClaims(t *testing.T) {
	ks := testKeystore(t)
	principal := "user:vj@example.com"
	m := mintFor(t, ks, principal, MintInput{
		Principal:       principal,
		PrincipalSource: "email",
		Scope:           fullScope(),
		SessionExpiry:   t0.Add(time.Hour),
	})
	var raw map[string]any
	payload, err := m.EnvelopeDecode()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 4 {
		t.Fatalf("token payload must carry exactly the four frozen claims, got %d: %v", len(raw), raw)
	}
	for _, k := range []string{"principal", "agent_id", "scope", "expiry"} {
		if _, ok := raw[k]; !ok {
			t.Fatalf("claim %s missing: %v", k, raw)
		}
	}
	tok, err := ParseTokenEnvelope(m.Envelope, ks, true)
	if err != nil {
		t.Fatalf("minted token does not verify: %v", err)
	}
	if tok.Principal != principal || tok.AgentID != "agent:claude-code/run-42" || len(tok.Scope) != 4 {
		t.Fatalf("claims round-trip mismatch: %+v", tok)
	}
	if tok.Expiry != t0.Add(time.Hour).UTC().Format(time.RFC3339) {
		t.Fatalf("expiry %q is not the session expiry", tok.Expiry)
	}
}

// AC (contract §8 recommended default (b)): expiry is bounded by
// min(session expiry, mint time + 24h); a session that outlives the
// ceiling is clipped to the ceiling and reported as such.
func TestMintExpiryBoundedByCeiling(t *testing.T) {
	ks := testKeystore(t)
	m := mintFor(t, ks, "user:vj@example.com", MintInput{
		Principal: "user:vj@example.com", Scope: fullScope(),
		SessionExpiry: t0.Add(48 * time.Hour),
	})
	want := t0.Add(MintCeiling).UTC().Format(time.RFC3339)
	if m.Claims.Expiry != want || m.BoundedBy != "ceiling" {
		t.Fatalf("expiry %q bounded by %q; want %q ceiling", m.Claims.Expiry, m.BoundedBy, want)
	}
}

// AC (contract §8): when no session expiry is knowable the ceiling alone
// bounds the token.
func TestMintHeadlessUsesCeilingOnly(t *testing.T) {
	ks := testKeystore(t)
	m := mintFor(t, ks, "user:vj@example.com", MintInput{Principal: "user:vj@example.com", Scope: fullScope()})
	want := t0.Add(MintCeiling).UTC().Format(time.RFC3339)
	if m.Claims.Expiry != want || m.BoundedBy != "ceiling" {
		t.Fatalf("headless expiry %q bounded by %q; want %q ceiling", m.Claims.Expiry, m.BoundedBy, want)
	}
}

// The mint never produces a token that fails the frozen syntax: verb enum
// (init can never be granted), identity kind prefixes, path presence.
func TestMintRejectsInvalidClaimSyntax(t *testing.T) {
	ks := testKeystore(t)
	signer, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		in   MintInput
	}{
		{"init is never a grant", MintInput{Principal: "user:vj@example.com", AgentID: "agent:x/1",
			Scope: []ScopeGrant{{Verb: "init", Path: "**"}}}},
		{"unknown verb", MintInput{Principal: "user:vj@example.com", AgentID: "agent:x/1",
			Scope: []ScopeGrant{{Verb: "frobnicate", Path: "**"}}}},
		{"empty path", MintInput{Principal: "user:vj@example.com", AgentID: "agent:x/1",
			Scope: []ScopeGrant{{Verb: "claim", Path: ""}}}},
		{"agent_id is agent-prefixed", MintInput{Principal: "user:vj@example.com", AgentID: "user:vj@example.com",
			Scope: fullScope()}},
		{"principal is user-prefixed", MintInput{Principal: "agent:claude-code/run-1", AgentID: "agent:x/1",
			Scope: fullScope()}},
		{"unprefixed identity", MintInput{Principal: "vj@example.com", AgentID: "agent:x/1", Scope: fullScope()}},
		{"empty scope", MintInput{Principal: "user:vj@example.com", AgentID: "agent:x/1"}},
	}
	for _, c := range cases {
		if _, err := Mint(signer, c.in); !errs.Is(err, "E_SCHEMA") {
			t.Fatalf("%s: want E_SCHEMA, got %v", c.name, err)
		}
	}
}

// Envelope tampering, wrong signers and unknown keys are rejected with the
// frozen names; a presented credential that does not verify is an error,
// never a fallback (Article VII).
func TestParseTokenEnvelopeRejects(t *testing.T) {
	ks := testKeystore(t)
	principal := "user:vj@example.com"
	m := mintFor(t, ks, principal, MintInput{Principal: principal, Scope: fullScope(), SessionExpiry: t0.Add(time.Hour)})

	if _, err := ParseTokenEnvelope(m.Envelope, ks, false); !errs.Is(err, "E_ISSUER_UNTRUSTED") {
		t.Fatalf("local-dev signature with trustLocalDev=false: want E_ISSUER_UNTRUSTED, got %v", err)
	}

	// Payload tampering.
	var env map[string]any
	if err := json.Unmarshal(m.Envelope, &env); err != nil {
		t.Fatal(err)
	}
	payload, _ := base64.StdEncoding.DecodeString(env["payload"].(string))
	payload = []byte(strings.Replace(string(payload), "user:", "user:X", 1))
	env["payload"] = base64.StdEncoding.EncodeToString(payload)
	tampered, _ := json.Marshal(env)
	if _, err := ParseTokenEnvelope(tampered, ks, true); !errs.Is(err, "E_BAD_SIGNATURE") {
		t.Fatalf("tampered payload: want E_BAD_SIGNATURE, got %v", err)
	}

	// Signed by a key that is not the principal's.
	other, err := ks.SignerFor("agent:imposter/run-1")
	if err != nil {
		t.Fatal(err)
	}
	claims, err := m.EnvelopeDecode()
	if err != nil {
		t.Fatal(err)
	}
	forged, err := other.Sign(claims)
	if err != nil {
		t.Fatal(err)
	}
	fb, _ := json.Marshal(forged)
	if _, err := ParseTokenEnvelope(fb, ks, true); !errs.Is(err, "E_BAD_SIGNATURE") {
		t.Fatalf("signer is not the principal: want E_BAD_SIGNATURE, got %v", err)
	}

	// Signed by a key the ledger does not hold.
	stranger := testKeystore(t)
	stSigner, err := stranger.SignerFor("user:stranger@example.com")
	if err != nil {
		t.Fatal(err)
	}
	unknown, err := stSigner.Sign(claims)
	if err != nil {
		t.Fatal(err)
	}
	ub, _ := json.Marshal(unknown)
	if _, err := ParseTokenEnvelope(ub, ks, true); !errs.Is(err, "E_UNKNOWN_SIGNER") {
		t.Fatalf("unknown signer key: want E_UNKNOWN_SIGNER, got %v", err)
	}

	// A second signature appended to the envelope is not a jiv token.
	env2 := map[string]any{}
	if err := json.Unmarshal(m.Envelope, &env2); err != nil {
		t.Fatal(err)
	}
	sigs := env2["signatures"].([]any)
	sigs = append(sigs, sigs[0])
	env2["signatures"] = sigs
	dual, _ := json.Marshal(env2)
	if _, err := ParseTokenEnvelope(dual, ks, true); err == nil {
		t.Fatal("two-signature token accepted")
	}

	// A payload carrying a fifth claim is not a jiv token — the frozen set
	// is closed (additionalProperties false at contracts/schemas/token.schema.json).
	signer, err := ks.SignerFor(principal)
	if err != nil {
		t.Fatal(err)
	}
	var extra map[string]any
	if err := json.Unmarshal(claims, &extra); err != nil {
		t.Fatal(err)
	}
	extra["jti"] = "nonce-of-the-day"
	eb, _ := json.Marshal(extra)
	extraEnv, err := signer.Sign(eb)
	if err != nil {
		t.Fatal(err)
	}
	xb, _ := json.Marshal(extraEnv)
	if _, err := ParseTokenEnvelope(xb, ks, true); !errs.Is(err, "E_SCHEMA") {
		t.Fatalf("five-claim token: want E_SCHEMA, got %v", err)
	}
}

// The claim-set syntax is the frozen schema, enforced Go-side: out-of-registry
// verbs, unprefixed identities and malformed times are rejected
// (contracts/schemas/token.schema.json, additionalProperties false). Unknown
// fields are rejected on the decode path — see TestParseTokenEnvelopeRejects.
func TestValidateTokenClaimsSyntax(t *testing.T) {
	ok := Token{Principal: "user:vj@example.com", AgentID: "agent:claude-code/run-42",
		Scope: []ScopeGrant{{Verb: "claim", Path: "src/**"}}, Expiry: "2026-09-24T20:00:00Z"}
	if err := ValidateTokenClaims(&ok); err != nil {
		t.Fatalf("valid claim set rejected: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*Token)
	}{
		{"bad time form", func(tk *Token) { tk.Expiry = "2026-09-24 20:00:00" }},
		{"unprefixed principal", func(tk *Token) { tk.Principal = "vj@example.com" }},
		{"principal not user kind", func(tk *Token) { tk.Principal = "agent:x/1" }},
		{"agent not agent kind", func(tk *Token) { tk.AgentID = "user:vj@example.com" }},
		{"verb out of registry", func(tk *Token) { tk.Scope[0].Verb = "sync" }},
		{"empty scope path", func(tk *Token) { tk.Scope[0].Path = "" }},
	}
	for _, c := range cases {
		tk := ok
		c.mut(&tk)
		if err := ValidateTokenClaims(&tk); err == nil {
			t.Fatalf("%s: accepted", c.name)
		}
	}
}
