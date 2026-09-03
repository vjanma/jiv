// Package digest defines the {kind, value} digest pair (Article VIII) and
// node id computation (T-10). Nothing here assumes git or sha1; the kinds
// are a closed set from the schema.
package digest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Kinds supported in v0 (Article VIII).
const (
	KindGitTreeSHA1     = "git-tree-sha1"
	KindGitTreeSHA256   = "git-tree-sha256"
	KindGitCommitSHA1   = "git-commit-sha1"
	KindGitCommitSHA256 = "git-commit-sha256"
	KindSHA256          = "sha256"
	KindBLAKE3          = "blake3"
)

var kindLengths = map[string]int{
	KindGitTreeSHA1:     40,
	KindGitTreeSHA256:   64,
	KindGitCommitSHA1:   40,
	KindGitCommitSHA256: 64,
	KindSHA256:          64,
	KindBLAKE3:          64,
}

var hexRe = regexp.MustCompile(`^[0-9a-f]+$`)

// Digest is a {kind, value} pair. Value is lowercase hex.
type Digest struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Validate checks the kind is known and the value is hex of the right length.
func (d Digest) Validate() error {
	n, ok := kindLengths[d.Kind]
	if !ok {
		return fmt.Errorf("unknown digest kind %q", d.Kind)
	}
	if len(d.Value) != n || !hexRe.MatchString(d.Value) {
		return fmt.Errorf("digest kind %s wants %d hex chars, got %q", d.Kind, n, d.Value)
	}
	return nil
}

// IsZero reports whether the digest is unset.
func (d Digest) IsZero() bool { return d.Kind == "" && d.Value == "" }

// String renders kind:value.
func (d Digest) String() string { return d.Kind + ":" + d.Value }

// Set renders the digest as an in-toto DigestSet ({kind: value}).
func (d Digest) Set() map[string]string { return map[string]string{d.Kind: d.Value} }

// FromSet reads a single-entry in-toto DigestSet into a Digest.
func FromSet(set map[string]string) (Digest, error) {
	if len(set) != 1 {
		return Digest{}, fmt.Errorf("digest set must have exactly one entry, got %d", len(set))
	}
	for k, v := range set {
		d := Digest{Kind: k, Value: v}
		if err := d.Validate(); err != nil {
			return Digest{}, err
		}
		return d, nil
	}
	return Digest{}, errors.New("unreachable")
}

// SHA256 digests bytes.
func SHA256(b []byte) Digest {
	s := sha256.Sum256(b)
	return Digest{Kind: KindSHA256, Value: hex.EncodeToString(s[:])}
}

// NodeID computes the ledger id of a node from its canonical bytes (D-03).
func NodeID(canonical []byte) string {
	return "sha256:" + SHA256(canonical).Value
}

// FromNodeID parses a node id back into a Digest.
func FromNodeID(id string) (Digest, error) {
	kind, val, ok := strings.Cut(id, ":")
	if !ok || kind != KindSHA256 {
		return Digest{}, fmt.Errorf("node id %q is not sha256:<hex>", id)
	}
	d := Digest{Kind: kind, Value: val}
	if err := d.Validate(); err != nil {
		return Digest{}, err
	}
	return d, nil
}

// IsNodeID reports whether s has the shape of a node id.
func IsNodeID(s string) bool {
	_, err := FromNodeID(s)
	return err == nil
}

// NodeIDToSet renders a node id as the DigestSet used in subjects.
func NodeIDToSet(id string) (map[string]string, error) {
	d, err := FromNodeID(id)
	if err != nil {
		return nil, err
	}
	return d.Set(), nil
}
