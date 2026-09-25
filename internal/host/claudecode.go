package host

// The Claude Code host adapter (T-23, FR-201..204, FR-301, Article XII).
//
// Claude Code invokes hook commands with a JSON payload on stdin for session
// markers (SessionStart, Stop, SessionEnd) and around every tool call
// (PreToolUse / PostToolUse). The sidecar — cmd/jiv-claude-hook, or the
// exported CaptureHook for tests and embedders — appends one allowlisted
// NDJSON record per invocation to <workspace>/.jiv/capture/events.ndjson and
// drops everything else at write time: tool arguments, tool responses and
// transcript paths never reach storage (Article XII).
//
// The adapter attaches to that workspace and reads the capture at claim
// time. This matches the code's HostAdapter as it stands — Events returns a
// slice at claim time, and Attach derives the base — while the spec sketch
// streams events and passes the intent; the delta is resolved in the T-23
// PR rationale per the WS4 preamble: hook payloads arrive from external
// processes, so a capture sidecar read at claim time is the honest shape
// for this interface.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
)

const (
	// captureDir is the sidecar's state directory inside the workspace;
	// CaptureLogName the NDJSON log under it. The directory is excluded
	// from candidate snapshots (gitstore.Snapshot) and ignored by default
	// (.jiv/.gitignore): capture logs are jiv's bookkeeping, not evidence.
	captureDir     = ".jiv/capture"
	CaptureLogName = "events.ndjson"
)

// nowOverride is the capture clock: JIV_NOW when set (tests, replay), else
// the current UTC time — the same override the verbs use.
func nowOverride() string {
	if at := os.Getenv("JIV_NOW"); at != "" {
		return at
	}
	return time.Now().UTC().Format(time.RFC3339)
}

// hookPayload is the subset of Claude Code's hook stdin JSON the sidecar is
// allowed to read. Transcript paths are read, never stored: transcript_path
// is parsed only so the Stop/SessionEnd close can reduce the transcript to
// its final assistant message (rationale.go, C-4); the path itself and every
// other field outside the allowlist never reach a record.
type hookPayload struct {
	SessionID      string         `json:"session_id"`
	HookEventName  string         `json:"hook_event_name"`
	ToolName       string         `json:"tool_name"`
	ToolInput      map[string]any `json:"tool_input"`
	ToolResponse   map[string]any `json:"tool_response"`
	TranscriptPath string         `json:"transcript_path,omitempty"`
}

// captureRecord is one allowlisted line of the capture log. The sidecar
// writes nothing beyond these fields.
type captureRecord struct {
	Type  string `json:"type"`           // start | stop | event
	At    string `json:"at,omitempty"`   // RFC 3339 (JIV_NOW override honored)
	Hook  string `json:"hook,omitempty"` // PreToolUse | PostToolUse
	Tool  string `json:"tool,omitempty"`
	Exit  *int   `json:"exit,omitempty"`
	Links []Link `json:"links,omitempty"`
}

// CaptureHook runs one hook invocation from stdin: it validates the payload,
// reduces it to the allowlisted record, and appends it to the workspace's
// capture log. It never persists tool arguments, tool responses or transcript
// paths (Article XII), and it refuses to append to a log it cannot fully
// parse — a torn or forged capture file fails closed (G-8), never silently.
func CaptureHook(stdin io.Reader, wsDir string) error {
	if err := ensureCaptureLog(wsDir); err != nil {
		return err
	}
	var p hookPayload
	if err := json.NewDecoder(stdin).Decode(&p); err != nil {
		return errs.New("E_PAYLOAD_INVALID", "hook payload is not valid JSON", err.Error(),
			"the Claude Code hook must pass its event JSON on stdin", "echo '{...}' | jiv-claude-hook")
	}

	rec := captureRecord{Type: "event", At: nowOverride()}
	captureClose := false
	switch {
	case p.HookEventName == "SessionStart":
		rec.Type = "start"
	case p.HookEventName == "Stop" || p.HookEventName == "SessionEnd":
		rec.Type = "stop"
		captureClose = true
	case p.HookEventName == "PostToolUse" || (p.ToolResponse != nil && p.ToolName != ""):
		rec.Hook = "PostToolUse"
		rec.Tool = p.ToolName
		if b, ok := p.ToolResponse["is_error"].(bool); ok && b {
			one := 1
			rec.Exit = &one
		} else {
			zero := 0
			rec.Exit = &zero
		}
	case p.HookEventName == "PreToolUse" || (p.ToolResponse == nil && p.ToolName != ""):
		rec.Hook = "PreToolUse"
		rec.Tool = p.ToolName
	default:
		return nil // not a surface this sidecar records
	}
	if rec.Hook == "PostToolUse" {
		links, err := contentLinks(wsDir, p.ToolInput)
		if err != nil {
			return err
		}
		rec.Links = links
	}
	// Rationale channel (rationale.go, C-4): the session close reduces the
	// transcript to its final assistant message — the one producer statement
	// the adapter may extract — into its own log, tagged adapter-extracted.
	// The transcript itself is read once here and never retained.
	if captureClose && p.TranscriptPath != "" {
		ra, err := rationaleRecordFromTranscript(p.TranscriptPath)
		if err != nil {
			return err
		}
		if ra != nil {
			ra.At = rec.At
			if err := appendRationale(wsDir, *ra); err != nil {
				return err
			}
		}
	}
	return appendRecord(wsDir, rec)
}

