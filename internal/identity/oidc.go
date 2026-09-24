package identity

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"jiv.dev/jiv/internal/errs"
)

// ProviderMetadata is the discovery document subset jiv consumes.
type ProviderMetadata struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

// derefClient lets a nil *http.Client mean http.DefaultClient.
func derefClient(c *http.Client) *http.Client {
	if c == nil {
		return http.DefaultClient
	}
	return c
}

// Discover fetches the provider's well-known configuration and refuses an
// issuer that does not match the URL we asked for (a mixed-up discovery
// document must not mint tokens for the wrong deployment).
func Discover(ctx context.Context, client *http.Client, issuer string) (*ProviderMetadata, error) {
	if issuer == "" {
		return nil, errs.New("E_SCHEMA", "--issuer is required", "issuer is empty",
			"jiv exchanges your OIDC session for a scoped token; it needs the provider's issuer URL",
			`jiv auth login --issuer https://accounts.example.com --agent agent:claude-code/run-1 --scope '[...]'`)
	}
	wellKnown := strings.TrimSuffix(issuer, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wellKnown, nil)
	if err != nil {
		return nil, errs.Internal(err)
	}
	resp, err := derefClient(client).Do(req)
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "discovery document could not be fetched", wellKnown,
			"the issuer must publish the standard OIDC discovery document", "check the issuer URL and your network")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errs.New("E_HOST_UNREACHABLE", "discovery document request failed",
			fmt.Sprintf("%s returned %d", wellKnown, resp.StatusCode),
			"the issuer must publish the standard OIDC discovery document", "")
	}
	var md ProviderMetadata
	if err := json.NewDecoder(resp.Body).Decode(&md); err != nil {
		return nil, errs.New("E_SCHEMA", "discovery document is not a valid OIDC configuration", err.Error(), "", "")
	}
	if md.Issuer != strings.TrimSuffix(issuer, "/") {
		return nil, errs.New("E_ISSUER_UNTRUSTED", "discovery issuer does not match the requested issuer",
			fmt.Sprintf("requested %s, discovered %s", issuer, md.Issuer),
			"a discovery document naming a different issuer must never be trusted", "")
	}
	if md.AuthorizationEndpoint == "" || md.TokenEndpoint == "" || md.JWKSURI == "" {
		return nil, errs.New("E_SCHEMA", "discovery document is missing endpoints", wellKnown,
			"authorization_endpoint, token_endpoint and jwks_uri are required for the exchange", "")
	}
	return &md, nil
}

// ExchangeResult is what a successful exchange hands to the minter.
type ExchangeResult struct {
	IDToken       string
	Claims        map[string]any
	SessionExpiry time.Time // the ID token's exp — bounds the mint (contract §8)
}

// ExchangeIDToken is the headless path: the caller already holds an ID
// token (CI, a service that did the browser dance elsewhere). It is
// verified against the issuer exactly like a code-exchanged one.
func ExchangeIDToken(ctx context.Context, client *http.Client, md *ProviderMetadata, clientID, idToken string, now time.Time) (*ExchangeResult, error) {
	claims, err := verifyIDToken(ctx, client, md, clientID, idToken, now, "")
	if err != nil {
		return nil, err
	}
	return &ExchangeResult{IDToken: idToken, Claims: claims, SessionExpiry: timeFromClaims(claims)}, nil
}

// ---- loopback authorization-code flow with PKCE (contract §6) ----

// BrowserOpener opens the authorization URL in the user's browser.
type BrowserOpener func(authURL string) error

// loopbackWait is how long the local server waits for the redirect
// before giving up.
const loopbackWait = 5 * time.Minute

