// Package codexfake is the vendor double for the Codex cloud surfaces the
// T-61 adapter will consume. It parses provenance-marked synthetic fixtures,
// materializes their tree manifests as real git objects, and serves
// everything over httptest HTTP so the adapter-side client is exercised too.
// No live vendor call is ever made.
package codexfake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	fixtures "jiv.dev/jiv/fixtures"
	"jiv.dev/jiv/internal/digest"
)

// ProvenanceSynthetic is the only provenance Parse accepts — fail closed, per
// QUESTIONS.md O3: until real sessions can be recorded, everything is
// synthetic and marked so.
const ProvenanceSynthetic = "synthetic-hand-authored"

// The three vendor surfaces behind the TaskSource boundary.
const (
	SurfaceAgentsAPI = "agents-api"
	SurfaceSDK       = "sdk"
	SurfaceGitHub    = "github"
)

// TreeFile is one blob in a tree manifest. Mode is a git file mode;
// "100644" is the default, "100755" the executable bit. Directory entries
// are derived from Path.
type TreeFile struct {
	Path    string `json:"path"`
	Mode    string `json:"mode,omitempty"`
	Content string `json:"content"`
}

type treeSpec struct {
	Digest string     `json:"digest"`
	Files  []TreeFile `json:"files"`
}

type treesBlock struct {
	Base      treeSpec `json:"base"`
	Candidate treeSpec `json:"candidate"`
}

// Fixture is one parsed fixture file. Events are kept as raw JSON so the
// server can replay them byte-for-byte; the allowlist contract test decodes
// them to police the field set.
type Fixture struct {
	Name       string            `json:"-"`
	Source     string            `json:"source"`
	Surface    string            `json:"surface"`
	Locator    string            `json:"locator"`
	Provenance map[string]any    `json:"provenance"`
	Metadata   json.RawMessage   `json:"metadata"`
	Events     []json.RawMessage `json:"events,omitempty"`
	Trees      treesBlock        `json:"trees"`
}

// TaskID is the task segment of the locator: a session id, run id, or PR
// number as a string.
func (f *Fixture) TaskID() string {
	_, _, task, err := parseLocator(f.Locator)
	if err != nil {
		return ""
	}
	return task
}

// RepoSlug is the owner/name segment of the locator ("acme/widget-repo").
func (f *Fixture) RepoSlug() string {
	_, repo, _, err := parseLocator(f.Locator)
	if err != nil {
		return ""
	}
	return repo
}

// MetadataPath is the vendor URL path the adapter will GET for task metadata.
func (f *Fixture) MetadataPath() string {
	switch f.Surface {
	case SurfaceAgentsAPI:
		return "/agents-api/v1/sessions/" + f.TaskID()
	case SurfaceSDK:
		return "/sdk/v1/runs/" + f.TaskID()
	case SurfaceGitHub:
		return "/github/repos/" + f.RepoSlug() + "/pulls/" + f.TaskID()
	}
	return ""
}

// EventsPath is the vendor URL path for the session event stream. The second
// result is false on surfaces without events — the product (GitHub PR)
// path — where a request for events must 404.
func (f *Fixture) EventsPath() (string, bool) {
	if f.Surface == SurfaceGitHub {
		return "", false
	}
	return f.MetadataPath() + "/events", true
}

// TreesPath is the vendor URL path for the recorded tree projection: the
// base and candidate root digests the vendor's git projection reports. The
// product (GitHub PR) surface exposes no tree digests in its task metadata —
// they are observed through the git projection, and this path is the
// double's recording of that view. All surfaces serve it; only the github
// source needs it.
func (f *Fixture) TreesPath() string {
	return f.MetadataPath() + "/trees"
}

// ReportedBaseDigest is the digest the vendor metadata claims for the base
// tree — the word the adapter verifies fetched objects against.
func (f *Fixture) ReportedBaseDigest() (digest.Digest, error) {
	return parseTreeDigest(f.Trees.Base.Digest)
}

