// Package policy loads and evaluates policy-v0 documents (T-30, FR-501,
// FR-502, Article X). A repository policy at .jiv/policy.yaml must be
// signed by its security owner; when no file exists the built-in
// default@0 applies (decided C-2). Ten rule kinds, no more.
package policy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"jiv.dev/jiv/fixtures"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/schema"
	"jiv.dev/jiv/internal/sign"
)

// PayloadTypePolicy is the DSSE payload type of a signed policy file.
const PayloadTypePolicy = "application/vnd.jiv.policy+yaml"

// Policy is a parsed policy-v0 document.
type Policy struct {
	Name     string `json:"name"`
	Version  int    `json:"version"`
	SignedBy string `json:"signed_by"`
	Tiers    []Tier `json:"tiers"`
	Lease    *struct {
		Paths       []string `json:"paths"`
		TTL         string   `json:"ttl"`
		BreakableBy string   `json:"breakable_by,omitempty"`
	} `json:"lease,omitempty"`
	Retry *struct {
		MaxInconclusive int `json:"max_inconclusive"`
	} `json:"retry,omitempty"`
	Expiry *struct {
		ClaimTreeTTL   string `json:"claim_tree_ttl,omitempty"`
		EvidenceTTL    string `json:"evidence_ttl,omitempty"`
		AdviceLookback string `json:"advice_lookback,omitempty"`
	} `json:"expiry,omitempty"`
	Deny *struct {
		Paths      []string `json:"paths"`
		UnlessRole string   `json:"unless_role,omitempty"`
	} `json:"deny,omitempty"`

	// Doc is the document as generic JSON (what the policy node records).
	Doc map[string]any `json:"-"`
	// Source says where the policy came from: "builtin" or the file path.
	Source string `json:"-"`
}

// Tier is one policy tier.
type Tier struct {
	Name     string `json:"name"`
	Classify *struct {
		Paths        []string `json:"paths,omitempty"`
		MaxLines     *int     `json:"max_lines,omitempty"`
		ManifestEdit *bool    `json:"manifest_edit,omitempty"`
		PolicyEdit   *bool    `json:"policy_edit,omitempty"`
	} `json:"classify,omitempty"`
	RequireCheck            []CheckReq `json:"require_check,omitempty"`
	RequireDistinctVerifier *struct {
		Dimension string `json:"dimension"`
	} `json:"require_distinct_verifier,omitempty"`
	RequireSecondOpinion *struct {
		FamiliesExcluded []string `json:"families_excluded"`
		Rubric           string   `json:"rubric"`
	} `json:"require_second_opinion,omitempty"`
	RequireHuman *struct {
		Role      string `json:"role"`
		Timeout   string `json:"timeout,omitempty"`
		OnTimeout string `json:"on_timeout,omitempty"`
	} `json:"require_human,omitempty"`
	RequireRegeneration *struct {
		FamilyExcluded string   `json:"family_excluded,omitempty"`
		Checks         []string `json:"checks"`
	} `json:"require_regeneration,omitempty"`
}

// CheckReq is a require_check entry.
type CheckReq struct {
	Check      string `json:"check"`
	VersionMin string `json:"version_min,omitempty"`
	TierCost   *int   `json:"tier_cost,omitempty"`
	// Inputs declares the paths whose content the check consumes (FR-402's
	// "declared inputs, per-path trees"). Empty means the whole candidate
	// tree, the default. Declared inputs decide which re-verifications a
	// base move actually re-runs: unchanged declared inputs reuse memoized
	// executions (D-22).
	Inputs []string `json:"inputs,omitempty"`
}

// Cost returns tier_cost with the default of 2.
func (c CheckReq) Cost() int {
	if c.TierCost == nil {
		return 2
	}
	return *c.TierCost
}

// Ref renders name@version.
func (p *Policy) Ref() string { return fmt.Sprintf("%s@%d", p.Name, p.Version) }

// Default returns the built-in default@0 (FR-501, C-2).
func Default() *Policy {
	b, err := fs.ReadFile(fixtures.FS, "policy/default-0.yaml")
	if err != nil {
		panic(err)
	}
	p, err := Parse(b)
	if err != nil {
		panic(err)
	}
	p.Source = "builtin"
	return p
}

// Parse validates YAML bytes against policy-v0 and decodes them.
func Parse(b []byte) (*Policy, error) {
	var doc any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, errs.New("E_POLICY_INVALID", "policy is not valid YAML", err.Error(), "policy-v0 is YAML (docs/policy-v0.md)", "")
	}
	doc = normalize(doc)
	if err := schema.Validate("policy", doc); err != nil {
		return nil, errs.New("E_POLICY_INVALID", "policy does not match policy-v0", err.Error(),
			"exactly ten rule kinds exist (Article X); anything else is expressed by a verifier that emits a receipt", "see docs/policy-v0.md")
	}
	jb, _ := json.Marshal(doc)
	var p Policy
	if err := json.Unmarshal(jb, &p); err != nil {
		return nil, errs.Internal(err)
	}
	p.Doc, _ = doc.(map[string]any)
	for _, d := range []string{ttl(p.Lease != nil, func() string { return p.Lease.TTL }), expiry(&p, 0), expiry(&p, 1), expiry(&p, 2)} {
		if d != "" {
			if _, err := ParseDuration(d); err != nil {
				return nil, err
			}
		}
	}
	return &p, nil
}