// ExchangeLoopback runs the authorization-code flow against a loopback
// redirect: jiv starts a one-shot local server, opens the browser (or
// prints the URL for manual opening), receives the code, and swaps it for
// tokens at the provider's token endpoint with the PKCE verifier. The ID
// token the code swaps for is verified against the wall clock: loopback
// sessions are fresh by construction.
func ExchangeLoopback(ctx context.Context, client *http.Client, md *ProviderMetadata, clientID string, open BrowserOpener, logf func(string, ...any)) (*ExchangeResult, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, errs.Internal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port //nolint:forcetypeassert // listener is loopback TCP by construction
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	state := randB64()
	nonce := randB64()
	verifier := randB64()
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	done := make(chan *callbackResult, 1)
	mux := http.NewServeMux()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		res := checkCallback(r, state)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if res.errMsg != "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintf(w, "<html><body><p>jiv sign-in failed: %s. You can close this window.</p></body></html>", res.errMsg)
			logf("authorization response rejected: %s", res.errMsg)
		} else {
			_, _ = fmt.Fprint(w, "<html><body><p>jiv sign-in complete. You can close this window.</p></body></html>")
		}
		// First callback wins, valid or not: a state mismatch aborts the
		// exchange immediately — fail closed rather than wait out the
		// deadline (contract §6).
		select {
		case done <- res:
		default:
		}
	})
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	authURL, err := url.Parse(md.AuthorizationEndpoint)
	if err != nil {
		return nil, errs.New("E_SCHEMA", "authorization endpoint is not a URL", md.AuthorizationEndpoint, "", "")
	}
	q := authURL.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirect)
	q.Set("scope", "openid")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	authURL.RawQuery = q.Encode()
	// The URL goes on its own line so scripts and wrappers can scrape it.
	logf("%s", authURL.String())
	if open == nil {
		open = openBrowser
	}
	if err := open(authURL.String()); err != nil {
		logf("could not open a browser (%v); open the URL above manually", err)
	}

	var cb *callbackResult
	select {
	case cb = <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(loopbackWait):
		return nil, errs.New("E_HOST_UNREACHABLE", "no authorization response before the deadline", redirect,
			"the loopback callback never fired; jiv waited, then gave up rather than hang (contract §6)", "rerun jiv auth login and finish the sign-in")
	}
	if cb.errMsg != "" {
		return nil, errs.New("E_BAD_SIGNATURE", "authorization response rejected", cb.errMsg,
			"a callback whose state does not match the request is treated as an attack: the exchange aborts (contract §6)", "rerun jiv auth login")
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", cb.code)
	form.Set("redirect_uri", redirect)
	form.Set("client_id", clientID)
	form.Set("code_verifier", verifier)
	tokReq, err := http.NewRequestWithContext(ctx, http.MethodPost, md.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errs.Internal(err)
	}
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := derefClient(client).Do(tokReq)
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "token endpoint could not be reached", md.TokenEndpoint, "", "")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, errs.New("E_HOST_UNREACHABLE", "token endpoint refused the exchange",
			fmt.Sprintf("%s returned %d: %s", md.TokenEndpoint, resp.StatusCode, strings.TrimSpace(string(b))), "", "")
	}
	var tokRes struct {
		IDToken string `json:"id_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokRes); err != nil || tokRes.IDToken == "" {
		return nil, errs.New("E_SCHEMA", "token response carries no id_token", md.TokenEndpoint,
			"the exchange needs an OIDC ID token to bind the mint to", "")
	}
	claims, err := verifyIDToken(ctx, client, md, clientID, tokRes.IDToken, time.Now(), nonce)
	if err != nil {
		return nil, err
	}
	return &ExchangeResult{IDToken: tokRes.IDToken, Claims: claims, SessionExpiry: timeFromClaims(claims)}, nil
}

type callbackResult struct {
	code   string
	errMsg string
}

func checkCallback(r *http.Request, state string) *callbackResult {
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		d := q.Get("error_description")
		if d != "" {
			d = ": " + d
		}
		return &callbackResult{errMsg: "provider returned " + e + d}
	}
	if q.Get("state") != state {
		return &callbackResult{errMsg: "state mismatch — the response may be forged or belongs to another login"}
	}
	if q.Get("code") == "" {
		return &callbackResult{errMsg: "no authorization code in the response"}
	}
	return &callbackResult{code: q.Get("code")}
}

// ---- ID token verification ----

// verifyIDToken checks an ID token against the provider's published keys:
// RS256, a known key id, issuer and audience matching, expiry in the
// future, and (for the code flow) the nonce jiv sent.
func verifyIDToken(ctx context.Context, client *http.Client, md *ProviderMetadata, clientID, idToken string, now time.Time, wantNonce string) (map[string]any, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return nil, errs.New("E_SCHEMA", "id_token is not a JWT", fmt.Sprintf("%d dot-separated parts", len(parts)), "", "")
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	hb, err := base64.RawStdEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errs.New("E_SCHEMA", "id_token header is not base64", err.Error(), "", "")
	}
	if err := json.Unmarshal(hb, &header); err != nil {
		return nil, errs.New("E_SCHEMA", "id_token header is not JSON", err.Error(), "", "")
	}
	if header.Alg != "RS256" {
		return nil, errs.New("E_BAD_SIGNATURE", "id_token signing algorithm is not RS256", header.Alg,
			"jiv verifies RS256 ID tokens against the issuer's published JWKS", "configure the provider to sign RS256")
	}
	if header.Kid == "" {
		return nil, errs.New("E_BAD_SIGNATURE", "id_token names no key id", parts[0], "", "")
	}
	keys, err := fetchJWKS(ctx, client, md.JWKSURI)
	if err != nil {
		return nil, err
	}
	key, ok := keys[header.Kid]
	if !ok {
		return nil, errs.New("E_BAD_SIGNATURE", "id_token key id is not in the issuer's JWKS", header.Kid,
			"only keys the issuer publishes may sign tokens jiv verifies", "")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errs.New("E_BAD_SIGNATURE", "id_token signature is not base64url", err.Error(), "", "")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return nil, errs.New("E_BAD_SIGNATURE", "id_token signature does not verify", header.Kid,
			"a token that fails the issuer's own key must never mint anything (Article VII)", "")
	}
	var claims map[string]any
	pb, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errs.New("E_SCHEMA", "id_token payload is not base64url", err.Error(), "", "")
	}
	dec := json.NewDecoder(strings.NewReader(string(pb)))
	dec.UseNumber()
	if err := dec.Decode(&claims); err != nil {
		return nil, errs.New("E_SCHEMA", "id_token payload is not JSON", err.Error(), "", "")
	}
	if iss, _ := claims["iss"].(string); iss != md.Issuer {
		return nil, errs.New("E_ISSUER_UNTRUSTED", "id_token issuer does not match discovery", fmt.Sprint(claims["iss"]),
			fmt.Sprintf("tokens are only valid from %s (contract §7)", md.Issuer), "")
	}
	switch aud := claims["aud"].(type) {
	case string:
		if aud != clientID {
			return nil, errs.New("E_SCHEMA", "id_token audience is not this client", aud,
				"jiv registers as an OIDC client; tokens minted for other clients are not ours", "")
		}
	case []any:
		found := false
		for _, a := range aud {
			if s, ok := a.(string); ok && s == clientID {
				found = true
			}
		}
		if !found {
			return nil, errs.New("E_SCHEMA", "id_token audience does not include this client", fmt.Sprint(claims["aud"]), "", "")
		}
	default:
		return nil, errs.New("E_SCHEMA", "id_token has no audience claim", "", "OIDC requires aud", "")
	}
	exp := timeFromClaims(claims)
	if !now.Before(exp) {
		return nil, errs.New("E_TOKEN_EXPIRED", "id_token is expired",
			fmt.Sprintf("exp %s, now %s", exp.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339)),
			"an expired session can never mint a token (contract §8)", "sign in again")
	}
	if wantNonce != "" {
		if n, _ := claims["nonce"].(string); n != wantNonce {
			return nil, errs.New("E_BAD_SIGNATURE", "id_token nonce does not match the authorization request", fmt.Sprint(claims["nonce"]),
				"a replayed token bound to a different login must never mint anything", "")
		}
	}
	return claims, nil
}

// timeFromClaims reads the exp claim (a JSON number). OIDC requires exp;
// a token without one returns the zero time, which every caller treats as
// already expired.
func timeFromClaims(claims map[string]any) time.Time {
	n, ok := claims["exp"].(json.Number)
	if !ok {
		return time.Time{}
	}
	secs, err := n.Int64()
	if err != nil {
		return time.Time{}
	}
	return time.Unix(secs, 0)
}

func fetchJWKS(ctx context.Context, client *http.Client, jwksURI string) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return nil, errs.Internal(err)
	}
	resp, err := derefClient(client).Do(req)
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "JWKS could not be fetched", jwksURI, "", "")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errs.New("E_HOST_UNREACHABLE", "JWKS request failed",
			fmt.Sprintf("%s returned %d", jwksURI, resp.StatusCode), "", "")
	}
	var doc struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, errs.New("E_SCHEMA", "JWKS is not valid JSON", err.Error(), "", "")
	}
	out := map[string]*rsa.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kty != "RSA" || k.Kid == "" {
			continue
		}
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil || len(eb) > 4 || len(eb) == 0 {
			continue
		}
		e := 0
		for _, b := range eb {
			e = e<<8 | int(b)
		}
		out[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}
	}
	if len(out) == 0 {
		return nil, errs.New("E_SCHEMA", "JWKS holds no usable RSA keys", jwksURI, "", "")
	}
	return out, nil
}

// PrincipalFromClaims resolves the delegating human from ID token claims:
// email when the provider asserts one, otherwise the subject (contract §3,
// "the principal is the human the agent acts for").
func PrincipalFromClaims(claims map[string]any) (principal, source string) {
	if email, ok := claims["email"].(string); ok && email != "" {
		return "user:" + email, "email"
	}
	return "user:" + fmt.Sprint(claims["sub"]), "sub"
}

// ---- small helpers ----

func randB64() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand failing is unrecoverable
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// openBrowser opens the authorization URL in the desktop browser, trying
// the platform launchers. Failure is non-fatal: the URL is printed and
// the user can open it manually.
func openBrowser(authURL string) error {
	switch runtime.GOOS {
	case "darwin":
		return runLauncher("open", authURL)
	case "windows":
		return runLauncher("rundll32", "url.dll,FileProtocolHandler "+authURL)
	default:
		for _, launcher := range []string{"xdg-open"} {
			if _, err := exec.LookPath(launcher); err == nil {
				return runLauncher(launcher, authURL)
			}
		}
	}
	return errors.New("no browser launcher found")
}

func runLauncher(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	return cmd.Start()
}