// contentLinks hashes the file a tool action touched, for writing tools.
// Only the path (allowlisted) and its blob digest leave the boundary.
func contentLinks(wsDir string, toolInput map[string]any) ([]Link, error) {
	rel, ok := toolPath(toolInput)
	if !ok {
		return nil, nil
	}
	abs, ok := safeJoin(wsDir, rel)
	if !ok {
		return nil, nil // escapes the workspace: no link, nothing to hash
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		// Deliberate: a file that vanished between the tool's effect and
		// hook delivery cannot be linked; the event stays linkless.
		return nil, nil
	}
	return []Link{{Kind: "blob", Digest: digest.SHA256(b)}}, nil
}

// toolPath extracts the workspace-relative file path from allowlisted
// tool-input keys.
func toolPath(input map[string]any) (string, bool) {
	for _, k := range []string{"file_path", "notebook_path", "path"} {
		if v, ok := input[k].(string); ok && v != "" {
			return v, true
		}
	}
	return "", false
}

// safeJoin resolves rel under root and reports whether it stays there.
func safeJoin(root, rel string) (string, bool) {
	abs := filepath.Clean(filepath.Join(root, rel))
	inside, err := filepath.Rel(root, abs)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", false
	}
	return abs, true
}

// ensureCaptureLog creates the sidecar's state directory and an empty log
// when missing. Every hook invocation leaves the log present — readers never
// race a missing file — without truncating an existing one (O_APPEND only),
// so a corrupt log stays corrupt for the refusal path to catch.
func ensureCaptureLog(wsDir string) error {
	path := filepath.Join(wsDir, captureDir, CaptureLogName)
	if err := os.MkdirAll(filepath.Join(wsDir, captureDir), 0o755); err != nil {
		return errs.Internal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return errs.Internal(err)
	}
	return f.Close()
}

