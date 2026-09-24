package host

// WS4.2 — C-4 rationale capture (FR-301, decision C-4, BUILD-PLAN §0.2
// resolution (c)). The only rationale beyond the producer's own --rationale
// text is the final assistant message: extracted by the sidecar at session
// close from the transcript, stored verbatim and tagged adapter-extracted —
// never composed or paraphrased by jiv. The channel is a separate capture
// log so a later capture-policy decision (§0.2 stays open) extends the
// sidecar with new channels; it does not rewrite these. The transcript is
// read once and never retained: no path, no bytes (Article XII).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTranscript writes a synthetic Claude Code transcript (JSONL turns).
// The recorded shape is the documented transcript surface
// (fixtures/claude-code/README.md): {"type":"assistant","message":{"role":
// "assistant","content":[blocks]}}. Earlier turns deliberately carry bytes —
// user prompts, mid-session assistant text, tool results — that the capture
// must never retain; only the final assistant message's own text may leave
// this file, byte for byte.
func writeTranscript(t *testing.T, path, finalText string) {
	t.Helper()
	quote, err := json.Marshal(finalText)
	if err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"USER-PROMPT-NOT-TO-BE-STORED make alpha return one"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"MID-SESSION-TEXT-NOT-TO-BE-STORED alpha returns one now"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu-1","name":"Edit","input":{"file_path":"src/a.py"}}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu-1","content":"TOOL-RESULT-NOT-TO-BE-STORED"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":` + string(quote) + `}]}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rationaleLog(t *testing.T, ws string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ws, ".jiv", "capture", "rationale.ndjson"))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The Stop hook closes the session with the transcript path; the sidecar
// extracts the final assistant message and nothing else.
func TestSidecarExtractsFinalAssistantMessage(t *testing.T) {
	ws, _ := claudeWorkspace(t)
	final := `I updated src/a.py so alpha returns "one"; the file's other logic is untouched.`
	tr := filepath.Join(t.TempDir(), "sess-full.jsonl")
	writeTranscript(t, tr, final)

	os.WriteFile(filepath.Join(ws, "src/a.py"), []byte("def alpha():\n    return \"one\"\n"), 0o644)
	capture(t, ws, "2026-09-24T12:00:00Z", "SessionStart", map[string]any{"session_id": "s"})
	capture(t, ws, "2026-09-24T12:01:00Z", "PreToolUse", editPayload("src/a.py", "return 1", "return \"one\""))
	capture(t, ws, "2026-09-24T12:02:00Z", "PostToolUse", editPayload("src/a.py", "return 1", "return \"one\""))
	capture(t, ws, "2026-09-24T12:03:00Z", "Stop", map[string]any{"session_id": "s", "transcript_path": tr})

	log := rationaleLog(t, ws)
	if strings.Count(log, "\n") != 1 {
		t.Fatalf("rationale log must hold exactly the final assistant message, got:\n%s", log)
	}
	for _, banned := range []string{
		"USER-PROMPT-NOT-TO-BE-STORED", "MID-SESSION-TEXT-NOT-TO-BE-STORED",
		"TOOL-RESULT-NOT-TO-BE-STORED", "transcript_path", "tool_use", "tool_result",
		tr, ".jsonl",
	} {
		if strings.Contains(log, banned) {
			t.Fatalf("rationale log retained %q (Article XII — the transcript leaves only the final message):\n%s", banned, log)
		}
	}
	// "Verbatim" is about the stored value, not the NDJSON encoding: the
	// record's text field must equal the producer's final message exactly.
	var rec Rationale
	if err := json.Unmarshal([]byte(strings.TrimRight(log, "\n")), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Text != final {
		t.Fatalf("rationale log is not the final assistant message verbatim:\n%s", log)
	}
	// Provenance labels on every captured byte (FR-301, C-4): each record
	// names its source, and the only source the adapter writes is its own
	// extraction — never text jiv composed.
	for _, line := range strings.Split(strings.TrimRight(log, "\n"), "\n") {
		if !strings.Contains(line, `"source":"adapter-extracted"`) {
			t.Fatalf("captured rationale byte without provenance label:\n%s", line)
		}
	}
	recs, err := parseRationaleLog(strings.NewReader(log))
	if err != nil {
		t.Fatalf("parse rationale log: %v", err)
	}
	if len(recs) != 1 || recs[0].Type != "assistant-message" || recs[0].Source != "adapter-extracted" || recs[0].Text != final {
		t.Fatalf("records = %+v", recs)
	}
	if recs[0].At != "2026-09-24T12:03:00Z" {
		t.Fatalf("at = %q, want the Stop receipt time", recs[0].At)
	}

	// The events channel is untouched: the message text lives only in the
	// rationale channel (WS4.1's allowlist and pairing unchanged).
	events := captureLog(t, ws)
	if strings.Contains(events, final) {
		t.Fatalf("assistant message text leaked into the events log:\n%s", events)
	}
}

// Stops can fire at every turn end; each records the message final as of
// that stop, and the adapter reports the session's final one — the last
// record — at claim time.
func TestSidecarFinalMessageFollowsLastStop(t *testing.T) {
	ws, g := claudeWorkspace(t)
	dir := t.TempDir()
	first, second := "first turn summary.", "final turn: the change is complete and verified."
	writeTranscript(t, filepath.Join(dir, "a.jsonl"), first)
	writeTranscript(t, filepath.Join(dir, "b.jsonl"), second)

	capture(t, ws, "2026-09-24T12:00:00Z", "Stop", map[string]any{"session_id": "s", "transcript_path": filepath.Join(dir, "a.jsonl")})
	capture(t, ws, "2026-09-24T12:05:00Z", "Stop", map[string]any{"session_id": "s", "transcript_path": filepath.Join(dir, "b.jsonl")})

	a := ClaudeCode{}
	h, err := a.Attach(context.Background(), g, ws, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	text, ok := a.RationaleText(h)
	if !ok || text != second {
		t.Fatalf("rationale = (%q, %v), want the last stop's final message", text, ok)
	}
}

// A Stop without a transcript path captures no rationale: absence is the
// honest record, and the events/gaps surfaces behave exactly as WS4.1 left
// them.
func TestSidecarNoTranscriptNoRationale(t *testing.T) {
	ws, g := claudeWorkspace(t)
	os.WriteFile(filepath.Join(ws, "src/a.py"), []byte("def alpha():\n    return \"one\"\n"), 0o644)
	capture(t, ws, "2026-09-24T12:00:00Z", "SessionStart", map[string]any{"session_id": "s"})
	capture(t, ws, "2026-09-24T12:01:00Z", "PreToolUse", editPayload("src/a.py", "return 1", "return \"one\""))
	capture(t, ws, "2026-09-24T12:02:00Z", "PostToolUse", editPayload("src/a.py", "return 1", "return \"one\""))
	capture(t, ws, "2026-09-24T12:03:00Z", "Stop", map[string]any{"session_id": "s"})

	if _, err := os.Stat(filepath.Join(ws, ".jiv", "capture", "rationale.ndjson")); !os.IsNotExist(err) {
		t.Fatalf("rationale log exists without a transcript: %v", err)
	}
	a := ClaudeCode{}
	h, err := a.Attach(context.Background(), g, ws, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if text, ok := a.RationaleText(h); ok || text != "" {
		t.Fatalf("rationale = (%q, %v), want none", text, ok)
	}
	// WS4.1 semantics untouched.
	if events, err := a.Events(h); err != nil || len(events) != 1 {
		t.Fatalf("events = %+v, %v; want one paired event", events, err)
	}
	if gaps, err := a.Gaps(h); err != nil || len(gaps) != 0 {
		t.Fatalf("gaps = %v, %v; want none", gaps, err)
	}
}

// A transcript that cannot be read is diagnosed on the hook's stderr — the
// session must never break (FR-201) — and nothing is recorded.
func TestSidecarUnreadableTranscriptDiagnosed(t *testing.T) {
	ws, _ := claudeWorkspace(t)
	err := CaptureHook(strings.NewReader(`{"session_id":"s","hook_event_name":"Stop","transcript_path":"`+filepath.Join(t.TempDir(), "missing.jsonl")+`"}`), ws)
	if err == nil {
		t.Fatal("unreadable transcript: want a diagnostic error (the binary maps it to exit 0)")
	}
	if log := rationaleLog(t, ws); log != "" {
		t.Fatalf("unreadable transcript wrote a rationale record:\n%s", log)
	}
}

// A transcript with no assistant text yields no rationale — there is no
// producer statement to store, and inventing one is what C-4 forbids.
func TestSidecarTranscriptWithoutAssistantText(t *testing.T) {
	ws, _ := claudeWorkspace(t)
	tr := filepath.Join(t.TempDir(), "sess.jsonl")
	if err := os.WriteFile(tr, []byte("{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":[{\"type\":\"text\",\"text\":\"hello?\"}]}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	capture(t, ws, "2026-09-24T12:00:00Z", "Stop", map[string]any{"session_id": "s", "transcript_path": tr})
	if log := rationaleLog(t, ws); log != "" {
		t.Fatalf("rationale recorded without any assistant text:\n%s", log)
	}
}

// The rationale log fails closed (G-8). At read: torn lines, unknown
// fields, missing provenance labels, unknown sources and unknown record
// types are refusals. At write: the sidecar never extends a log it cannot
// fully parse, and a log that does not end with a newline (a torn write)
// refuses every append.
func TestRationaleLogFailClosed(t *testing.T) {
	ws, g := claudeWorkspace(t)
	path := filepath.Join(ws, ".jiv", "capture", "rationale.ndjson")
	os.MkdirAll(filepath.Dir(path), 0o755)

	good := `{"type":"assistant-message","source":"adapter-extracted","at":"t","text":"x"}`
	parseCases := map[string]string{
		"torn line":      good + "\n" + `{"torn"`,
		"unknown field":  `{"type":"assistant-message","source":"adapter-extracted","at":"t","text":"x","note":"nope"}` + "\n",
		"missing source": `{"type":"assistant-message","at":"t","text":"x"}` + "\n",
		"unknown source": `{"type":"assistant-message","source":"jiv-composed","at":"t","text":"x"}` + "\n",
		"unknown type":   `{"type":"transcript","source":"adapter-extracted","at":"t","text":"x"}` + "\n",
	}
	for name, body := range parseCases {
		os.WriteFile(path, []byte(body), 0o600)
		if _, err := parseRationaleLog(strings.NewReader(body)); err == nil {
			t.Fatalf("%s: parseRationaleLog accepted corrupt log", name)
		}
		if _, err := (ClaudeCode{}).Attach(context.Background(), g, ws, "HEAD"); err == nil {
			t.Fatalf("%s: attach accepted a workspace with a corrupt rationale log", name)
		}
	}

	// A log that does not end with a newline was torn mid-write: appending
	// refuses and leaves it byte-for-byte intact for inspection.
	os.WriteFile(path, []byte(good), 0o600) // no trailing newline
	before, _ := os.ReadFile(path)
	tr := filepath.Join(t.TempDir(), "t.jsonl")
	writeTranscript(t, tr, "hello")
	if err := CaptureHook(strings.NewReader(`{"session_id":"s","hook_event_name":"Stop","transcript_path":"`+tr+`"}`), ws); err == nil {
		t.Fatal("append to a log without a trailing newline: want a refusal")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatalf("refused append modified the corrupt log")
	}
}

// The claim verb discovers the rationale capability by type assertion
// (host.RationaleExtractor): the claude-code adapter implements it;
// git-worktree deliberately does not, so its claims carry no rationale
// beyond what the producer supplied.
func TestRationaleExtractorSeam(t *testing.T) {
	var a any = GitWorktree{}
	if _, ok := a.(RationaleExtractor); ok {
		t.Fatal("git-worktree unexpectedly implements RationaleExtractor")
	}
}
