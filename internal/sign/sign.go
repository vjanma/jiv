// Package sign wraps every jiv node in a DSSE envelope over an in-toto v1
// statement (T-13, FR-302, NFR-03, NFR-04). Tonight's Signer is an
// ephemeral Ed25519 key per identity under .jiv/keys/ with issuer
// local-dev; SigstoreSigner is the keyless path and is not implemented.
package sign

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	v1 "github.com/in-toto/attestation/go/v1"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"google.golang.org/protobuf/encoding/protojson"

	"jiv.dev/jiv/internal/errs"
)

// PayloadType is the DSSE payload type for in-toto statements.
const PayloadType = "application/vnd.in-toto+json"

// IssuerLocalDev marks signatures made with keys jiv generated locally.
const IssuerLocalDev = "local-dev"

// Signature is a DSSE signature plus the issuer marker (D-16).
type Signature struct {
	KeyID  string `json:"keyid"`
	Sig    string `json:"sig"`
	Issuer string `json:"issuer,omitempty"`
}

// Envelope is a DSSE envelope. It is field-compatible with dsse.Envelope
// and adds the issuer marker on each signature.
type Envelope struct {
	PayloadType string      `json:"payloadType"`
	Payload     string      `json:"payload"`
	Signatures  []Signature `json:"signatures"`
}

// Bytes renders the envelope as JSON.
func (e *Envelope) Bytes() []byte {
	b, _ := json.Marshal(e)
	return b
}

// DecodePayload returns the payload bytes.
func (e *Envelope) DecodePayload() ([]byte, error) {
	d := dsse.Envelope{Payload: e.Payload}
	return d.DecodeB64Payload()
}

// ParseEnvelope parses envelope JSON, rejecting unknown fields (Article VII).
func ParseEnvelope(raw []byte) (*Envelope, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	var e Envelope
	if err := dec.Decode(&e); err != nil {
		return nil, errs.New("E_SCHEMA", "envelope is not a DSSE envelope", err.Error(),
			"jiv accepts only {payloadType, payload, signatures[{keyid, sig, issuer?}]}",
			`{"payloadType":"application/vnd.in-toto+json","payload":"<base64>","signatures":[{"keyid":"agent:x/1","sig":"<base64>"}]}`)
	}
	return &e, nil
}

// Signer produces envelopes for one identity.
type Signer interface {
	Identity() string
	Issuer() string
	Sign(payload []byte) (*Envelope, error)
}

// KeyResolver maps a keyid (an identity) to its Ed25519 public key.
type KeyResolver interface {
	PublicKey(identity string) (ed25519.PublicKey, bool, error)
}

// ---- local Ed25519 signer and keystore ----

type keyFile struct {
	Identity  string `json:"identity"`
	Issuer    string `json:"issuer"`
	Algorithm string `json:"algorithm"`
	Public    string `json:"public"`
	Private   string `json:"private,omitempty"`
}

// Keystore holds local-dev keys, one file per identity, under a directory.
type Keystore struct {
	dir string
	mu  sync.Mutex
	mem map[string]ed25519.PrivateKey
}

// OpenKeystore opens or creates the key directory.
func OpenKeystore(dir string) (*Keystore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, errs.Internal(err)
	}
	return &Keystore{dir: dir, mem: map[string]ed25519.PrivateKey{}}, nil
}

// Dir returns the key directory.
func (k *Keystore) Dir() string { return k.dir }

var slugRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func slug(identity string) string {
	return slugRe.ReplaceAllString(identity, "_")
}

func (k *Keystore) path(identity string) string {
	return filepath.Join(k.dir, slug(identity)+".json")
}

func (k *Keystore) load(identity string) (ed25519.PrivateKey, ed25519.PublicKey, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if priv, ok := k.mem[identity]; ok {
		return priv, priv.Public().(ed25519.PublicKey), true, nil
	}
	b, err := os.ReadFile(k.path(identity))
	if os.IsNotExist(err) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, errs.Internal(err)
	}
	var f keyFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, nil, false, errs.Internal(err)
	}
	if f.Identity != identity || f.Algorithm != "ed25519" {
		return nil, nil, false, errs.New("E_UNKNOWN_SIGNER", "key file does not match identity", k.path(identity),
			"the file names a different identity or algorithm", "delete the file and let jiv mint a new local-dev key")
	}
	pub, err := base64.StdEncoding.DecodeString(f.Public)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, nil, false, errs.Internal(fmt.Errorf("bad public key in %s", k.path(identity)))
	}
	if f.Private == "" {
		return nil, ed25519.PublicKey(pub), true, nil
	}
	priv, err := base64.StdEncoding.DecodeString(f.Private)
	if err != nil || len(priv) != ed25519.PrivateKeySize {
		return nil, nil, false, errs.Internal(fmt.Errorf("bad private key in %s", k.path(identity)))
	}
	k.mem[identity] = ed25519.PrivateKey(priv)
	return ed25519.PrivateKey(priv), ed25519.PublicKey(pub), true, nil
}

