package sign

import (
	"crypto/ed25519"
	"encoding/base64"

	"github.com/secure-systems-lab/go-securesystemslib/dsse"

	"jiv.dev/jiv/internal/errs"
)

// SignWithType signs payload under an explicit DSSE payload type. Used for
// the policy file signature, which is YAML rather than an in-toto statement.
func SignWithType(s Signer, payloadType string, payload []byte) (*Envelope, error) {
	ls, ok := s.(*LocalSigner)
	if !ok {
		return nil, errs.New("E_NOT_IMPLEMENTED", "only local-dev keys can sign typed payloads tonight", s.Identity(), "FR-302", "")
	}
	sig := ed25519.Sign(ls.priv, dsse.PAE(payloadType, payload))
	return &Envelope{
		PayloadType: payloadType,
		Payload:     base64.StdEncoding.EncodeToString(payload),
		Signatures:  []Signature{{KeyID: ls.identity, Sig: base64.StdEncoding.EncodeToString(sig), Issuer: IssuerLocalDev}},
	}, nil
}

// VerifyWithType is Verify for an explicit payload type.
func VerifyWithType(e *Envelope, keys KeyResolver, payloadType string) ([]byte, []string, error) {
	if e.PayloadType != payloadType {
		return nil, nil, errs.New("E_BAD_SIGNATURE", "unexpected payload type", e.PayloadType, "", payloadType)
	}
	if len(e.Signatures) == 0 {
		return nil, nil, errs.New("E_UNSIGNED", "envelope carries no signatures", "", "", "")
	}
	payload, err := e.DecodePayload()
	if err != nil {
		return nil, nil, errs.New("E_BAD_SIGNATURE", "payload is not base64", err.Error(), "", "")
	}
	pae := dsse.PAE(payloadType, payload)
	var signers []string
	for _, s := range e.Signatures {
		pub, ok, err := keys.PublicKey(s.KeyID)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, errs.New("E_UNKNOWN_SIGNER", "no public key for signer", s.KeyID, "", "")
		}
		sig, err := base64.StdEncoding.DecodeString(s.Sig)
		if err != nil || !ed25519.Verify(pub, pae, sig) {
			return nil, nil, errs.New("E_BAD_SIGNATURE", "signature does not verify", s.KeyID, "", "")
		}
		signers = append(signers, s.KeyID)
	}
	return payload, signers, nil
}
