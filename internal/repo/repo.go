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
	"jiv.dev/jiv/internal/identity"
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
	Ledger ledger.Store
	Graph  *graph.Graph
	Keys   *sign.Keystore
	Config Config
	Now    func() time.Time
	// Verifier is the presented token's identity gate (WS3.2); nil when no
	// token is presented (the local single-user mode). When set, every
	// graph append is authorized through it.
	Verifier *identity.Verifier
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
	// Store overrides the local SQLite ledger with an already-open store —
	// the server's boot path (T-40) passes the Postgres backend here. Init
	// never closes a caller-supplied store.
	Store ledger.Store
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
	// The delegation registries (contract §5): what the local principal
	// may delegate and which agents have ceilings. Both are repo-local
	// state the human maintains; init seeds them only when absent.
	principals := filepath.Join(jivDir, "principals.json")
	if _, err := os.Stat(principals); errors.Is(err, os.ErrNotExist) {
		seed, err := json.MarshalIndent(map[string]any{
			"version": 1,
			"principals": map[string]any{
				cfg.Principal: map[string]any{"delegable": delegableAll},
			},
		}, "", "  ")
		if err != nil {
			return nil, nil, errs.Internal(err)
		}
		_ = os.WriteFile(principals, append(seed, '\n'), 0o644)
		created = append(created, ".jiv/principals.json")
	}
	agents := filepath.Join(jivDir, "agents.json")
	if _, err := os.Stat(agents); errors.Is(err, os.ErrNotExist) {
		_ = os.WriteFile(agents, []byte("{\n  \"version\": 1,\n  \"agents\": []\n}\n"), 0o644)
		created = append(created, ".jiv/agents.json")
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
	var r *Repo
	if opts.Store != nil {
		r, err = OpenWithStore(g.Dir, opts.Store)
	} else {
		r, err = Open(g.Dir)
	}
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

// delegableAll is init's seed for the repo principal: all eight verbs over
// every path — the local single-user posture, narrowed by hand. A
// deployment tightens it by editing the registry (contract §5).
var delegableAll = func() []map[string]any {
	verbs := []string{"intend", "adopt", "claim", "verify", "compare", "admit", "revoke", "why"}
	out := make([]map[string]any, 0, len(verbs))
	for _, v := range verbs {
		out = append(out, map[string]any{"verb": v, "path": "**"})
	}
	return out
}()

// openRepo is the shared open: git, config (with the principal env
// override), keystore, ledger, clock. Callers wire graph semantics.
func openRepo(dir string) (*Repo, error) {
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
	return r, nil
}

// Open opens an initialized repository containing dir.
func Open(dir string) (*Repo, error) {
	r, err := openRepo(dir)
	if err != nil {
		return nil, err
	}
	if err := r.finishOpen(); err != nil {
		r.Ledger.Close() //nolint:errcheck // already failing
		return nil, err
	}
	return r, nil
}

// finishOpen wires the presented token's write verification and the graph
// over the repo's ledger. Shared by Open and OpenWithStore.
func (r *Repo) finishOpen() error {
	// A presented token (env first, then the token file) turns on write
	// verification for every append in this process (contract §6).
	envelope, err := presentedToken(r)
	if err != nil {
		return err
	}
	var authorize func(*graph.Node) error
	if len(envelope) > 0 {
		pr, err := identity.LoadPrincipals(filepath.Join(r.JivDir, "principals.json"))
		if err != nil {
			return err
		}
		ag, err := identity.LoadAgents(filepath.Join(r.JivDir, "agents.json"))
		if err != nil {
			return err
		}
		v, err := identity.NewVerifier(envelope, r.Keys, true, pr, ag, r.Now, nil)
		if err != nil {
			return err
		}
		r.Verifier = v
		authorize = v.AuthorizeNode
	}
	gr, err := graph.Open(r.Ledger, graph.Options{Keys: r.Keys, Now: r.Now, DurableTree: r.DurableTree, Authorize: authorize})
	if err != nil {
		return err
	}
	r.Graph = gr
	return nil
}

// OpenWithStore opens the repository over an already-open ledger store —
// the server's boot path (T-40): the caller supplies the Postgres-backed
// store (or any backend) and it stands in for the local SQLite file. The
// repo never closes a caller-supplied store; its owner does.
func OpenWithStore(dir string, store ledger.Store) (*Repo, error) {
	r, err := openRepo(dir)
	if err != nil {
		return nil, err
	}
	if store != nil {
		if err := r.Ledger.Close(); err != nil {
			return nil, err
		}
		r.Ledger = store
	}
	if err := r.finishOpen(); err != nil {
		r.Ledger.Close() //nolint:errcheck // already failing
		return nil, err
	}
	return r, nil
}

// presentedToken reads the bearer credential: JIV_TOKEN (the env form the
// openapi.yaml bearerAuth scheme names for non-CLI callers) takes
// precedence over the .jiv/token file.
func presentedToken(r *Repo) ([]byte, error) {
	if env := os.Getenv("JIV_TOKEN"); env != "" {
		return []byte(env), nil
	}
	b, err := os.ReadFile(r.TokenPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errs.Internal(err)
	}
	return []byte(strings.TrimSpace(string(b))), nil
}

// OpenBootstrap opens a repository for the bootstrap commands (init, auth
// login): same as Open, but it tolerates a missing config.json so auth
// can mint into a repo whose .jiv exists without one — no token is
// presented on the bootstrap path by definition.
func OpenBootstrap(dir string) (*Repo, error) {
	g, err := gitstore.Open(dir)
	if err != nil {
		return nil, err
	}
	jivDir := filepath.Join(g.Dir, ".jiv")
	cfgPath := filepath.Join(jivDir, "config.json")
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, errs.Internal(err)
		}
		return nil, errs.New("E_NOT_INITIALIZED", "jiv is not initialized in this repository", g.Dir,
			"auth login mints into an initialized repo's ledger", "jiv init")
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
	gr, err := graph.Open(r.Ledger, graph.Options{Keys: r.Keys, Now: r.Now, DurableTree: r.DurableTree})
	if err != nil {
		r.Ledger.Close() //nolint:errcheck // already failing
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

// TokenPath is where the presented bearer credential lives (git-ignored).
func (r *Repo) TokenPath() string { return filepath.Join(r.JivDir, "token") }

// WriteToken stores the presented token envelope with owner-only
// permissions and keeps it out of git history.
func (r *Repo) WriteToken(envelope []byte) error {
	if err := os.WriteFile(r.TokenPath(), append(envelope, '\n'), 0o600); err != nil {
		return errs.Internal(err)
	}
	return r.ignoreToken()
}

// ignoreToken adds token to .jiv/.gitignore (idempotent) so the bearer
// credential can never land in history (contract §6).
func (r *Repo) ignoreToken() error {
	ignore := filepath.Join(r.JivDir, ".gitignore")
	b, err := os.ReadFile(ignore)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errs.Internal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "token" {
			return nil
		}
	}
	f, err := os.OpenFile(ignore, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return errs.Internal(err)
	}
	defer f.Close()
	if len(b) > 0 && !strings.HasSuffix(string(b), "\n") {
		_, _ = f.WriteString("\n")
	}
	_, err = f.WriteString("token\n")
	if err != nil {
		return errs.Internal(err)
	}
	return nil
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