// ReportedCandidateDigest is the claimed digest for the candidate tree.
func (f *Fixture) ReportedCandidateDigest() (digest.Digest, error) {
	return parseTreeDigest(f.Trees.Candidate.Digest)
}

// ComputedBaseDigest is the digest the fixture's base manifest actually
// hashes to when encoded as git trees.
func (f *Fixture) ComputedBaseDigest() (digest.Digest, error) {
	d, _, err := gitTree(f.Trees.Base.Files)
	if err != nil {
		return digest.Digest{}, err
	}
	return digest.Digest{Kind: digest.KindGitTreeSHA1, Value: d}, nil
}

// ComputedCandidateDigest is the digest the candidate manifest actually
// hashes to. For a normal fixture this equals ReportedCandidateDigest; for
// the tampered variant it must not — that difference is the E_TREE_MISMATCH
// input.
func (f *Fixture) ComputedCandidateDigest() (digest.Digest, error) {
	d, _, err := gitTree(f.Trees.Candidate.Files)
	if err != nil {
		return digest.Digest{}, err
	}
	return digest.Digest{Kind: digest.KindGitTreeSHA1, Value: d}, nil
}

// Tampered reports whether the candidate side deliberately mismatches its
// recorded digest.
func (f *Fixture) Tampered() (bool, error) {
	rep, err := f.ReportedCandidateDigest()
	if err != nil {
		return false, err
	}
	comp, err := f.ComputedCandidateDigest()
	if err != nil {
		return false, err
	}
	return rep.Value != comp.Value, nil
}

// Objects returns every git object the fixture's manifests materialize,
// keyed by hex digest, each value a complete loose-object stream
// ("<type> <size>\0" + body) whose sha1 is the key.
func (f *Fixture) Objects() (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, spec := range []treeSpec{f.Trees.Base, f.Trees.Candidate} {
		_, objs, err := gitTree(spec.Files)
		if err != nil {
			return nil, err
		}
		for h, b := range objs {
			out[h] = b
		}
	}
	return out, nil
}

// Parse decodes and validates one fixture. Validation is fail-closed: wrong
// provenance, unknown surface, malformed locator, escaped paths, unknown
// modes, malformed digests, or events on a surface that has none are errors,
// never warnings.
func Parse(name string, raw []byte) (*Fixture, error) {
	var f Fixture
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("fixture %s: %w", name, err)
	}
	f.Name = name

	if f.Source != ProvenanceSynthetic {
		return nil, fmt.Errorf("fixture %s: source %q is not %q — provenance is fail-closed (QUESTIONS.md O3)", name, f.Source, ProvenanceSynthetic)
	}
	switch f.Surface {
	case SurfaceAgentsAPI, SurfaceSDK, SurfaceGitHub:
	default:
		return nil, fmt.Errorf("fixture %s: unknown surface %q", name, f.Surface)
	}
	surface, _, _, err := parseLocator(f.Locator)
	if err != nil {
		return nil, fmt.Errorf("fixture %s: %w", name, err)
	}
	if surface != f.Surface {
		return nil, fmt.Errorf("fixture %s: locator surface %q does not match fixture surface %q", name, surface, f.Surface)
	}
	if f.Provenance == nil {
		return nil, fmt.Errorf("fixture %s: provenance block missing", name)
	}
	if len(f.Metadata) == 0 || !utf8.Valid(f.Metadata) || !isJSONObject(f.Metadata) {
		return nil, fmt.Errorf("fixture %s: metadata must be a JSON object", name)
	}

	if f.Surface == SurfaceGitHub && len(f.Events) > 0 {
		return nil, fmt.Errorf("fixture %s: product path has no event stream; drop the events block", name)
	}
	for i, evRaw := range f.Events {
		if !isJSONObject(evRaw) {
			return nil, fmt.Errorf("fixture %s: event %d is not a JSON object", name, i)
		}
		if bytes.ContainsAny(evRaw, "\n\r") {
			return nil, fmt.Errorf("fixture %s: event %d must be single-line JSON — events replay as NDJSON", name, i)
		}
	}

	if err := f.validateTrees(); err != nil {
		return nil, fmt.Errorf("fixture %s: %w", name, err)
	}
	if f.Trees.Base.Digest == f.Trees.Candidate.Digest {
		return nil, fmt.Errorf("fixture %s: base and candidate digests are identical (E_EMPTY_CLAIM is a runtime error, not a fixture property)", name)
	}
	return &f, nil
}

