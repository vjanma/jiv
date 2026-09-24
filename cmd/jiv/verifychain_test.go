// WS1.2 CLI acceptance: verify-chain and key-export are tooling commands
// (like init/admin, not verbs — BUILD-PLAN §8 Article X gate). verify-chain
// runs outside any repo: it reads only the ledger file and a public key
// bundle, never the private keystore.
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// usageLines renders the help text so tests can assert the tooling
// commands are documented.
func usageLines(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	usage(&b)
	return b.String()
}

func TestVerifyChainAndKeyExport(t *testing.T) {
	// Help documents both tooling commands.
	h := usageLines(t)
	if !strings.Contains(h, "verify-chain") || !strings.Contains(h, "key-export") {
		t.Fatal("usage must document verify-chain and key-export")
	}

	// verify-chain outside any repo, missing ledger: named invocation error.
	var out bytes.Buffer
	if code := run([]string{"verify-chain", "--ledger", "/nonexistent/ledger.db"}, nil, &out, &out); code != 1 {
		t.Fatalf("missing ledger must exit 1, got %d: %s", code, out.String())
	}
	var e map[string]any
	if err := json.Unmarshal(out.Bytes(), &e); err != nil || e["code"] != "E_SCHEMA" {
		t.Fatalf("missing ledger must be E_SCHEMA: %s", out.String())
	}

	// A real ledger: init + intend through the CLI (as in TestCLIRoundTrip).
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/a.txt"), []byte("one\n"), 0o644)
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	t.Setenv("JIV_PRINCIPAL", "user:offline@example.com")

	call := func(args ...string) (int, map[string]any) {
		var o bytes.Buffer
		code := run(args, strings.NewReader(""), &o, &o)
		var m map[string]any
		if err := json.Unmarshal(o.Bytes(), &m); err != nil {
			t.Fatalf("%v: non-JSON output (%d): %s", args, code, o.String())
		}
		return code, m
	}
	if code, m := call("init"); code != 0 {
		t.Fatalf("init: %d %v", code, m)
	}
	if code, m := call("intend", "offline check", "--footprint", "src/**"); code != 0 {
		t.Fatalf("intend: %d %v", code, m)
	}

	// key-export writes ONLY public material — no private halves anywhere
	// in the bundle file.
	bundle := filepath.Join(dir, "..", "keys.public.json")
	code, m := call("key-export", "--out", bundle)
	if code != 0 || m["identities"].(float64) < 1 {
		t.Fatalf("key-export: %d %v", code, m)
	}
	b, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "private") {
		t.Fatal("the public bundle must never carry private key material")
	}
	var parsed struct {
		Keys []struct {
			Identity  string `json:"identity"`
			Public    string `json:"public"`
			Algorithm string `json:"algorithm"`
			Issuer    string `json:"issuer"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(b, &parsed); err != nil || len(parsed.Keys) == 0 {
		t.Fatalf("bundle shape: %s", string(b))
	}
	if parsed.Keys[0].Identity == "" || parsed.Keys[0].Public == "" || parsed.Keys[0].Algorithm != "ed25519" {
		t.Fatalf("bundle entry incomplete: %+v", parsed.Keys[0])
	}

	// verify-chain with the bundle: chain ok, signatures checked.
	code, m = call("verify-chain", "--keys", bundle)
	if code != 0 || m["ok"] != true || m["signatures_checked"] != true || m["chain"] != "ok" {
		t.Fatalf("verify-chain: %d %v", code, m)
	}

	// Without a bundle: chain-only, honestly unchecked signatures.
	code, m = call("verify-chain")
	if code != 0 || m["ok"] != true || m["signatures_checked"] != false {
		t.Fatalf("chain-only verify-chain: %d %v", code, m)
	}

	// Unknown flag: closed flag set (Article VII).
	if code, m := call("verify-chain", "--nope"); code != 1 || m["code"] != "E_SCHEMA" {
		t.Fatalf("unknown flag: %d %v", code, m)
	}
}
