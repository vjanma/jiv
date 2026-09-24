package identity

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/identity/oidctest"
)

// AC: discovery returns the provider's endpoints, and the exact-issuer
// rule (contract §6) rejects metadata whose issuer differs from the
// discovery URL.
func TestDiscover(t *testing.T) {
	p := newTestProvider(t)
	defer p.Close()
	md, err := Discover(context.Background(), http.DefaultClient, p.URL())
	if err != nil {
		t.Fatal(err)
	}
	if md.Issuer != p.URL() || md.AuthorizationEndpoint != p.URL()+"/authorize" ||
		md.TokenEndpoint != p.URL()+"/token" || md.JWKSURI != p.URL()+"/.well-known/jwks.json" {
		t.Fatalf("metadata mismatch: %+v", md)
	}
	p.IssuerOverride = "https://elsewhere.example.com"
	if _, err := Discover(context.Background(), http.DefaultClient, p.URL()); err == nil {
		t.Fatal("metadata issuer different from discovery URL accepted")
	}
}

func newTestProvider(t *testing.T) *oidctest.Provider {
	t.Helper()
	p, err := oidctest.New("jiv-cli")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// AC: the loopback exchange (authorization code + PKCE) yields a verified
// ID token whose session expiry is the ID token's exp (contract §6).
func TestExchangeLoopbackRoundTrip(t *testing.T) {
	p := newTestProvider(t)
	defer p.Close()
	md, err := Discover(context.Background(), http.DefaultClient, p.URL())
	if err != nil {
		t.Fatal(err)
	}
	// The test is the browser: open the URL, follow the provider's redirect.
	browser := func(authURL string) error {
		resp, err := http.Get(authURL) //nolint:gosec // test URL from our own provider
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body) // drained
		return nil
	}
	res, err := ExchangeLoopback(context.Background(), http.DefaultClient, md, "jiv-cli", browser, func(string, ...any) {})
	if err != nil {
		t.Fatalf("loopback exchange: %v", err)
	}
	if res.SessionExpiry.Before(time.Now()) {
		t.Fatalf("session expiry %v not in the future", res.SessionExpiry)
	}
	if res.Claims["email"] != "vj@example.com" {
		t.Fatalf("email claim: %v", res.Claims["email"])
	}
}

// The loopback listener validates the state parameter: a forged callback
// (state rewritten between the provider redirect and the callback, the
// foreign-authorization-response attack) never completes the exchange.
func TestExchangeLoopbackForgedState(t *testing.T) {
	p := newTestProvider(t)
	defer p.Close()
	md, err := Discover(context.Background(), http.DefaultClient, p.URL())
	if err != nil {
		t.Fatal(err)
	}
	browser := func(authURL string) error {
		req, _ := http.NewRequest("GET", authURL, nil)
		// Do not follow the redirect automatically; rewrite its state.
		noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		resp, err := noRedirect.Do(req) //nolint:gosec // test URL
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body) // drained
		loc, err := resp.Location()
		if err != nil {
			return err
		}
		q := loc.Query()
		q.Set("state", "forged-state")
		loc.RawQuery = q.Encode()
		forged, err := http.Get(loc.String()) //nolint:gosec // test URL
		if err != nil {
			return err
		}
		defer forged.Body.Close()
		_, _ = io.Copy(io.Discard, forged.Body) // drained
		return nil
	}
	if _, err := ExchangeLoopback(context.Background(), http.DefaultClient, md, "jiv-cli", browser, func(string, ...any) {}); err == nil {
		t.Fatal("exchange completed with a forged state")
	}
}

// AC: the headless path verifies the presented ID token — right issuer,
// audience, and time; rejections are named.
func TestExchangeIDTokenAndVerifyIDToken(t *testing.T) {
	p := newTestProvider(t)
	defer p.Close()
	md, err := Discover(context.Background(), http.DefaultClient, p.URL())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	good, err := p.IDToken("user-1", "vj@example.com", now.Add(-time.Minute), now.Add(time.Hour), "jiv-cli", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := ExchangeIDToken(context.Background(), http.DefaultClient, md, "jiv-cli", good, now)
	if err != nil {
		t.Fatalf("valid ID token refused: %v", err)
	}
	if res.Claims["sub"] != "user-1" {
		t.Fatalf("sub claim: %v", res.Claims["sub"])
	}

	negatives := []struct {
		name  string
		token func() (string, error)
		code  string
	}{
		{"expired", func() (string, error) {
			return p.IDToken("user-1", "e@x.com", now.Add(-2*time.Hour), now.Add(-time.Hour), "jiv-cli", "")
		}, "E_TOKEN_EXPIRED"},
		{"wrong audience", func() (string, error) {
			return p.Sign(map[string]any{"iss": p.URL(), "sub": "u", "aud": "other-client", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
		}, "E_SCHEMA"},
		{"wrong issuer", func() (string, error) {
			return p.Sign(map[string]any{"iss": "https://elsewhere.example.com", "sub": "u", "aud": "jiv-cli", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
		}, "E_ISSUER_UNTRUSTED"},
		{"signed by a different key", func() (string, error) {
			other, err := oidctest.New("jiv-cli")
			if err != nil {
				return "", err
			}
			defer other.Close()
			return other.Sign(map[string]any{"iss": p.URL(), "sub": "u", "aud": "jiv-cli", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
		}, "E_BAD_SIGNATURE"},
		{"alg confusion", func() (string, error) {
			hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
			return p.SignRaw(hdr, map[string]any{"iss": p.URL(), "sub": "u", "aud": "jiv-cli", "exp": now.Add(time.Hour).Unix()})
		}, "E_BAD_SIGNATURE"},
		{"malformed", func() (string, error) { return "not.a.jwt", nil }, "E_SCHEMA"},
	}
	for _, c := range negatives {
		raw, err := c.token()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ExchangeIDToken(context.Background(), http.DefaultClient, md, "jiv-cli", raw, now); !errs.Is(err, c.code) {
			t.Fatalf("%s: want %s, got %v", c.name, c.code, err)
		}
	}
}