func (f *Fixture) validateTrees() error {
	for _, side := range []struct {
		name string
		spec treeSpec
	}{
		{"base", f.Trees.Base},
		{"candidate", f.Trees.Candidate},
	} {
		if _, err := parseTreeDigest(side.spec.Digest); err != nil {
			return fmt.Errorf("%s: %w", side.name, err)
		}
		if len(side.spec.Files) == 0 {
			return fmt.Errorf("%s: empty file manifest", side.name)
		}
		for _, tf := range side.spec.Files {
			switch tf.Mode {
			case "", "100644", "100755":
			default:
				return fmt.Errorf("%s: file %q has mode %q; want 100644 or 100755", side.name, tf.Path, tf.Mode)
			}
		}
		// Encoding here validates paths, duplicates, and file/dir conflicts.
		if _, _, err := gitTree(side.spec.Files); err != nil {
			return fmt.Errorf("%s: %w", side.name, err)
		}
	}
	return nil
}

// parseLocator decodes codex://<surface>/<owner>/<name>/<task>.
func parseLocator(locator string) (surface, repo, task string, err error) {
	rest, ok := strings.CutPrefix(locator, "codex://")
	if !ok {
		return "", "", "", fmt.Errorf("locator %q is not a codex:// URL", locator)
	}
	parts := strings.SplitN(rest, "/", 4)
	if len(parts) != 4 {
		return "", "", "", fmt.Errorf("locator %q: want codex://<surface>/<owner>/<name>/<task>", locator)
	}
	for i, p := range parts {
		if p == "" {
			return "", "", "", fmt.Errorf("locator %q: segment %d is empty", locator, i)
		}
	}
	return parts[0], parts[1] + "/" + parts[2], parts[3], nil
}

func parseTreeDigest(s string) (digest.Digest, error) {
	kind, value, ok := strings.Cut(s, ":")
	if !ok {
		return digest.Digest{}, fmt.Errorf("digest %q: want <kind>:<value>", s)
	}
	d := digest.Digest{Kind: kind, Value: value}
	if err := d.Validate(); err != nil {
		return digest.Digest{}, fmt.Errorf("digest %q: %w", s, err)
	}
	if d.Kind != digest.KindGitTreeSHA1 {
		return digest.Digest{}, fmt.Errorf("digest kind %q is not %q", d.Kind, digest.KindGitTreeSHA1)
	}
	return d, nil
}

func isJSONObject(raw []byte) bool {
	trimmed := bytes.TrimLeft(raw, " \t\r\n")
	return bytes.HasPrefix(trimmed, []byte("{"))
}

