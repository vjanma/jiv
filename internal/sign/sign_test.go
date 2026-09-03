package sign

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/fixtures"
	"jiv.dev/jiv/internal/errs"
)

const stmtJSON = `{"_type":"https://in-toto.io/Statement/v1","predicate":{"goal":"x","prev":null},"predicateType":"https://jiv.dev/intent/v0","subject":[{"digest":{"sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},"name":"goal"}]}`

func TestLocalSignerRoundTrip(t *testing.T) {
	ks, err := OpenKeystore(filepath.Join(t.TempDir(), "keys"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := ks.SignerFor("user:vj@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if s.Identity() != "user:vj@example.com" || s.Issuer() != "local-dev" {
		t.Fatalf("identity %q issuer %q", s.Identity(), s.Issuer())
	}
	env, err := s.Sign([]byte(stmtJSON))
	if err != nil {
		t.Fatal(err)
	}
	if env.PayloadType != PayloadType || len(env.Signatures) != 1 || env.Signatures[0].KeyID != "user:vj@example.com" || env.Signatures[0].Issuer != "local-dev" {
		t.Fatalf("envelope %+v", env)
	}
	payload, signers, err := Verify(env, ks)
	if err != nil {
		t.Fatal(err)
	}
	if string(payload) != stmtJSON || len(signers) != 1 || signers[0] != "user:vj@example.com" {
		t.Fatalf("payload %s signers %v", payload, signers)
	}
	// Keys persist: a second keystore over the same dir verifies the same envelope.
	ks2, _ := OpenKeystore(filepath.Join(t.TempDir(), "keys"))
	if _, _, err := Verify(env, ks2); !errs.Is(err, "E_UNKNOWN_SIGNER") {
		t.Fatalf("fresh keystore should not know the key: %v", err)
	}
	ks3, _ := OpenKeystore(ks.Dir())
	if _, _, err := Verify(env, ks3); err != nil {
		t.Fatalf("reopened keystore: %v", err)
	}
}

func TestVerifyRejects(t *testing.T) {
	ks, _ := OpenKeystore(filepath.Join(t.TempDir(), "keys"))
	s, _ := ks.SignerFor("agent:a/1")
	env, _ := s.Sign([]byte(stmtJSON))

	tampered := *env
	tampered.Payload = env.Payload[:len(env.Payload)-4] + "AAA="
	if _, _, err := Verify(&tampered, ks); !errs.Is(err, "E_BAD_SIGNATURE") {
		t.Fatalf("tampered: %v", err)
	}
	unsigned := *env
	unsigned.Signatures = nil
	if _, _, err := Verify(&unsigned, ks); !errs.Is(err, "E_UNSIGNED") {
		t.Fatalf("unsigned: %v", err)
	}
	wrongType := *env
	wrongType.PayloadType = "text/plain"
	if _, _, err := Verify(&wrongType, ks); !errs.Is(err, "E_BAD_SIGNATURE") {
		t.Fatalf("wrong payload type: %v", err)
	}
}

func TestFixtureEnvelopesVerifyWithStaticKeys(t *testing.T) {
	// NFR-04: fixtures produced by the independent generator verify here.
	b, err := fs.ReadFile(fixtures.FS, "conformance/valid-claim.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Keys   map[string]string `json:"keys"`
		Ledger []json.RawMessage `json:"ledger"`
		Input  json.RawMessage   `json:"input"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	keys, err := StaticKeys(f.Keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range append(f.Ledger, f.Input) {
		env, err := ParseEnvelope(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := Verify(env, keys); err != nil {
			t.Fatalf("fixture envelope: %v", err)
		}
	}
}

func TestValidateStatementInToto(t *testing.T) {
	if err := ValidateStatement([]byte(stmtJSON)); err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(stmtJSON, `"subject":[`, `"subject":[],"x":[`, 1)
	if err := ValidateStatement([]byte(bad)); err == nil {
		t.Fatal("statement without subject accepted")
	}
	if err := ValidateStatement([]byte(`{"_type":"https://in-toto.io/Statement/v0.1"}`)); err == nil {
		t.Fatal("v0.1 statement accepted")
	}
}

func TestSigstoreSignerIsNotImplemented(t *testing.T) {
	var s Signer = &SigstoreSigner{}
	if _, err := s.Sign([]byte("x")); !errs.Is(err, "E_NOT_IMPLEMENTED") {
		t.Fatalf("got %v", err)
	}
}

func TestKeyFilesArePrivate(t *testing.T) {
	ks, _ := OpenKeystore(filepath.Join(t.TempDir(), "keys"))
	if _, err := ks.SignerFor("user:a@b"); err != nil {
		t.Fatal(err)
	}
	entries, _ := filepath.Glob(filepath.Join(ks.Dir(), "*.json"))
	if len(entries) != 1 {
		t.Fatalf("expected one key file, got %v", entries)
	}
	info, _ := os.Stat(entries[0])
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v", info.Mode().Perm())
	}
}
