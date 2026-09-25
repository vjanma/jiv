// WS1.2 round-trip test (NFR-03, SC-04): the implementation produces a
// signed ledger and exports a public key bundle; an INDEPENDENT verifier —
// tools/verifychain/verifychain.py, pure python3 stdlib sharing no code
// with this tree — verifies the chain and every signature from those two
// public artifacts alone, and refuses tampered ledgers. This is the
// acceptance half of "any implementation shall be able to verify the chain
// and every signature offline with public tooling only" and the ancestor
// of SC-04's independent-verification mechanism.
package ledger_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/sign"
)

// scriptPath locates the independent verifier relative to this package.
const scriptPath = "../../tools/verifychain/verifychain.py"

// writeSignedLedger builds a real ledger file at dir/ledger.db with n
// nodes signed by two identities, exports the public key bundle beside
// it, closes the store, and returns both paths.
func writeSignedLedger(t *testing.T, dir string, n int) (ledgerPath, bundlePath string) {
	t.Helper()
	ledgerPath = filepath.Join(dir, "ledger.db")
	s, err := ledger.Open(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	ks, err := sign.OpenKeystore(filepath.Join(dir, "keys"))
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"user:roundtrip@example.com", "agent:roundtrip/worker"}
	prev := ""
	for i := 0; i < n; i++ {
		payload, err := canon.Value(map[string]any{
			"_type":         "https://in-toto.io/Statement/v1",
			"predicateType": "https://jiv.dev/intent/v0",
			"predicate":     map[string]any{"k": fmt.Sprintf("node-%d", i)},
		})
		if err != nil {
			t.Fatal(err)
		}
		sg, err := ks.SignerFor(ids[i%len(ids)])
		if err != nil {
			t.Fatal(err)
		}
		env, err := sg.Sign(payload)
		if err != nil {
			t.Fatal(err)
		}
		id := digest.NodeID(payload)
		if _, err := s.Append(context.Background(), ledger.Entry{
			ID: id, Kind: "intent", Prev: prev,
			Envelope: env.Bytes(), Statement: payload,
			Created: time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
		}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		prev = id
	}
	bundle, err := ks.ExportPublic()
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	bundlePath = filepath.Join(dir, "keys.public.json")
	if err := os.WriteFile(bundlePath, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return ledgerPath, bundlePath
}

// tamper reopens the ledger without jiv's append-only guards and runs one
// SQL statement — the out-of-band modification NFR-03 must detect.
func tamper(t *testing.T, path, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, trig := range []string{"nodes_no_update", "nodes_no_delete"} {
		if _, err := db.Exec("DROP TRIGGER IF EXISTS " + trig); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// runScript runs the independent verifier and returns its exit code and
// parsed stdout JSON. A missing python3 is a hard failure: the independent
// path is the test, and skipping it would fake the green.
func runScript(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Fatalf("python3 is required for the independent verification path (NFR-03/SC-04): %v", err)
	}
	cmd := exec.Command("python3", append([]string{scriptPath}, args...)...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("script did not run: %v (stderr: %s)", err, errb.String())
		}
		code = exitErr.ExitCode()
	}
	var m map[string]any
	if e := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &m); e != nil {
		t.Fatalf("script stdout is not JSON (exit %d): %s\nstderr: %s", code, out.String(), errb.String())
	}
	return code, m
}

func TestRoundTripIndependentScriptVerifies(t *testing.T) {
	dir := t.TempDir()
	ledgerPath, bundlePath := writeSignedLedger(t, dir, 3)
	code, m := runScript(t, "--ledger", ledgerPath, "--keys", bundlePath)
	if code != 0 || m["ok"] != true {
		t.Fatalf("independent script must accept the implementation's ledger (exit %d): %v", code, m)
	}
	if m["nodes"].(float64) != 3 {
		t.Fatalf("expected 3 nodes in the report, got %v", m["nodes"])
	}
	// Chain-only mode verifies the chain and honestly reports unchecked signatures.
	code, m = runScript(t, "--ledger", ledgerPath)
	if code != 0 || m["ok"] != true || m["signatures_checked"] != false {
		t.Fatalf("chain-only run: exit %d, %v", code, m)
	}
}

func TestRoundTripScriptRejectsTamperedStatement(t *testing.T) {
	dir := t.TempDir()
	ledgerPath, bundlePath := writeSignedLedger(t, dir, 3)
	tamper(t, ledgerPath, `UPDATE nodes SET statement = replace(statement, 'node-1', 'node-X') WHERE seq = 2`)
	code, m := runScript(t, "--ledger", ledgerPath, "--keys", bundlePath)
	if code != 1 || m["ok"] != false {
		t.Fatalf("tampered statement must fail (exit %d): %v", code, m)
	}
	if !strings.Contains(fmt.Sprint(m["detail"]), "2") {
		t.Fatalf("the report must name the first bad sequence, got %v", m)
	}
}

func TestRoundTripScriptRejectsTamperedSignature(t *testing.T) {
	dir := t.TempDir()
	ledgerPath, bundlePath := writeSignedLedger(t, dir, 3)
	// A structurally valid envelope whose signature bytes are wrong: the
	// signature no longer verifies against the bundle's public key.
	forged, err := json.Marshal(sign.Envelope{
		PayloadType: sign.PayloadType,
		Payload:     base64.StdEncoding.EncodeToString([]byte(`{}"`)),
		Signatures:  []sign.Signature{{KeyID: "user:roundtrip@example.com", Sig: base64.StdEncoding.EncodeToString(make([]byte, 64))}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tamper(t, ledgerPath, `UPDATE nodes SET envelope = ? WHERE seq = 3`, forged)
	code, m := runScript(t, "--ledger", ledgerPath, "--keys", bundlePath)
	if code != 1 || m["ok"] != false {
		t.Fatalf("tampered signature must fail (exit %d): %v", code, m)
	}
}

func TestRoundTripScriptRejectsBrokenChain(t *testing.T) {
	dir := t.TempDir()
	ledgerPath, _ := writeSignedLedger(t, dir, 3)
	// Splice: point node 3's prev at node 1 (threat row 5).
	tamper(t, ledgerPath, `UPDATE nodes SET prev = (SELECT id FROM nodes WHERE seq = 1) WHERE seq = 3`)
	code, m := runScript(t, "--ledger", ledgerPath)
	if code != 1 || m["ok"] != false {
		t.Fatalf("spliced chain must fail (exit %d): %v", code, m)
	}
}

func TestRoundTripScriptSelfTest(t *testing.T) {
	// The script carries its own RFC 8032 Ed25519 test vectors so its
	// crypto is demonstrably correct independent of jiv.
	code, m := runScript(t, "--self-test")
	if code != 0 || m["ok"] != true {
		t.Fatalf("script self-test failed (exit %d): %v", code, m)
	}
}