// PublicKey resolves an identity's public key.
func (k *Keystore) PublicKey(identity string) (ed25519.PublicKey, bool, error) {
	_, pub, ok, err := k.load(identity)
	return pub, ok, err
}

// SignerFor returns a signer for identity, minting an ephemeral Ed25519
// key on first use.
func (k *Keystore) SignerFor(identity string) (Signer, error) {
	priv, _, ok, err := k.load(identity)
	if err != nil {
		return nil, err
	}
	if ok && priv == nil {
		return nil, errs.New("E_SIGN_FAILED", "no private key for identity", identity,
			"the keystore holds only the public half of this identity's key", "sign as an identity whose key was minted on this machine")
	}
	if !ok {
		_, priv, err = ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, errs.Internal(err)
		}
		f := keyFile{Identity: identity, Issuer: IssuerLocalDev, Algorithm: "ed25519",
			Public:  base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)),
			Private: base64.StdEncoding.EncodeToString(priv)}
		b, _ := json.MarshalIndent(f, "", "  ")
		if err := os.WriteFile(k.path(identity), b, 0o600); err != nil {
			return nil, errs.Internal(err)
		}
		k.mu.Lock()
		k.mem[identity] = priv
		k.mu.Unlock()
	}
	return &LocalSigner{identity: identity, priv: priv}, nil
}

// Identities lists the identities with keys in the store.
func (k *Keystore) Identities() ([]string, error) {
	entries, err := os.ReadDir(k.dir)
	if err != nil {
		return nil, errs.Internal(err)
	}
	var out []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(k.dir, e.Name()))
		if err != nil {
			continue
		}
		var f keyFile
		if json.Unmarshal(b, &f) == nil && f.Identity != "" {
			out = append(out, f.Identity)
		}
	}
	return out, nil
}

// LocalSigner signs with an Ed25519 key minted by jiv (issuer local-dev).
type LocalSigner struct {
	identity string
	priv     ed25519.PrivateKey
}

// Identity is the keyid.
func (s *LocalSigner) Identity() string { return s.identity }

// Issuer is always local-dev for this signer.
func (s *LocalSigner) Issuer() string { return IssuerLocalDev }

// Sign wraps payload in a DSSE envelope with one signature.
func (s *LocalSigner) Sign(payload []byte) (*Envelope, error) {
	sig := ed25519.Sign(s.priv, dsse.PAE(PayloadType, payload))
	return &Envelope{
		PayloadType: PayloadType,
		Payload:     base64.StdEncoding.EncodeToString(payload),
		Signatures:  []Signature{{KeyID: s.identity, Sig: base64.StdEncoding.EncodeToString(sig), Issuer: IssuerLocalDev}},
	}, nil
}

// SigstoreSigner is the keyless signer bound to an OIDC identity with a
// Fulcio certificate and Rekor log entry (FR-302). TODO(FR-302): implement
// with sigstore-go; until then every call reports E_NOT_IMPLEMENTED and
// local-dev keys stand in.
type SigstoreSigner struct {
	IdentityHint string
}

// Identity returns the hint.
func (s *SigstoreSigner) Identity() string { return s.IdentityHint }

// Issuer is the OIDC issuer once implemented.
func (s *SigstoreSigner) Issuer() string { return "sigstore" }

// Sign is not implemented (FR-302, T-13 keyless path).
func (s *SigstoreSigner) Sign([]byte) (*Envelope, error) {
	return nil, errs.New("E_NOT_IMPLEMENTED", "keyless Sigstore signing is not implemented",
		"SigstoreSigner.Sign", "FR-302 (T-13) calls for a Fulcio certificate bound to the producer's OIDC identity; v0 tonight signs with local-dev Ed25519 keys under .jiv/keys/",
		"omit --signer sigstore; jiv signs with a local-dev key by default")
}

