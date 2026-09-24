package fixtures

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
)

// SessionFixture is one recorded Claude Code session for the claude-code
// adapter's replay tests (T-23). The format is documented in
// fixtures/claude-code/README.md; the provenance rule is the same as for the
// Codex doubles — every recording states its source and the default is the
// hand-authored synthetic one.
type SessionFixture struct {
	Source   string            `json:"source"`
	Surface  string            `json:"surface"`
	Session  SessionHeader     `json:"session"`
	Provenance SessionProvenance `json:"provenance"`
	Base      SessionTree       `json:"base"`
	Candidate SessionTree       `json:"candidate"`
	// AdoptAfterInvocation is where jiv adopt runs in the verb-level replay
	// (session starts, adopt binds the attempt, the agent works, claim
	// reads the capture). Nil means adopt runs after all invocations.
	AdoptAfter  *int                `json:"adopt_after_invocation"`
	Invocations []SessionInvocation `json:"invocations"`
}

type SessionHeader struct {
	ID    string `json:"id"`
	Story string `json:"story"`
}

type SessionProvenance struct {
	Authored     string             `json:"authored"`
	Note         string             `json:"note"`
	Expectations SessionExpectations `json:"expectations"`
}

// SessionExpectations is what the adapter must derive from the replay.
type SessionExpectations struct {
	Coverage       string            `json:"coverage"`
	Gaps           [][2]string       `json:"gaps"`
	CoveredPaths   []string          `json:"covered_paths"`
	UncoveredPaths []string          `json:"uncovered_paths"`
	Authorship     map[string]string `json:"authorship"`
}

type SessionTree struct {
	Digest string        `json:"digest"`
	Files  []SessionFile `json:"files"`
}

type SessionFile struct {
	Path    string `json:"path"`
	Mode    string `json:"mode"`
	Content string `json:"content"`
}

// SessionInvocation is one step of the recording. Hook names the Claude Code
// hook (empty for a change that landed with no hook delivery — the tool
// effect during a capture gap); Payload is exactly what the hook command
// receives on stdin; Apply is the file state the tool established before the
// hook fires.
type SessionInvocation struct {
	At      string          `json:"at"`
	Hook    string          `json:"hook,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Apply   *SessionFile    `json:"apply,omitempty"`
}

// ParseSession decodes one recorded session, failing closed on unknown
// fields and on a recording that does not state its provenance.
func ParseSession(raw []byte) (SessionFixture, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f SessionFixture
	if err := dec.Decode(&f); err != nil {
		return f, fmt.Errorf("session fixture: %w", err)
	}
	if f.Source != "synthetic-hand-authored" {
		return f, fmt.Errorf("session fixture source %q is not a known provenance", f.Source)
	}
	if f.Surface != "claude-code-hooks" {
		return f, fmt.Errorf("session fixture surface %q is not claude-code-hooks", f.Surface)
	}
	return f, nil
}

// ParseSessionFS loads and parses one recording from an embedded FS.
func ParseSessionFS(fsys fs.FS, name string) (SessionFixture, error) {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return SessionFixture{}, err
	}
	return ParseSession(raw)
}
