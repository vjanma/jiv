// Public key bundle export (WS1.2, NFR-03, SC-04): the half of the
// keystore that travels — identities, issuers, public keys, and never a
// private byte. An offline verifier (jiv verify-chain, the independent
// script in tools/verifychain, or an unaffiliated engineer) needs only
// this bundle.
package sign

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"jiv.dev/jiv/internal/errs"
)

// PublicBundle is the export shape for public keys.
type PublicBundle struct {
	Keys []BundleKey `json:"keys"`
}

// BundleKey is one identity's public material.
type BundleKey struct {
	Identity  string `json:"identity"`
	Issuer    string `json:"issuer"`
	Algorithm string `json:"algorithm"`
	Public    string `json:"public"`
}

// ExportPublic collects the public half of every key in the store,
// ordered by identity for stable diffs. The result carries no private
// material by construction — it is read from the public field of each
// key file, which never contains one.
func (k *Keystore) ExportPublic() (PublicBundle, error) {
	ids, err := k.Identities()
	if err != nil {
		return PublicBundle{}, err
	}
	sort.Strings(ids)
	bundle := PublicBundle{Keys: make([]BundleKey, 0, len(ids))}
	for _, id := range ids {
		pub, issuer, err := k.publicHalf(id)
		if err != nil {
			return PublicBundle{}, err
		}
		bundle.Keys = append(bundle.Keys, BundleKey{
			Identity: id, Issuer: issuer, Algorithm: "ed25519",
			Public: base64.StdEncoding.EncodeToString(pub),
		})
	}
	return bundle, nil
}

// publicHalf reads one key file and returns only its public parts.
func (k *Keystore) publicHalf(identity string) (ed25519.PublicKey, string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	b, err := os.ReadFile(k.path(identity))
	if err != nil {
		return nil, "", errs.Internal(err)
	}
	var f keyFile
	if err := json.Unmarshal(b, &f); err != nil || f.Identity != identity || f.Algorithm != "ed25519" || f.Public == "" {
		return nil, "", errs.New("E_UNKNOWN_SIGNER", "key file does not describe a usable identity", k.path(identity),
			"the file is corrupt, names a different identity, or carries no public key",
			"delete the file and let jiv mint a fresh local-dev key on next use")
	}
	pub, err := base64.StdEncoding.DecodeString(f.Public)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, "", errs.Internal(fmt.Errorf("bad public key in %s", k.path(identity)))
	}
	issuer := f.Issuer
	if issuer == "" {
		issuer = IssuerLocalDev
	}
	return ed25519.PublicKey(pub), issuer, nil
}
