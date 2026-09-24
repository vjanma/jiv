// Package repo opens a jiv-enabled repository: the git store, the local
// ledger and graph, the keystore, the principal and the durable ref. It
// is what every verb receives. `Init` is the bootstrap command; it
// creates files and no ledger nodes (Article X).
package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/sign"
)

// Config is .jiv/config.json.
type Config struct {
	Principal  string `json:"principal"`
	DurableRef string `json:"durable_ref"`
	Created    string `json:"created"`
}

// Repo is an opened repository.
type Repo struct {
	Root   string
	JivDir string
	Git    *gitstore.Repo
	Ledger *ledger.Store
	Graph  *graph.Graph
	Keys   *sign.Keystore
	Config Config
	Now    func() time.Time
}

// Principal is the human identity the process runs as.
func (r *Repo) Principal() string { return r.Config.Principal }

// ConformanceMarker is the .jiv/ marker file that enables the admin seed
// surface; Init creates it with the Conformance option set.
const ConformanceMarker = "conformance"

// ConformanceMarked reports whether the repository carries the marker.
func (r *Repo) ConformanceMarked() bool {
	_, err := os.Stat(filepath.Join(r.JivDir, ConformanceMarker))
	return err == nil
}

// DurableRef is the ref admission fast-forwards (FR-504).
func (r *Repo) DurableRef() string { return r.Config.DurableRef }

// DurableTree is the durable line's current tree.
func (r *Repo) DurableTree(ctx context.Context) (digest.Digest, bool, error) {
	d, err := r.Git.TreeOf(r.Config.DurableRef)
	if err != nil {
		return digest.Digest{}, false, nil
	}
	return d, true, nil
}

// NowString renders the clock as RFC 3339 UTC.
func (r *Repo) NowString() string { return r.Now().UTC().Format(time.RFC3339) }

// Signer returns a signer for an identity (local-dev key, minted on demand).
func (r *Repo) Signer(identity string) (sign.Signer, error) { return r.Keys.SignerFor(identity) }

// Policy loads the repository policy or default@0.
func (r *Repo) Policy() (*policy.Policy, error) { return policy.Load(r.Root, r.Keys) }

// Close releases the ledger.
func (r *Repo) Close() error {
	if r.Ledger != nil {
		return r.Ledger.Close()
	}
	return nil
}

// InitOptions configure Init.
type InitOptions struct {
	Principal   string
	DurableRef  string
	SignPolicy  bool
	Conformance bool
}