// LoadEmbedded parses the fixture corpus committed under fixtures/codex and
// embedded by fixtures/embed.go — one source of truth for both the files on
// disk and the bytes the double serves.
func LoadEmbedded() ([]*Fixture, error) {
	entries, err := fixtures.CodexFS.ReadDir("codex")
	if err != nil {
		return nil, err
	}
	var out []*Fixture
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := fixtures.CodexFS.ReadFile(path.Join("codex", e.Name()))
		if err != nil {
			return nil, err
		}
		f, err := Parse(e.Name(), raw)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// LoadDir parses fixtures from a directory on disk (demo wiring, tooling).
func LoadDir(dir string) ([]*Fixture, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []*Fixture
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		f, err := Parse(e.Name(), raw)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// Server is an httptest server serving the constructed fixtures: metadata
// verbatim, event streams as verbatim NDJSON, and git objects content-
// addressed under /objects/<hex>. Unknown paths 404 — never a best-effort
// fallback.
type Server struct {
	hs       *httptest.Server
	fixtures map[string]*Fixture
}

// New constructs a Server over the given fixtures. A duplicate locator path
// is an error; each fixture contributes its own objects, so a subset server
// serves only its own fixtures' paths.
func New(fixtures ...*Fixture) (*Server, error) {
	byPath := map[string]*Fixture{}
	events := map[string]*Fixture{}
	objects := map[string][]byte{}

	for _, f := range fixtures {
		if f == nil {
			return nil, fmt.Errorf("nil fixture")
		}
		objs, err := f.Objects()
		if err != nil {
			return nil, fmt.Errorf("fixture %s: %w", f.Name, err)
		}
		for h, b := range objs {
			if _, ok := objects[h]; !ok {
				objects[h] = b
			}
		}
		mp := f.MetadataPath()
		if _, dup := byPath[mp]; dup {
			return nil, fmt.Errorf("duplicate locator path %s", mp)
		}
		byPath[mp] = f
		if ep, ok := f.EventsPath(); ok {
			events[ep] = f
		}

		// The tampered variant serves its manifest bytes under the digest its
		// metadata reports — what a compromised vendor looks like. The
		// mismatch between those bytes and the recorded digest is the
		// E_TREE_MISMATCH input the adapter is verified against.
		tampered, err := f.Tampered()
		if err != nil {
			return nil, fmt.Errorf("fixture %s: %w", f.Name, err)
		}
		if tampered {
			sides := []struct {
				reported, computed func() (digest.Digest, error)
			}{
				{f.ReportedBaseDigest, f.ComputedBaseDigest},
				{f.ReportedCandidateDigest, f.ComputedCandidateDigest},
			}
			for _, side := range sides {
				rep, err := side.reported()
				if err != nil {
					return nil, fmt.Errorf("fixture %s: %w", f.Name, err)
				}
				comp, err := side.computed()
				if err != nil {
					return nil, fmt.Errorf("fixture %s: %w", f.Name, err)
				}
				if rep.Value != comp.Value {
					objects[rep.Value] = objs[comp.Value]
				}
			}
		}
	}

	mux := http.NewServeMux()
	for p, f := range byPath {
		mux.HandleFunc("GET "+p, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(f.Metadata)
		})
	}
	for p, f := range events {
		mux.HandleFunc("GET "+p, func(w http.ResponseWriter, _ *http.Request) {
			var buf bytes.Buffer
			for _, e := range f.Events {
				buf.Write(e)
				buf.WriteByte('\n')
			}
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(buf.Bytes())
		})
	}
	for _, f := range byPath {
		mux.HandleFunc("GET "+f.TreesPath(), func(w http.ResponseWriter, _ *http.Request) {
			view, err := json.Marshal(map[string]string{"base": f.Trees.Base.Digest, "candidate": f.Trees.Candidate.Digest})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(view)
		})
	}
	mux.HandleFunc("GET /objects/{hex}", func(w http.ResponseWriter, r *http.Request) {
		h := r.PathValue("hex")
		if !isHex40(h) {
			http.NotFound(w, r)
			return
		}
		b, ok := objects[h]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
	})

	byName := make(map[string]*Fixture, len(fixtures))
	for _, f := range fixtures {
		byName[f.Name] = f
	}
	return &Server{hs: httptest.NewServer(mux), fixtures: byName}, nil
}

func isHex40(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

// URL is the server's base URL; point the adapter's client at it.
func (s *Server) URL() string { return s.hs.URL }

// Close shuts the server down.
func (s *Server) Close() { s.hs.Close() }

// Fixture returns the constructed fixture by file name.
func (s *Server) Fixture(name string) (*Fixture, bool) {
	f, ok := s.fixtures[name]
	return f, ok
}
