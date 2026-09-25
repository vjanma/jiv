// WS1.2 acceptance tests (NFR-03, G-7): jiv's own offline verifier walks
// the chain and checks every signature against a public key bundle — never
// the private keystore, never the graph indexes, never policy state.
// The genuinely independent path (a pure-Python script sharing no code with
// the implementation) is tested in internal/ledger/roundtrip_test.go.
package verifychain

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/sign"
)

// buildSignedLedger opens a ledger at dir/ledger.db and appends n nodes
// signed by two identities (principal and agent).
func buildSignedLedger(t *testing.T, dir string, n int) (ledger.Store, *sign.Keystore) {
	t.Helper()
	s, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	ks, err := sign.OpenKeystore(filepath.Join(dir, "keys"))
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"user:offline@example.com", "agent:offline/worker"}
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
	return s, ks
}

// exportBundle writes the keystore's public bundle to dir/keys.public.json —
// the file an unaffiliated verifier would hold.
func exportBundle(t *testing.T, ks *sign.Keystore, dir string) string {
	t.Helper()
	bundle, err := ks.ExportPublic()
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "keys.public.json")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// tamper reopens the ledger without jiv's guards and runs one SQL statement,
// simulating an out-of-band modification (NFR-02 corruption fixtures).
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

func TestRoundTripPublicBundleVerifies(t *testing.T) {
	dir := t.TempDir()
	s, ks := buildSignedLedger(t, dir, 3)
	defer s.Close()
	bundle := exportBundle(t, ks, dir)

	resolver, err := LoadBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), filepath.Join(dir, "ledger.db"), Options{Keys: resolver, KeysSource: bundle})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK || rep.Chain != "ok" || !rep.SignaturesChecked {
		t.Fatalf("report not ok: %+v", rep)
	}
	if rep.Nodes != 3 || len(rep.PerNode) != 3 {
		t.Fatalf("expected 3 nodes, got %+v", rep)
	}
	for i, pn := range rep.PerNode {
		if pn.Chain != "ok" || pn.Signatures != "ok" || len(pn.Signers) != 1 {
			t.Fatalf("node %d: %+v", i, pn)
		}
	}
}

func TestChainOnlyWithoutKeys(t *testing.T) {
	dir := t.TempDir()
	s, _ := buildSignedLedger(t, dir, 2)
	defer s.Close()

	rep, err := Run(context.Background(), filepath.Join(dir, "ledger.db"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK || rep.Chain != "ok" {
		t.Fatalf("chain-only run must verify the chain: %+v", rep)
	}
	if rep.SignaturesChecked {
		t.Fatal("signatures reported checked with no key bundle")
	}
	for _, pn := range rep.PerNode {
		if pn.Signatures != "unchecked" {
			t.Fatalf("signatures must read unchecked, got %+v", pn)
		}
	}
}

func TestDetectsStatementTampering(t *testing.T) {
	dir := t.TempDir()
	s, ks := buildSignedLedger(t, dir, 3)
	path := filepath.Join(dir, "ledger.db")
	s.Close()
	bundle := exportBundle(t, ks, dir)

	// Alter the canonical bytes of node 2: its id no longer matches the
	// digest of the statement (G-7, first bad sequence named).
	tamper(t, path, `UPDATE nodes SET statement = replace(statement, 'node-1', 'node-X') WHERE seq = 2`)

	resolver, err := LoadBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), path, Options{Keys: resolver, KeysSource: bundle})
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK || rep.Chain != "corrupt" || rep.Error != "E_CORRUPT" {
		t.Fatalf("tampered statement must fail E_CORRUPT: %+v", rep)
	}
	if want := fmt.Sprintf("first bad sequence %d", 2); !contains(rep.Detail, want) {
		t.Fatalf("detail must name the first bad sequence %d, got %q", 2, rep.Detail)
	}
}

func TestDetectsSignatureTampering(t *testing.T) {
	dir := t.TempDir()
	s, ks := buildSignedLedger(t, dir, 3)
	path := filepath.Join(dir, "ledger.db")
	s.Close()
	bundle := exportBundle(t, ks, dir)

	// Corrupt node 3's signature in the stored envelope.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	var env []byte
	if err := db.QueryRow(`SELECT envelope FROM nodes WHERE seq = 3`).Scan(&env); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(env, &m); err != nil {
		t.Fatal(err)
	}
	m["signatures"].([]any)[0].(map[string]any)["sig"] = base64.StdEncoding.EncodeToString(make([]byte, 64))
	b, _ := json.Marshal(m)
	tamper(t, path, `UPDATE nodes SET envelope = ? WHERE seq = 3`, b)
	db.Close()

	resolver, err := LoadBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), path, Options{Keys: resolver, KeysSource: bundle})
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK || rep.Error != "E_BAD_SIGNATURE" {
		t.Fatalf("tampered signature must fail E_BAD_SIGNATURE: %+v", rep)
	}
}

func TestDetectsUnknownSigner(t *testing.T) {
	dir := t.TempDir()
	s, ks := buildSignedLedger(t, dir, 2)
	defer s.Close()

	// A bundle holding only one identity cannot vouch for the other
	// signer — unknown signers fail closed (Article VII).
	one, err := ks.ExportPublic()
	if err != nil {
		t.Fatal(err)
	}
	one.Keys = one.Keys[:1]
	b, _ := json.Marshal(one)
	bundle := filepath.Join(dir, "one.json")
	if err := os.WriteFile(bundle, b, 0o644); err != nil {
		t.Fatal(err)
	}
	resolver, err := LoadBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), filepath.Join(dir, "ledger.db"), Options{Keys: resolver, KeysSource: bundle})
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK || rep.Error != "E_UNKNOWN_SIGNER" {
		t.Fatalf("unknown signer must fail closed: %+v", rep)
	}
}

func TestMissingLedgerIsAnInvocationError(t *testing.T) {
	_, err := Run(context.Background(), filepath.Join(t.TempDir(), "absent.db"), Options{})
	if err == nil || errs.Code(err) != "E_SCHEMA" {
		t.Fatalf("missing ledger must be E_SCHEMA, got %v", err)
	}
}

func TestRefusesNonLedgerFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "not-a-ledger.db")
	if err := os.WriteFile(path, []byte("hello, world"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Run(context.Background(), path, Options{})
	if err == nil || errs.Code(err) != "E_CORRUPT" {
		t.Fatalf("a file with no nodes table is not a ledger: got %v", err)
	}
}

func TestEmptyLedgerVerifies(t *testing.T) {
	dir := t.TempDir()
	s, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rep, err := Run(context.Background(), filepath.Join(dir, "ledger.db"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK || rep.Nodes != 0 || rep.Chain != "ok" {
		t.Fatalf("an empty ledger is a valid chain: %+v", rep)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