func ttl(ok bool, f func() string) string {
	if !ok {
		return ""
	}
	return f()
}

func expiry(p *Policy, i int) string {
	if p.Expiry == nil {
		return ""
	}
	return []string{p.Expiry.ClaimTreeTTL, p.Expiry.EvidenceTTL, p.Expiry.AdviceLookback}[i]
}

// normalize converts yaml.v3's map[string]any/[]any trees into JSON-shaped values.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			out[k] = normalize(val)
		}
		return out
	case map[any]any:
		out := map[string]any{}
		for k, val := range x {
			out[fmt.Sprint(k)] = normalize(val)
		}
		return out
	case []any:
		for i := range x {
			x[i] = normalize(x[i])
		}
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	return v
}

// Load reads .jiv/policy.yaml under root. A present file must have a
// signature file .jiv/policy.yaml.sig by its signed_by identity
// (E_POLICY_UNSIGNED); no file means default@0.
func Load(root string, keys sign.KeyResolver) (*Policy, error) {
	path := filepath.Join(root, ".jiv", "policy.yaml")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return nil, errs.Internal(err)
	}
	p, err := Parse(b)
	if err != nil {
		return nil, err
	}
	p.Source = path
	sigBytes, err := os.ReadFile(path + ".sig")
	if errors.Is(err, os.ErrNotExist) {
		return nil, errs.New("E_POLICY_UNSIGNED", "policy file present but not signed", path,
			"a repository policy is signed by a security-owner identity (FR-501); jiv never falls back to the default when a file exists (Article VII)",
			"jiv init --sign-policy   # signs .jiv/policy.yaml as "+p.SignedBy+" with a local-dev key")
	}
	if err != nil {
		return nil, errs.Internal(err)
	}
	env, err := sign.ParseEnvelope(sigBytes)
	if err != nil {
		return nil, errs.New("E_POLICY_UNSIGNED", "policy signature file is not a DSSE envelope", path+".sig", err.Error(), "jiv init --sign-policy")
	}
	if env.PayloadType != PayloadTypePolicy {
		return nil, errs.New("E_POLICY_UNSIGNED", "policy signature has the wrong payload type", env.PayloadType, "", "jiv init --sign-policy")
	}
	payload, signers, err := verifyPolicyEnvelope(env, keys)
	if err != nil {
		return nil, errs.New("E_POLICY_UNSIGNED", "policy signature does not verify", err.Error(), "the file changed after signing, or the signer's key is unknown", "jiv init --sign-policy")
	}
	if string(payload) != string(b) {
		return nil, errs.New("E_POLICY_UNSIGNED", "policy file differs from the signed bytes", path,
			"edit the policy, bump its version, and sign it again", "jiv init --sign-policy")
	}
	signed := false
	for _, s := range signers {
		if s == p.SignedBy {
			signed = true
		}
	}
	if !signed {
		return nil, errs.New("E_POLICY_UNSIGNED", "policy is not signed by its signed_by identity",
			fmt.Sprintf("signed by %v, declares %s", signers, p.SignedBy), "", "jiv init --sign-policy")
	}
	return p, nil
}

func verifyPolicyEnvelope(env *sign.Envelope, keys sign.KeyResolver) ([]byte, []string, error) {
	return sign.VerifyWithType(env, keys, PayloadTypePolicy)
}

// SignFile signs .jiv/policy.yaml under root as its signed_by identity.
func SignFile(root string, ks *sign.Keystore) (*Policy, error) {
	path := filepath.Join(root, ".jiv", "policy.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.New("E_POLICY_INVALID", "no policy file to sign", path, "", "write .jiv/policy.yaml first (see docs/policy-v0.md)")
	}
	p, err := Parse(b)
	if err != nil {
		return nil, err
	}
	s, err := ks.SignerFor(p.SignedBy)
	if err != nil {
		return nil, err
	}
	env, err := sign.SignWithType(s, PayloadTypePolicy, b)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path+".sig", append(env.Bytes(), '\n'), 0o644); err != nil {
		return nil, errs.Internal(err)
	}
	p.Source = path
	return p, nil
}

// DocDigest is the sha256 of the canonical policy document, used as the
// policy node's subject.
func (p *Policy) DocDigest() digest.Digest {
	b, _ := json.Marshal(p.Doc)
	return digest.SHA256(b)
}

// ---- durations ----

// ParseDuration parses <n><s|m|h|d>.
func ParseDuration(s string) (time.Duration, error) {
	if len(s) < 2 {
		return 0, errs.New("E_POLICY_INVALID", "bad duration", s, "durations are <n><s|m|h|d>", "30d")
	}
	n, err := strconv.Atoi(s[:len(s)-1])
	if err != nil {
		return 0, errs.New("E_POLICY_INVALID", "bad duration", s, "durations are <n><s|m|h|d>", "30d")
	}
	unit := map[byte]time.Duration{'s': time.Second, 'm': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour}[s[len(s)-1]]
	if unit == 0 {
		return 0, errs.New("E_POLICY_INVALID", "bad duration unit", s, "durations are <n><s|m|h|d>", "4h")
	}
	return time.Duration(n) * unit, nil
}