// appendRecord validates the existing log, then appends one line.
func appendRecord(wsDir string, rec captureRecord) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return errs.Internal(err)
	}
	path := filepath.Join(wsDir, captureDir, CaptureLogName)
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		if b[len(b)-1] != '\n' {
			return errs.New("E_CAPTURE_CORRUPT", "capture log does not end with a newline", path,
				"the last write was torn; jiv refuses to build on a capture it cannot fully parse (fail closed)", "")
		}
		if _, perr := parseCaptureLog(bytes.NewReader(b)); perr != nil {
			return errs.New("E_CAPTURE_CORRUPT", "capture log is not valid capture NDJSON", path, perr.Error(), "")
		}
	} else if err != nil && !os.IsNotExist(err) {
		return errs.Internal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsDir, captureDir), 0o755); err != nil {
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

// parseCaptureLog reads the sidecar's NDJSON log strictly: unknown fields,
// unknown record types, or malformed lines are errors (fail closed, G-8).
func parseCaptureLog(r io.Reader) ([]captureRecord, error) {
	var out []captureRecord
	sc := bufio.NewScanner(r)
	for i := 1; sc.Scan(); i++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec captureRecord
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&rec); err != nil {
			return nil, fmt.Errorf("line %d: %w", i, err)
		}
		switch rec.Type {
		case "start", "stop":
		case "event":
			if rec.Hook != "PreToolUse" && rec.Hook != "PostToolUse" {
				return nil, fmt.Errorf("line %d: unknown hook %q", i, rec.Hook)
			}
		default:
			return nil, fmt.Errorf("line %d: unknown record type %q", i, rec.Type)
		}
		out = append(out, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// eventsFromRecords pairs PreToolUse/PostToolUse records into events.
// Pairing is LIFO per tool — hooks arrive sequentially within a session —
// and the loss cases stay evidence, not silence (FR-204): a PostToolUse with
// no open Pre still records (completion evidence survives the lost start
// marker, stamped with the Post's own time), and a PreToolUse never matched
// flushes as a pending event. Pending work is exactly what a capture gap
// explains.
func eventsFromRecords(recs []captureRecord) []Event {
	var out []Event
	preAts := map[string][]string{} // tool -> pending PreToolUse times (last pairs next)
	seq := 0
	for _, r := range recs {
		if r.Type != "event" {
			continue
		}
		switch r.Hook {
		case "PreToolUse":
			preAts[r.Tool] = append(preAts[r.Tool], r.At)
		case "PostToolUse":
			at := r.At // completion evidence stands alone when the Pre is lost
			if n := len(preAts[r.Tool]); n > 0 {
				at = preAts[r.Tool][n-1]
				preAts[r.Tool] = preAts[r.Tool][:n-1]
			}
			seq++
			out = append(out, Event{
				Seq: seq, At: at, Tool: r.Tool, Action: "tool-use",
				Exit: exitValue(r.Exit), Links: r.Links,
			})
		}
	}
	// Flush pres no Post ever matched, in the order they arrived: recorded
	// as pending, never dropped.
	for _, r := range recs {
		if r.Type == "event" && r.Hook == "PreToolUse" && len(preAts[r.Tool]) > 0 && preAts[r.Tool][0] == r.At {
			preAts[r.Tool] = preAts[r.Tool][1:]
			seq++
			out = append(out, Event{Seq: seq, At: r.At, Tool: r.Tool, Action: "tool-use", Exit: "pending"})
		}
	}
	return out
}

func exitValue(e *int) any {
	if e == nil {
		return nil
	}
	return *e
}

// gapsFromRecords derives the capture-gap intervals (FR-304 edge case):
// from the last captured activity of any kind — event or session marker —
// to the SessionStart that resumes capture after the loss. A session that
// ends with Stop and nothing after it leaves no trailing gap.
func gapsFromRecords(recs []captureRecord) [][2]string {
	var out [][2]string
	lastAt := ""
	for _, r := range recs {
		if r.Type == "start" {
			if lastAt != "" {
				out = append(out, [2]string{lastAt, r.At})
			}
		}
		lastAt = r.At
	}
	return out
}

// ClassifyCoverage derives the claim-time coverage class from the adapter's
// evidence (FR-204): "events" when every changed file is linked by an event,
// "partial" when some are or a capture gap exists, "tree-only" when none
// are. The covered map reports, per changed path, whether an event links
// that path's exact content digest — hunks inside a hook-loss gap resolve to
// unknown authorship, never guessed.
func ClassifyCoverage(events []Event, gaps [][2]string, changed []string, digests map[string]digest.Digest) (string, map[string]bool) {
	linked := map[string]bool{}
	for _, ev := range events {
		for _, l := range ev.Links {
			for path, d := range digests {
				if l.Digest.Kind == d.Kind && l.Digest.Value == d.Value {
					linked[path] = true
				}
			}
		}
	}
	covered := map[string]bool{}
	any, all := false, true
	for _, p := range changed {
		if linked[p] {
			covered[p] = true // only covered paths appear as keys
			any = true
		} else {
			all = false
		}
	}
	switch {
	case !any:
		return "tree-only", covered
	case all && len(gaps) == 0:
		return "events", covered
	default:
		return "partial", covered
	}
}

// ClaudeCode attaches to a Claude Code session workspace: the directory the
// session ran in, sharing the repository's object store, with a capture log
// the sidecar maintained during the session (FR-201..203).
type ClaudeCode struct{}

// Kind is claude-code.
func (ClaudeCode) Kind() string { return "claude-code" }

// Attach validates the locator without ever creating anything: unlike
// git-worktree, a session workspace must already exist — the spec's attach
// binds an existing attempt, it does not start one.
func (ClaudeCode) Attach(ctx context.Context, repo *gitstore.Repo, locator, baseRev string) (*Handle, error) {
	abs := locator
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(repo.Dir, locator)
	}
	abs = filepath.Clean(abs)
	if _, err := os.Stat(abs); err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "locator is not an existing workspace", locator,
			"the claude-code adapter attaches to the directory the session ran in; it never creates one",
			"run the Claude Code session in a checkout or linked worktree of this repository (git worktree add --detach <dir> HEAD), then jiv adopt --host claude-code --locator <dir>")
	}
	wt, err := gitstore.OpenWorktree(abs)
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "locator is not a git workspace", locator,
			"the claude-code adapter snapshots the session's working tree through git",
			"run the session in a linked worktree: git worktree add --detach "+locator+" HEAD")
	}
	if wt.GitDir != repo.GitDir {
		return nil, errs.New("E_HOST_UNREACHABLE", "workspace does not share this repository's object store", locator,
			fmt.Sprintf("its git dir is %s, the repository's is %s; trees written there would not be visible here (Article II)", wt.GitDir, repo.GitDir),
			"use a linked worktree: git worktree add --detach "+locator+" HEAD")
	}
	// The attach binds the workspace's capture as the attempt's evidence
	// base. A rationale channel jiv cannot fully parse would silently
	// swallow the claim's rationale later — refuse here instead (fail
	// closed, G-8); repairing the capture is a human step.
	if _, err := readRationaleLog(abs); err != nil {
		return nil, err
	}
	base, err := wt.TreeOf("HEAD")
	if err != nil {
		return nil, err
	}
	commit, _ := wt.CommitOf("HEAD")
	return &Handle{Kind: "claude-code", Locator: locator, Base: base, BaseCommit: commit, wt: wt}, nil
}

