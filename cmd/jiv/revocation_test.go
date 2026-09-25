package main

// WS3.3 end to end (contract §5): `jiv auth revoke` records the
// revocation in the ledger; the revoked token is refused on the next
// write with E_TOKEN_REVOKED and the refusal records nothing (Article
// VII); writes made before the revocation stand untouched.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/identity/oidctest"
	"jiv.dev/jiv/internal/ledger"
)

// loginMintsToken runs the headless login flow and returns the minted
// token envelope (mirroring TestAuthLoginHeadlessRoundTrip).
func loginMintsToken(t *testing.T, dir string) string {
	t.Helper()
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
	return m["token"].(string)
}

// auditActions reads the action of every audit node in the ledger.
func auditActions(t *testing.T, dir string) []string {
	t.Helper()
	store, err := ledger.Open(dir + "/.jiv/ledger.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var actions []string
	err = store.Scan(context.Background(), "audit", func(row ledger.Row) error {
		var stmt map[string]any
		if err := json.Unmarshal(row.Statement, &stmt); err != nil {
			return err
		}
		pred, _ := stmt["predicate"].(map[string]any)
		action, _ := pred["action"].(string)
		actions = append(actions, action)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return actions
}

// AC (contract §5): writes attempted with a revoked token after the
// revocation time are refused with E_TOKEN_REVOKED; a refusal records
// nothing; the revocation itself is one audit node the ledger carries.
func TestAuthRevokeRefusesSubsequentWrites(t *testing.T) {
	dir := setupAuthRepo(t, `{"version":1,"agents":[{"pattern":"agent:claude-code/*","ceiling":[{"verb":"intend","path":"**"}]}]}`)
	tok := loginMintsToken(t, dir)

	// A write under the token succeeds (the mint is audited too).
	t.Setenv("JIV_TOKEN", tok)
	if code, m := callCLI(t, "intend", "pre-revocation goal", "--footprint", "src/**"); code != 0 {
		t.Fatalf("intend under a live token: %d %v", code, m)
	}
	actions := auditActions(t, dir)
	if len(actions) != 1 || actions[0] != "token-mint" {
		t.Fatalf("want only the mint audit, got %v", actions)
	}
	before := nodeCount(t, dir)

	// Revoke the token's pair on the bootstrap surface.
	code, m := callCLI(t, "auth", "revoke", "--agent", "agent:claude-code/run-42", "--reason", "session ended")
	if code != 0 {
		t.Fatalf("auth revoke: %d %v", code, m)
	}
	if m["agent_id"] != "agent:claude-code/run-42" || m["principal"] != "user:cli@example.com" {
		t.Fatalf("revoke names the wrong pair: %v", m)
	}
	if rev, _ := m["revoked_at"].(string); rev == "" {
		t.Fatalf("the revocation carries no time: %v", m)
	}
	if _, ok := m["revocation"].(string); !ok {
		t.Fatalf("the revocation carries no audit node id: %v", m)
	}
	// The revocation is exactly one audit node with the record's action.
	if got := nodeCount(t, dir); got != before+1 {
		t.Fatalf("node count after revoke = %d, want %d (+1 audit node)", got, before+1)
	}
	actions = auditActions(t, dir)
	if len(actions) != 2 || actions[len(actions)-1] != "token-revoke" {
		t.Fatalf("want the revocation recorded as an audit action token-revoke, got %v", actions)
	}

	// The refused write records nothing (Article VII) and names the error.
	code, m = callCLI(t, "intend", "post-revocation goal", "--footprint", "src/**")
	if code == 0 {
		t.Fatalf("the revoked token wrote: %v", m)
	}
	if m["code"] != "E_TOKEN_REVOKED" {
		t.Fatalf("want E_TOKEN_REVOKED, got %v", m)
	}
	if got := nodeCount(t, dir); got != before+1 {
		t.Fatalf("a refusal recorded something: node count %d, want %d", got, before+1)
	}

	// The pre-revocation writes stand: the ledger still verifies.
	store, err := ledger.Open(dir + "/.jiv/ledger.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Verify(context.Background()); err != nil {
		t.Fatalf("the ledger no longer verifies after revocation: %v", err)
	}
}

// `jiv auth revoke` fails closed on missing flags and malformed
// identities, with teaching errors (FR-802).
func TestAuthRevokeValidatesInput(t *testing.T) {
	setupAuthRepo(t, "")
	cases := []struct {
		name string
		args []string
		want string // substring of the serialized error
	}{
		{"missing agent", []string{"auth", "revoke", "--reason", "session ended"}, "agent"},
		{"missing reason", []string{"auth", "revoke", "--agent", "agent:claude-code/run-42"}, "reason"},
		{"malformed agent id", []string{"auth", "revoke", "--agent", "claude-code-run-42", "--reason", "session ended"}, "agent:"},
	}
	for _, c := range cases {
		code, m := callCLI(t, c.args...)
		if code == 0 {
			t.Fatalf("%s: revoke exited 0: %v", c.name, m)
		}
		blob, _ := json.Marshal(m)
		if !strings.Contains(string(blob), c.want) {
			t.Fatalf("%s: teaching error missing %q: %s", c.name, c.want, blob)
		}
	}
}
