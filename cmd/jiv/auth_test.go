package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/identity/oidctest"
	"jiv.dev/jiv/internal/ledger"
)

// setupAuthRepo initializes a repo whose principal matches the test IdP's
// email-derived identity, and registers an agent ceiling.
func setupAuthRepo(t *testing.T, agentsJSON string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(dir, 0o755) //nolint:errcheck // test setup
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "init", "--allow-empty")
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) }) //nolint:errcheck // restore
	os.Chdir(dir)                      //nolint:errcheck // test setup
	t.Setenv("JIV_PRINCIPAL", "user:cli@example.com")
	if code, m := callCLI(t, "init"); code != 0 {
		t.Fatalf("init failed: %v", m)
	}
	// The agents registry is repo-local state the human maintains (the
	// contract's ceiling); the test writes it directly.
	if agentsJSON != "" {
		if err := os.WriteFile(filepath.Join(dir, ".jiv", "agents.json"), []byte(agentsJSON), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func callCLI(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	var out bytes.Buffer
	code := run(args, strings.NewReader(""), &out, &out)
	var m map[string]any
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatalf("%v: non-JSON output (%d): %s", args, code, out.String())
	}
	return code, m
}

func nodeCount(t *testing.T, dir string) int {
	t.Helper()
	store, err := ledger.Open(filepath.Join(dir, ".jiv", "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	n := 0
	if err := store.Scan(context.Background(), "", func(ledger.Row) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	return n
}

const authScope = `[{"verb":"intend","path":"**"}]`

// AC (contract §6): jiv auth login exchanges an OIDC session (here: a
// presented ID token against the in-process provider) for a scoped agent
// token; the bearer credential lands on disk git-ignored with the mint
// audit recorded, and a presented token authorizes a real ledger write.
func TestAuthLoginHeadlessRoundTrip(t *testing.T) {
	dir := setupAuthRepo(t, `{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":[{"verb":"intend","path":"**"}]}]}`)
	p, err := oidctest.New("jiv-cli")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	idTok, err := p.IDToken("user-1", "cli@example.com", time.Now().Add(-time.Minute), time.Now().Add(time.Hour), "jiv-cli", "")
	if err != nil {
		t.Fatal(err)
	}
	code, m := callCLI(t, "auth", "login", "--issuer", p.URL(), "--agent", "agent:claude-code/run-42",
		"--scope", authScope, "--id-token", idTok)
	if code != 0 {
		t.Fatalf("auth login: %d %v", code, m)
	}
	if m["principal"] != "user:cli@example.com" || m["principal_source"] != "email" {
		t.Fatalf("principal resolution: %v", m)
	}
	if m["agent_id"] != "agent:claude-code/run-42" {
		t.Fatalf("agent_id claim: %v", m)
	}
	// The mint is an audit entry (contract §4): the ledger holds an audit
	// node whose action is token-mint, so why/provenance can answer for it.
	foundAudit := false
	func() {
		store, err := ledger.Open(filepath.Join(dir, ".jiv", "ledger.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		err = store.Scan(context.Background(), "", func(row ledger.Row) error {
			if row.Kind != "audit" {
				return nil
			}
			var stmt map[string]any
			if err := json.Unmarshal(row.Statement, &stmt); err != nil {
				return err
			}
			pred, _ := stmt["predicate"].(map[string]any)
			action, _ := pred["action"].(string)
			if action == "token-mint" {
				foundAudit = true
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}()
	if !foundAudit {
		t.Fatal("the mint is not recorded as an audit entry with action token-mint")
	}
	tokPath := filepath.Join(dir, ".jiv", "token")
	raw, err := os.ReadFile(tokPath)
	if err != nil {
		t.Fatalf("token file missing: %v", err)
	}
	if m["token"] != strings.TrimSpace(string(raw)) {
		t.Fatal("output token differs from the token file")
	}
	st, err := os.Stat(tokPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("token file permissions: %v %v", st, err)
	}
	gitOut, err := execGit(dir, "status", "--porcelain")
	if err != nil || strings.Contains(gitOut, ".jiv/token") {
		t.Fatalf("token file not git-ignored: %q (%v)", gitOut, err)
	}
	// Every write is verified: an intent under the presented token succeeds.
	t.Setenv("JIV_TOKEN", string(raw))
	before := nodeCount(t, dir)
	if code, m := callCLI(t, "intend", "delegated goal", "--footprint", "src/**"); code != 0 {
		t.Fatalf("intend under token: %d %v", code, m)
	}
	if after := nodeCount(t, dir); after <= before {
		t.Fatalf("intent not recorded (%d -> %d)", before, after)
	}
}

func execGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// AC: expiry is enforced by the verifier against its clock — a token
// minted under one JIV_NOW refuses writes once the clock passes its
// expiry, with nothing recorded (contract §4, §8).
func TestAuthLoginExpiredTokenRefused(t *testing.T) {
	dir := setupAuthRepo(t, `{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":[{"verb":"intend","path":"**"}]}]}`)
	p, err := oidctest.New("jiv-cli")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	t0 := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	os.Setenv("JIV_NOW", t0.Format(time.RFC3339)) //nolint:errcheck // test env
	defer os.Unsetenv("JIV_NOW")                  //nolint:errcheck // test env
	idTok, err := p.IDToken("user-1", "cli@example.com", t0.Add(-time.Minute), t0.Add(time.Hour), "jiv-cli", "")
	if err != nil {
		t.Fatal(err)
	}
	code, m := callCLI(t, "auth", "login", "--issuer", p.URL(), "--agent", "agent:claude-code/run-42",
		"--scope", authScope, "--id-token", idTok)
	if code != 0 {
		t.Fatalf("auth login under fixed clock: %d %v", code, m)
	}
	if expiry, ok := m["expiry"].(string); !ok || expiry != t0.Add(time.Hour).UTC().Format(time.RFC3339) {
		t.Fatalf("expiry claim %v is not the bounded session expiry", m["expiry"])
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".jiv", "token"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JIV_TOKEN", string(raw))
	before := nodeCount(t, dir)
	os.Setenv("JIV_NOW", t0.Add(2*time.Hour).Format(time.RFC3339)) //nolint:errcheck // test env
	code, m = callCLI(t, "intend", "too late", "--footprint", "src/**")
	if code != 1 || m["code"] != "E_TOKEN_EXPIRED" {
		t.Fatalf("write after expiry: %d %v", code, m)
	}
	if after := nodeCount(t, dir); after != before {
		t.Fatalf("refused write recorded something (%d -> %d)", before, after)
	}
}

// AC: the intersection rule denies a scope-exceeding write with
// E_SCOPE_EXCEEDED and nothing recorded (contract §3, Article VII).
func TestAuthLoginScopeExceededRefused(t *testing.T) {
	// The agent's ceiling covers only verify — the granted intend can never
	// take effect (grant ⊄ ceiling).
	dir := setupAuthRepo(t, `{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":[{"verb":"verify","path":"**"}]}]}`)
	p, err := oidctest.New("jiv-cli")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	idTok, err := p.IDToken("user-1", "cli@example.com", time.Now().Add(-time.Minute), time.Now().Add(time.Hour), "jiv-cli", "")
	if err != nil {
		t.Fatal(err)
	}
	code, m := callCLI(t, "auth", "login", "--issuer", p.URL(), "--agent", "agent:claude-code/run-42",
		"--scope", authScope, "--id-token", idTok)
	if code != 0 {
		t.Fatalf("auth login: %d %v", code, m)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".jiv", "token"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JIV_TOKEN", string(raw))
	before := nodeCount(t, dir)
	code, m = callCLI(t, "intend", "outside the ceiling", "--footprint", "src/**")
	if code != 1 || m["code"] != "E_SCOPE_EXCEEDED" {
		t.Fatalf("write outside the agent ceiling: %d %v", code, m)
	}
	if after := nodeCount(t, dir); after != before {
		t.Fatalf("refused write recorded something (%d -> %d)", before, after)
	}
}

// AC (contract §6): the interactive path is the loopback authorization-code
// flow with PKCE; the CLI drives it end to end through the in-process
// provider, with the test acting as the browser.
func TestAuthLoginLoopbackThroughCLI(t *testing.T) {
	setupAuthRepo(t, `{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":[{"verb":"intend","path":"**"}]}]}`)
	p, err := oidctest.New("jiv-cli")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.WithUser("user-1", "cli@example.com") // the repo principal this CLI test signs in as
	var errBuf bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- run([]string{"auth", "login", "--issuer", p.URL(), "--agent", "agent:claude-code/run-42",
			"--scope", authScope, "--timeout", "2m"},
			strings.NewReader(""), &bytes.Buffer{}, &errBuf)
	}()
	// Poll stderr for the authorization URL, then act as the browser.
	var authURL string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, line := range strings.Split(errBuf.String(), "\n") {
			if strings.HasPrefix(line, "http://127.0.0.1") || strings.HasPrefix(line, "http://localhost") {
				authURL = strings.TrimSpace(line)
			}
		}
		if authURL != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if authURL == "" {
		t.Fatalf("no authorization URL on stderr: %q", errBuf.String())
	}
	resp, err := http.Get(authURL) //nolint:gosec // test URL from our own provider
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("loopback login exited %d, stderr: %s", code, errBuf.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("loopback login did not finish; stderr: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(".jiv", "token")); err != nil {
		t.Fatalf("token file missing after loopback login: %v", err)
	}
}

// A malformed --scope is a teaching error before anything is minted, and an
// unparsable agent registry is a hard error, not a silent empty registry
// (fail closed, Article VII).
func TestAuthLoginBadInputs(t *testing.T) {
	setupAuthRepo(t, "")
	p, err := oidctest.New("jiv-cli")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	idTok, err := p.IDToken("user-1", "cli@example.com", time.Now().Add(-time.Minute), time.Now().Add(time.Hour), "jiv-cli", "")
	if err != nil {
		t.Fatal(err)
	}
	code, m := callCLI(t, "auth", "login", "--issuer", p.URL(), "--agent", "agent:x/1",
		"--scope", `[{"verb":"init","path":"**"}]`, "--id-token", idTok)
	if code != 1 || m["code"] != "E_SCHEMA" {
		t.Fatalf("init grant accepted: %d %v", code, m)
	}
	if err := os.WriteFile(filepath.Join(".jiv", "agents.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _ = callCLI(t, "auth", "login", "--issuer", p.URL(), "--agent", "agent:x/1",
		"--scope", authScope, "--id-token", idTok)
	if code == 0 {
		t.Fatal("malformed agents registry accepted")
	}
}