// Base returns the base tree.
func (ClaudeCode) Base(h *Handle) digest.Digest { return h.Base }

// Snapshot writes the workspace's current state as a tree, excluding the
// sidecar's capture directory.
func (ClaudeCode) Snapshot(h *Handle) (digest.Digest, error) { return h.wt.Snapshot() }

// Events reads the capture log and pairs records into allowlisted events
// (FR-204). A workspace with no capture is not an error — it is the
// tree-only story the git-worktree adapter already tells.
func (ClaudeCode) Events(h *Handle) ([]Event, error) {
	recs, err := readCapture(h)
	if err != nil {
		return nil, err
	}
	return eventsFromRecords(recs), nil
}

// Gaps returns the capture-gap intervals recorded by the sidecar's session
// markers (FR-304 edge case).
func (ClaudeCode) Gaps(h *Handle) ([][2]string, error) {
	recs, err := readCapture(h)
	if err != nil {
		return nil, err
	}
	return gapsFromRecords(recs), nil
}

// readCapture loads the capture log; a missing log is an empty capture, a
// corrupt one is an error (fail closed, G-8).
func readCapture(h *Handle) ([]captureRecord, error) {
	path := filepath.Join(h.wt.Dir, captureDir, CaptureLogName)
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errs.Internal(err)
	}
	recs, err := parseCaptureLog(bytes.NewReader(b))
	if err != nil {
		return nil, errs.New("E_CAPTURE_CORRUPT", "capture log is not valid capture NDJSON", path, err.Error(), "")
	}
	return recs, nil
}

// Materialize checks a tree out into a new detached worktree.
func (ClaudeCode) Materialize(repo *gitstore.Repo, tree digest.Digest, locator string) (string, error) {
	return GitWorktree{}.Materialize(repo, tree, locator)
}

// Release does nothing to the workspace; the attempt's release is a ledger event.
func (ClaudeCode) Release(h *Handle) error { return nil }

// GapReporter is implemented by adapters that can report capture-gap
// intervals (FR-304 edge case). Adapters without session markers report none.
type GapReporter interface {
	Gaps(h *Handle) ([][2]string, error)
}

// GapsOf returns an adapter's capture gaps, empty when it cannot report any.
func GapsOf(a Adapter, h *Handle) ([][2]string, error) {
	g, ok := a.(GapReporter)
	if !ok {
		return nil, nil
	}
	return g.Gaps(h)
}

func init() { Register(ClaudeCode{}) }
