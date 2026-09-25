package host

// WS4.2 — C-4 rationale capture (FR-301, decision C-4, Article XII).
//
// Decision C-4: a claim's rationale is text the producer supplied — never a
// summary jiv writes itself. The producer supplies text two ways: explicitly
// at claim time (--rationale, claim.go's producer-supplied entry) and in the
// host session itself. Of the session, the one statement this adapter may
// extract is the final assistant message: the producer's own closing
// account, taken verbatim from the transcript by the capture sidecar at
// session close, stored in its own log, and tagged adapter-extracted. No
// transcript path, no prompt, no tool bytes — the transcript is read once
// and the message's own bytes are the only thing that survives (Article
// XII); the session-side allowlist (claudecode.go) is untouched.
//
// The channel is deliberately its own log so a later capture-policy decision
// (BUILD-PLAN §0.2 stays open) extends the sidecar with new channels; it
// does not rewrite this one. Beyond C-4 — session or reasoning traces — is
// out of scope until that decision.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"jiv.dev/jiv/internal/errs"
)

// RationaleLogName is the rationale channel under the capture directory.
// Field order in Rationale is the record's wire order: the provenance label
// leads every captured line.
const RationaleLogName = "rationale.ndjson"

// Rationale is one producer statement the capture stored verbatim. Source is
// the provenance label (FR-301): adapter-extracted — the only source the
// sidecar writes — meaning the text is the host session's final assistant
// message, byte for byte, never composed or paraphrased by jiv.
type Rationale struct {
	Type   string `json:"type"`   // assistant-message
	Source string `json:"source"` // adapter-extracted
	At     string `json:"at"`     // RFC 3339, the capture clock
	Text   string `json:"text"`   // the producer's own bytes, verbatim
}

// transcriptTurn is the subset of a Claude Code transcript line the
// extractor reads: the turn type and the assistant message's content blocks.
// Everything else in the transcript — prompts, tool calls and results,
// metadata — is ignored, not parsed into anything retained.
type transcriptTurn struct {
	Type    string `json:"type"`
	Message struct {
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"message"`
}

// rationaleRecordFromTranscript reduces a transcript to its final assistant
// message — the one producer statement C-4 lets the adapter extract. It
// returns nil when the transcript carries no assistant text: there is no
// statement to store, and composing one is exactly what C-4 forbids.
func rationaleRecordFromTranscript(path string) (*Rationale, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errs.New("E_TRANSCRIPT_UNREADABLE", "cannot read the session transcript for rationale extraction", path, err.Error(),
			"check that the Claude Code transcript file exists and is readable; the session is never blocked by this (FR-201)")
	}
	defer f.Close()
	final := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var turn transcriptTurn
		if json.Unmarshal(line, &turn) != nil {
			continue // not a transcript turn: nothing to extract from it
		}
		if turn.Type != "assistant" || turn.Message.Role != "assistant" {
			continue
		}
		for _, c := range turn.Message.Content {
			if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
				final = c.Text // later turns supersede; scanning keeps the last
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, errs.Internal(err)
	}
	if final == "" {
		return nil, nil
	}
	return &Rationale{Type: "assistant-message", Source: "adapter-extracted", Text: final}, nil
}

// appendRationale validates the existing rationale log, then appends one
// record. The rationale log is captured evidence: a log jiv cannot fully
// parse is never extended (G-8, fail closed), so a torn or forged record
// stops the channel instead of silently sitting under later text.
func appendRationale(wsDir string, rec Rationale) error {
	path := filepath.Join(wsDir, captureDir, RationaleLogName)
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		if b[len(b)-1] != '\n' {
			return errs.New("E_CAPTURE_CORRUPT", "rationale log does not end with a newline", path,
				"the last write was torn; jiv refuses to build on a capture it cannot fully parse (fail closed)", "")
		}
		if _, perr := parseRationaleLog(bytes.NewReader(b)); perr != nil {
			return errs.New("E_CAPTURE_CORRUPT", "rationale log is not valid capture NDJSON", path, perr.Error(), "")
		}
	} else if err != nil && !os.IsNotExist(err) {
		return errs.Internal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsDir, captureDir), 0o755); err != nil {
		return errs.Internal(err)
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return errs.Internal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return errs.Internal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return errs.Internal(err)
	}
	return f.Sync()
}

// parseRationaleLog reads the rationale channel strictly: unknown fields,
// unknown record types, unknown sources and malformed lines are errors (fail
// closed, G-8). A record without a provenance label is not a record.
func parseRationaleLog(r io.Reader) ([]Rationale, error) {
	var out []Rationale
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for i := 1; sc.Scan(); i++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec Rationale
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&rec); err != nil {
			return nil, fmt.Errorf("line %d: %w", i, err)
		}
		if rec.Type != "assistant-message" {
			return nil, fmt.Errorf("line %d: unknown record type %q", i, rec.Type)
		}
		if rec.Source != "adapter-extracted" {
			return nil, fmt.Errorf("line %d: unknown rationale source %q (C-4: the adapter records only its own extraction)", i, rec.Source)
		}
		if rec.At == "" {
			return nil, fmt.Errorf("line %d: missing at", i)
		}
		out = append(out, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// readRationaleLog loads the workspace's rationale channel; a missing log is
// no capture, a corrupt one is an error (fail closed, G-8) — the same
// contract readCapture gives the events channel.
func readRationaleLog(wsDir string) ([]Rationale, error) {
	path := filepath.Join(wsDir, captureDir, RationaleLogName)
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errs.Internal(err)
	}
	recs, err := parseRationaleLog(bytes.NewReader(b))
	if err != nil {
		return nil, errs.New("E_CAPTURE_CORRUPT", "rationale log is not valid capture NDJSON", path, err.Error(), "")
	}
	return recs, nil
}

// RationaleText implements host.RationaleExtractor (FR-301, C-4): the final
// assistant message of the last session close on record — the producer's own
// closing statement, verbatim, which the claim verb records tagged
// adapter-extracted. ok is false when the workspace has no capture; the
// claim then states why its rationale is empty. A corrupt log cannot reach
// this reader through the verb path: Attach refuses to bind a workspace
// whose capture jiv cannot fully parse.
func (ClaudeCode) RationaleText(h *Handle) (string, bool) {
	recs, err := readRationaleLog(h.wt.Dir)
	if err != nil || len(recs) == 0 {
		return "", false
	}
	return recs[len(recs)-1].Text, true
}

// The claude-code adapter satisfies the rationale capability the claim verb
// discovers by type assertion; git-worktree deliberately does not.
var _ RationaleExtractor = ClaudeCode{}