func (p *Policy) duration(get func() string, def time.Duration) time.Duration {
	if s := get(); s != "" {
		if d, err := ParseDuration(s); err == nil {
			return d
		}
	}
	return def
}

// ClaimTreeTTL returns expiry.claim_tree_ttl (default 30d).
func (p *Policy) ClaimTreeTTL() time.Duration {
	return p.duration(func() string { return expiry(p, 0) }, 30*24*time.Hour)
}

// EvidenceTTL returns expiry.evidence_ttl (default 90d).
func (p *Policy) EvidenceTTL() time.Duration {
	return p.duration(func() string { return expiry(p, 1) }, 90*24*time.Hour)
}

// AdviceLookback returns expiry.advice_lookback (default 180d).
func (p *Policy) AdviceLookback() time.Duration {
	return p.duration(func() string { return expiry(p, 2) }, 180*24*time.Hour)
}

// LeaseTTL returns lease.ttl (default 4h).
func (p *Policy) LeaseTTL() time.Duration {
	return p.duration(func() string { return ttl(p.Lease != nil, func() string { return p.Lease.TTL }) }, 4*time.Hour)
}

// MaxInconclusive returns retry.max_inconclusive (default 2).
func (p *Policy) MaxInconclusive() int {
	if p.Retry == nil {
		return 2
	}
	return p.Retry.MaxInconclusive
}

// ---- classification (FR-502) ----

// Change describes what a claim changed, for the classifier.
type Change struct {
	Paths []string
	Lines int // added + removed
}

// Classify assigns a change to exactly one tier: the first whose classify
// rule matches; no match is the last tier. Edits under .jiv/ always take
// the last tier (edge-case table).
func (p *Policy) Classify(c Change) *Tier {
	last := &p.Tiers[len(p.Tiers)-1]
	for _, path := range c.Paths {
		if strings.HasPrefix(path, ".jiv/") {
			return last
		}
	}
	for i := range p.Tiers {
		t := &p.Tiers[i]
		if t.Classify == nil {
			continue
		}
		if classifyMatches(t, c) {
			return t
		}
	}
	return last
}

func classifyMatches(t *Tier, c Change) bool {
	cl := t.Classify
	matched := false
	if len(cl.Paths) > 0 {
		any := false
		for _, path := range c.Paths {
			if MatchAny(cl.Paths, path) {
				any = true
				break
			}
		}
		if !any {
			return false
		}
		matched = true
	}
	if cl.MaxLines != nil {
		if c.Lines > *cl.MaxLines {
			return false
		}
		matched = true
	}
	if cl.ManifestEdit != nil && *cl.ManifestEdit {
		any := false
		for _, path := range c.Paths {
			if isManifest(path) {
				any = true
			}
		}
		if !any {
			return false
		}
		matched = true
	}
	if cl.PolicyEdit != nil && *cl.PolicyEdit {
		any := false
		for _, path := range c.Paths {
			if strings.HasPrefix(path, ".jiv/") {
				any = true
			}
		}
		if !any {
			return false
		}
		matched = true
	}
	return matched
}

var manifests = map[string]bool{"go.mod": true, "go.sum": true, "package.json": true, "package-lock.json": true, "yarn.lock": true,
	"pnpm-lock.yaml": true, "Pipfile": true, "Pipfile.lock": true, "pyproject.toml": true, "Cargo.toml": true, "Cargo.lock": true,
	"Gemfile": true, "Gemfile.lock": true, "pom.xml": true}

func isManifest(path string) bool {
	base := filepath.Base(path)
	return manifests[base] || (strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt")) || strings.HasPrefix(base, "build.gradle")
}

// TierNamed finds a tier by name.
func (p *Policy) TierNamed(name string) *Tier {
	for i := range p.Tiers {
		if p.Tiers[i].Name == name {
			return &p.Tiers[i]
		}
	}
	return nil
}

// RequiredChecks returns a tier's checks ordered by cost, stable by name.
func (t *Tier) RequiredChecks() []CheckReq {
	out := append([]CheckReq(nil), t.RequireCheck...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Cost() < out[j].Cost() })
	return out
}

// LeaseProtected reports whether a path needs a lease (rule 7).
func (p *Policy) LeaseProtected(path string) (string, bool) {
	if p.Lease == nil {
		return "", false
	}
	for _, g := range p.Lease.Paths {
		if Match(g, path) {
			return g, true
		}
	}
	return "", false
}

// Denied reports whether a path is denied (rule 10) for a principal without unless_role.
func (p *Policy) Denied(path string, roles []string) bool {
	if p.Deny == nil || !MatchAny(p.Deny.Paths, path) {
		return false
	}
	for _, r := range roles {
		if p.Deny.UnlessRole != "" && r == p.Deny.UnlessRole {
			return false
		}
	}
	return true
}