// ---- static keys (fixtures, shared ledgers) ----

type staticKeys map[string]ed25519.PublicKey

// StaticKeys builds a resolver from identity to base64 public key.
func StaticKeys(m map[string]string) (KeyResolver, error) {
	out := staticKeys{}
	for id, b64 := range m {
		b, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(b) != ed25519.PublicKeySize {
			return nil, errs.New("E_UNKNOWN_SIGNER", "bad public key", id, "expected a base64 Ed25519 public key", "")
		}
		out[id] = ed25519.PublicKey(b)
	}
	return out, nil
}

func (s staticKeys) PublicKey(identity string) (ed25519.PublicKey, bool, error) {
	k, ok := s[identity]
	return k, ok, nil
}

// Union resolves through several resolvers in order.
func Union(rs ...KeyResolver) KeyResolver { return union(rs) }

type union []KeyResolver

func (u union) PublicKey(identity string) (ed25519.PublicKey, bool, error) {
	for _, r := range u {
		if r == nil {
			continue
		}
		k, ok, err := r.PublicKey(identity)
		if err != nil || ok {
			return k, ok, err
		}
	}
	return nil, false, nil
}

// ---- verification ----

// Verify checks every signature on the envelope against the resolver and
// returns the payload and the verified signer identities. At least one
// signature is required; any signature that fails, or whose key is
// unknown, rejects the envelope (Article VII).
func Verify(e *Envelope, keys KeyResolver) ([]byte, []string, error) {
	if len(e.Signatures) == 0 {
		return nil, nil, errs.New("E_UNSIGNED", "envelope carries no signatures", "signatures: []",
			"every node is signed by its writer (graph model, FR-302); unsigned input is rejected, never applied best-effort (Article VII)",
			"sign the statement with jiv's local-dev key: the verbs do this for you")
	}
	if e.PayloadType != PayloadType {
		return nil, nil, errs.New("E_BAD_SIGNATURE", "unexpected payload type", e.PayloadType,
			"jiv envelopes carry in-toto statements", `"payloadType":"application/vnd.in-toto+json"`)
	}
	payload, err := e.DecodePayload()
	if err != nil {
		return nil, nil, errs.New("E_BAD_SIGNATURE", "payload is not base64", err.Error(), "DSSE payloads are base64", "")
	}
	pae := dsse.PAE(e.PayloadType, payload)
	var signers []string
	for _, s := range e.Signatures {
		pub, ok, err := keys.PublicKey(s.KeyID)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, errs.New("E_UNKNOWN_SIGNER", "no public key for signer", s.KeyID,
				"the ledger trusts only identities whose keys it holds (.jiv/keys/ or the shared key list)",
				"mint a key for this identity by signing once with it on this machine, or import its public key")
		}
		sig, err := base64.StdEncoding.DecodeString(s.Sig)
		if err != nil || !ed25519.Verify(pub, pae, sig) {
			return nil, nil, errs.New("E_BAD_SIGNATURE", "signature does not verify", s.KeyID,
				"the payload was altered after signing, or the wrong key was used (NFR-03)",
				"re-sign the statement; never edit a signed payload")
		}
		signers = append(signers, s.KeyID)
	}
	return payload, signers, nil
}

// ValidateStatement checks payload bytes are an in-toto v1 statement using
// the reference library (NFR-04).
func ValidateStatement(payload []byte) error {
	var st v1.Statement
	if err := protojson.Unmarshal(payload, &st); err != nil {
		return errs.New("E_SCHEMA", "payload is not an in-toto statement", err.Error(),
			"jiv nodes are in-toto v1 statements so public tooling can read them", `{"_type":"https://in-toto.io/Statement/v1","subject":[...],"predicateType":"https://jiv.dev/claim/v0","predicate":{...}}`)
	}
	if st.GetType() != v1.StatementTypeUri {
		return errs.New("E_SCHEMA", "statement _type must be in-toto v1", st.GetType(), "only v1 statements are accepted", `"_type":"https://in-toto.io/Statement/v1"`)
	}
	if err := st.Validate(); err != nil {
		return errs.New("E_SCHEMA", "in-toto statement invalid", err.Error(), "the reference validator rejected it", "")
	}
	return nil
}