// Init bootstraps .jiv/ in the repository containing dir. It is idempotent.
func Init(dir string, opts InitOptions) (*Repo, map[string]any, error) {
	g, err := gitstore.Open(dir)
	if err != nil {
		return nil, nil, err
	}
	jivDir := filepath.Join(g.Dir, ".jiv")
	created := []string{}
	mk := func(p string, mode os.FileMode) error {
		if _, err := os.Stat(p); err == nil {
			return nil
		}
		created = append(created, strings.TrimPrefix(p, g.Dir+"/"))
		return os.MkdirAll(p, mode)
	}
	for _, d := range []string{jivDir, filepath.Join(jivDir, "keys"), filepath.Join(jivDir, "checks"), filepath.Join(jivDir, "evidence")} {
		if err := mk(d, 0o755); err != nil {
			return nil, nil, errs.Internal(err)
		}
	}
	cfgPath := filepath.Join(jivDir, "config.json")
	cfg := Config{}
	if b, err := os.ReadFile(cfgPath); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if opts.Principal != "" {
		cfg.Principal = opts.Principal
	}
	if cfg.Principal == "" {
		cfg.Principal = defaultPrincipal(g)
	}
	if opts.DurableRef != "" {
		cfg.DurableRef = opts.DurableRef
	}
	if cfg.DurableRef == "" {
		cfg.DurableRef = g.CurrentBranchRef()
		if cfg.DurableRef == "" {
			cfg.DurableRef = "HEAD"
		}
	}
	if cfg.Created == "" {
		cfg.Created = time.Now().UTC().Format(time.RFC3339)
		created = append(created, ".jiv/config.json")
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(cfgPath, append(b, '\n'), 0o644); err != nil {
		return nil, nil, errs.Internal(err)
	}
	// Keep keys and the ledger out of the repository's history.
	ignore := filepath.Join(jivDir, ".gitignore")
	if _, err := os.Stat(ignore); errors.Is(err, os.ErrNotExist) {
		_ = os.WriteFile(ignore, []byte("keys/\nledger.db*\nevidence/\ncapture/\n"), 0o644)
		created = append(created, ".jiv/.gitignore")
	}
	readme := filepath.Join(jivDir, "checks", "README.md")
	if _, err := os.Stat(readme); errors.Is(err, os.ErrNotExist) {
		_ = os.WriteFile(readme, []byte(checksReadme), 0o644)
		created = append(created, ".jiv/checks/README.md")
	}
	ledgerPath := filepath.Join(jivDir, "ledger.db")
	if _, err := os.Stat(ledgerPath); errors.Is(err, os.ErrNotExist) {
		created = append(created, ".jiv/ledger.db")
	}
	// The conformance marker enables the admin seed surface: a repo that
	// carries it has consented to ledger seeding for conformance runs.
	marker := filepath.Join(jivDir, ConformanceMarker)
	if opts.Conformance {
		if _, err := os.Stat(marker); errors.Is(err, os.ErrNotExist) {
			note, _ := json.Marshal(map[string]any{
				"conformance": true,
				"note":        "admin seed surface gate; see README (Conformance seeding) and QUESTIONS.md Q13",
			})
			if err := os.WriteFile(marker, append(note, '\n'), 0o644); err != nil {
				return nil, nil, errs.Internal(err)
			}
			created = append(created, ".jiv/conformance")
		}
	}
	r, err := Open(g.Dir)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{
		"root":        r.Root,
		"ledger":      ledgerPath,
		"principal":   cfg.Principal,
		"durable_ref": cfg.DurableRef,
		"created":     created,
	}
	if opts.Conformance {
		out["conformance"] = ".jiv/conformance"
	}
	pol, perr := r.Policy()
	if opts.SignPolicy {
		pol, perr = policy.SignFile(r.Root, r.Keys)
		if perr == nil {
			out["policy_signed"] = filepath.Join(".jiv", "policy.yaml.sig")
		}
	}
	if perr != nil {
		out["policy"] = map[string]any{"error": perr.Error()}
	} else {
		out["policy"] = map[string]any{"ref": pol.Ref(), "source": pol.Source}
	}
	return r, out, nil
}

func defaultPrincipal(g *gitstore.Repo) string {
	if p := os.Getenv("JIV_PRINCIPAL"); p != "" {
		return p
	}
	if email, err := g.Git("config", "user.email"); err == nil && email != "" {
		return "user:" + email
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		return "user:" + u.Username + "@local"
	}
	return "user:unknown@local"
}

// Open opens an initialized repository containing dir.
func Open(dir string) (*Repo, error) {
	g, err := gitstore.Open(dir)
	if err != nil {
		return nil, err
	}
	jivDir := filepath.Join(g.Dir, ".jiv")
	cfgPath := filepath.Join(jivDir, "config.json")
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, errs.New("E_NOT_INITIALIZED", "jiv is not initialized in this repository", g.Dir,
			"the local ledger lives at .jiv/ledger.db and is created by jiv init (bootstrap, not a verb)", "jiv init")
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, errs.New("E_NOT_INITIALIZED", "config is unreadable", cfgPath, err.Error(), "jiv init")
	}
	if p := os.Getenv("JIV_PRINCIPAL"); p != "" {
		cfg.Principal = p
	}
	ks, err := sign.OpenKeystore(filepath.Join(jivDir, "keys"))
	if err != nil {
		return nil, err
	}
	store, err := ledger.Open(filepath.Join(jivDir, "ledger.db"))
	if err != nil {
		return nil, err
	}
	r := &Repo{Root: g.Dir, JivDir: jivDir, Git: g, Ledger: store, Keys: ks, Config: cfg, Now: func() time.Time { return time.Now().UTC() }}
	if fixed := os.Getenv("JIV_NOW"); fixed != "" {
		if t, err := time.Parse(time.RFC3339, fixed); err == nil {
			r.Now = func() time.Time { return t }
		}
	}
	gr, err := graph.Open(store, graph.Options{Keys: ks, Now: r.Now, DurableTree: r.DurableTree})
	if err != nil {
		store.Close()
		return nil, err
	}
	r.Graph = gr
	return r, nil
}

// EvidencePath returns where an evidence blob is stored (plaintext tonight; T-35 encrypts).
func (r *Repo) EvidencePath(d digest.Digest) string {
	return filepath.Join(r.JivDir, "evidence", d.Value)
}

// WriteEvidence stores a blob and returns its digest.
func (r *Repo) WriteEvidence(b []byte) (digest.Digest, error) {
	d := digest.SHA256(b)
	p := r.EvidencePath(d)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return digest.Digest{}, errs.Internal(err)
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return digest.Digest{}, errs.Internal(err)
	}
	return d, nil
}

// ReadEvidence loads a blob.
func (r *Repo) ReadEvidence(d digest.Digest) ([]byte, error) {
	b, err := os.ReadFile(r.EvidencePath(d))
	if err != nil {
		return nil, errs.New("E_NOT_FOUND", "evidence blob not found", d.String(), "it expired, was tombstoned, or was never stored here", "")
	}
	return b, nil
}

const checksReadme = `# .jiv/checks

Each file <check-id>.sh is a verifier the default policy (or your .jiv/policy.yaml)
can require. jiv runs it with the candidate tree exported to a temporary
directory as the working directory and these variables set:

  JIV_CHECK   the check id
  JIV_CLAIM   the claim id under verification
  JIV_TREE    the candidate tree digest (kind:value)
  JIV_REPO    the repository root

Exit 0 is a pass; any other exit is a check failure. A missing script is
reported as missing-evidence. The script's contents are part of the check's
memo key, so editing a check re-runs it.

The built-in default@0 policy requires one check: ci. Create .jiv/checks/ci.sh
that runs your existing test command, for example:

  #!/bin/sh
  set -e
  go test ./...
`

// Describe renders a short human description of the repository for --human output.
func (r *Repo) Describe() string {
	return fmt.Sprintf("%s (ledger .jiv/ledger.db, principal %s, durable %s)", r.Root, r.Config.Principal, r.Config.DurableRef)
}
