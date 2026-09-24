// Package oidctest is an in-process OIDC provider double for tests
// (precedent: contracts-provisional/ledgermock). It serves discovery, JWKS,
// authorization (with PKCE S256) and token endpoints over httptest, signing
// RS256 ID tokens with an in-test RSA key, so the WS3.2 exchange runs end
// to end without a network. It is test infrastructure only: nothing in the
// jiv binary links it.
package oidctest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"
)

// Provider is a test OIDC provider.
type Provider struct {
	srv      *httptest.Server
	key      *rsa.PrivateKey
	kid      string
	clientID string
	// IssuerOverride, when set, is served as the metadata issuer — for
	// exercising the exact-issuer check.
	IssuerOverride string
	// TokenLifetime is the expiry given to tokens issued by the code flow
	// (default 1h).
	TokenLifetime time.Duration

	// The one signed-in user this double models. Default user-1 with
	// email vj@example.com; WithUser overrides both.
	testSub   string
	testEmail string

	mu    sync.Mutex
	codes map[string]codeRecord
}

type codeRecord struct {
	challenge string
	sub       string
	email     string
	nonce     string
}

// New starts a provider whose issuer URL is p.URL(); ID tokens carry
// audience clientID.
func New(clientID string) (*Provider, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	p := &Provider{key: key, kid: "test-key-1", clientID: clientID, codes: map[string]codeRecord{}, TokenLifetime: time.Hour, testSub: "user-1", testEmail: "vj@example.com"}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("/.well-known/jwks.json", p.jwks)
	mux.HandleFunc("/authorize", p.authorize)
	mux.HandleFunc("/token", p.token)
	p.srv = httptest.NewServer(mux)
	return p, nil
}

// URL is the provider's issuer URL.
func (p *Provider) URL() string { return p.srv.URL }

// WithUser sets the signed-in user the code flow authenticates as.
func (p *Provider) WithUser(sub, email string) *Provider {
	p.testSub = sub
	p.testEmail = email
	return p
}

// Close shuts the server down.
func (p *Provider) Close() { p.srv.Close() }

func (p *Provider) issuer() string {
	if p.IssuerOverride != "" {
		return p.IssuerOverride
	}
	return p.srv.URL
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]string{
		"issuer":                 p.issuer(),
		"authorization_endpoint": p.srv.URL + "/authorize",
		"token_endpoint":         p.srv.URL + "/token",
		"jwks_uri":               p.srv.URL + "/.well-known/jwks.json",
	})
}

func (p *Provider) jwks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": p.kid,
		"n": base64.RawURLEncoding.EncodeToString(p.key.PublicKey.N.Bytes()),
		"e": "AQAB",
	}}})
}

// authorize issues a code and redirects back, recording the PKCE challenge.
func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != p.clientID ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" ||
		q.Get("redirect_uri") == "" {
		http.Error(w, "bad authorization request", http.StatusBadRequest)
		return
	}
	code := randToken()
	p.mu.Lock()
	// The provider double models one signed-in user (WithUser overrides
	// it); the OAuth state is the CSRF token, not a user attribute.
	p.mu.Unlock()
	p.codes[code] = codeRecord{challenge: q.Get("code_challenge"), sub: p.testSub, email: p.testEmail, nonce: q.Get("nonce")}
	u := q.Get("redirect_uri") + "?code=" + code + "&state=" + q.Get("state")
	http.Redirect(w, r, u, http.StatusFound)
}

// token validates the authorization-code grant (including PKCE) and returns
// an ID token.
func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("client_id") != p.clientID {
		http.Error(w, "bad grant", http.StatusBadRequest)
		return
	}
	code := r.PostForm.Get("code")
	p.mu.Lock()
	rec, ok := p.codes[code]
	delete(p.codes, code)
	p.mu.Unlock()
	if !ok {
		http.Error(w, "unknown code", http.StatusBadRequest)
		return
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != rec.challenge {
		http.Error(w, "PKCE verification failed", http.StatusBadRequest)
		return
	}
	now := time.Now()
	idt, err := p.IDToken(rec.sub, rec.email, now, now.Add(p.TokenLifetime), p.clientID, rec.nonce)
	if err != nil {
		http.Error(w, "signing failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"access_token": randToken(), "token_type": "Bearer", "id_token": idt})
}

// IDToken signs an ID token for sub/email with the given times, audience
// and nonce (empty nonce omitted).
func (p *Provider) IDToken(sub, email string, issuedAt, expires time.Time, audience, nonce string) (string, error) {
	claims := map[string]any{
		"iss": p.issuer(), "sub": sub, "aud": audience,
		"iat": issuedAt.Unix(), "exp": expires.Unix(),
	}
	if email != "" {
		claims["email"] = email
	}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	return p.Sign(claims)
}

// Sign signs arbitrary claims as an RS256 ID token — negative tests use it
// to craft expired, wrong-audience and wrong-issuer tokens.
func (p *Provider) Sign(claims map[string]any) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": p.kid, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// SignRaw returns header.payload.sig with an arbitrary (possibly malformed)
// header — the alg-confusion negative tests need it.
func (p *Provider) SignRaw(headerB64 string, claims map[string]any) (string, error) {
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := headerB64 + "." + base64.RawURLEncoding.EncodeToString(payload)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func randToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("oidctest: %v", err))
	}
	return base64.RawURLEncoding.EncodeToString(b)
}


