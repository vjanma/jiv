package verbs

// WS4.2 — the claim verb through a real captured session: the rationale a
// claim records is exactly the producer's own text and the adapter-extracted
// final assistant message, each tagged with its source, each a blob of the
// producer's verbatim bytes (FR-301, decision C-4). Nothing jiv composes or
// paraphrases may enter the rationale; the transcript that fed the
// extraction is never retained (Article XII).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/fixtures"
)

const rationaleFinal = `I changed src/a.py so alpha returns "one" and nothing else; the change is minimal on purpose.`

// rationaleSession replays a captured claude-code session whose Stop hook
// carries the transcript path, into a linked worktree of a fresh ledger.
func rationaleSession(t *testing.T) (*harness, string) {
	t.Helper()
	base := fixtures.SessionTree{Files: []fixtures.SessionFile{{Path: "src/a.py", Mode: "100644", Content: "def alpha():\n    return 1\n"}}}
	repoDir := materializeBase(t, base)
	h := newHarnessIn(t, repoDir)
	ws := filepath.Join(filepath.Dir(repoDir), "ws-rationale")
	git(t, repoDir, "worktree", "add", "--detach", ws, "HEAD")

	tr := filepath.Join(t.TempDir(), "sess-rationale.jsonl")
	writeRationaleTranscript(t, tr)

	payload := func(hook, extra string) json.RawMessage {
		s := `{"session_id":"s-1","hook_event_name":"` + hook + `"` + extra + `,"tool_name":"Edit","tool_input":{"file_path":"src/a.py","old_string":"return 1","new_string":"return \"one\""}}`
		return json.RawMessage(s)
	}
	stop := `{"session_id":"s-1","hook_event_name":"Stop","transcript_path":` + jsonString(t, tr) + `}`

	invocations := []fixtures.SessionInvocation{
		{At: "2026-09-24T12:00:00Z", Hook: "SessionStart", Payload: json.RawMessage(`{"session_id":"s-1","hook_event_name":"SessionStart"}`)},
		{At: "2026-09-24T12:01:00Z", Hook: "PreToolUse", Payload: payload("PreToolUse", "")},
		{At: "2026-09-24T12:02:00Z", Hook: "PostToolUse", Payload: payload("PostToolUse", `,"tool_response":{"is_error":false}`),
			Apply: &fixtures.SessionFile{Path: "src/a.py", Mode: "100644", Content: "def alpha():\n    return \"one\"\n"}},
		{At: "2026-09-24T12:03:00Z", Hook: "Stop", Payload: json.RawMessage(stop)},
	}
	intent := h.must("intend", IntendIn{Goal: "rationale capture", Footprint: []string{"src/**"}})
	I := intent["intent"].(string)
	for _, inv := range invocations {
		replayInvocation(t, ws, inv)
	}
	adopt := h.must("adopt", AdoptIn{Host: "claude-code", Locator: ws, Intent: I})
	return h, adopt["attempt"].(string)
}

// writeRationaleTranscript writes the synthetic transcript: a user prompt,
// mid-session turns and tool traffic that must never be retained, and the
// final assistant message whose text is the only thing the capture keeps.
func writeRationaleTranscript(t *testing.T, path string) {
	t.Helper()
	quote, err := json.Marshal(rationaleFinal)
	if err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"USER-PROMPT-NOT-TO-BE-STORED make alpha return one"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu-1","name":"Edit","input":{"file_path":"src/a.py"}}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu-1","content":"TOOL-RESULT-NOT-TO-BE-STORED"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":` + string(quote) + `}]}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func jsonString(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The claim picks up the adapter-extracted final assistant message as an
// assertion tagged with its source, byte-for-byte the producer's text.
func TestClaimRationaleAdapterExtracted(t *testing.T) {
	h, attempt := rationaleSession(t)
	claim := h.must("claim", ClaimIn{Attempt: attempt, Fulfills: true})

	// No --rationale given: the extracted message must still appear, and
	// the empty-reason must be silent.
	if why, ok := claim["rationale_empty_because"]; ok {
		t.Fatalf("claim with an extracted message set rationale_empty_because: %v", why)
	}
	got, ok := claim["rationale"].([]any)
	if !ok || len(got) != 1 {
		t.Fatalf("claim rationale = %v, want exactly the extracted entry", claim["rationale"])
	}

	node, err := h.repo.Graph.Get(context.Background(), claim["claim"].(string))
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := node.Pred()["rationale"].([]any)
	if !ok || len(raw) != 1 {
		t.Fatalf("node rationale = %v", node.Pred()["rationale"])
	}
	entry, _ := raw[0].(map[string]any)
	if entry["kind"] != "assertion" {
		t.Fatalf("rationale kind = %v, want assertion (FR-301)", entry["kind"])
	}
	if entry["source"] != "adapter-extracted" {
		t.Fatalf("rationale source = %v, want adapter-extracted (C-4)", entry["source"])
	}
	blob, _ := entry["blob"].(map[string]any)
	want := digest.SHA256([]byte(rationaleFinal))
	if blob["kind"] != digest.KindSHA256 || blob["value"] != want.Value {
		t.Fatalf("rationale blob = %v, want %s — the claim's rationale must be the producer's exact bytes", entry["blob"], want.String())
	}

	// The why chain renders the source so a reader knows who said it.
	out := h.must("why", WhyIn{Target: claim["claim"].(string)})
	cs, _ := out["claim"].(map[string]any)
	joined := strings.Join(rationaleStrings(cs["rationale"]), " ")
	if !strings.Contains(joined, "adapter-extracted") {
		t.Fatalf("why rationale does not carry the provenance label: %v", cs["rationale"])
	}
}

// Both sources together, each labelled: the producer's own --rationale text
// and the adapter-extracted final message (C-4: both, tagged).
func TestClaimRationaleBothSourcesLabelled(t *testing.T) {
	h, attempt := rationaleSession(t)
	claim := h.must("claim", ClaimIn{Attempt: attempt, Fulfills: true, Rationale: "stream lines instead of reading the whole file"})

	node, err := h.repo.Graph.Get(context.Background(), claim["claim"].(string))
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := node.Pred()["rationale"].([]any)
	if !ok || len(raw) != 2 {
		t.Fatalf("node rationale = %v, want producer-supplied and adapter-extracted entries", node.Pred()["rationale"])
	}
	first, _ := raw[0].(map[string]any)
	second, _ := raw[1].(map[string]any)
	if first["source"] != "producer-supplied" || second["source"] != "adapter-extracted" {
		t.Fatalf("sources = %v, %v; want producer-supplied then adapter-extracted", first["source"], second["source"])
	}
	if first["kind"] != "assertion" || second["kind"] != "assertion" {
		t.Fatalf("kinds must be assertion (FR-301): %v, %v", first["kind"], second["kind"])
	}
	// Each blob is the digest of exactly the text its source supplied,
	// unedited.
	if first["blob"].(map[string]any)["value"] != digest.SHA256([]byte("stream lines instead of reading the whole file")).Value {
		t.Fatalf("producer rationale blob = %v", first["blob"])
	}
	if second["blob"].(map[string]any)["value"] != digest.SHA256([]byte(rationaleFinal)).Value {
		t.Fatalf("adapter rationale blob = %v", second["blob"])
	}
}

// A host without a capture supplies no final message: the honest empty
// rationale with its reason, and no fabricated entry.
func TestClaimRationaleHonestEmpty(t *testing.T) {
	base := fixtures.SessionTree{Files: []fixtures.SessionFile{{Path: "src/a.py", Mode: "100644", Content: "def alpha():\n    return 1\n"}}}
	repoDir := materializeBase(t, base)
	h := newHarnessIn(t, repoDir)
	intent := h.must("intend", IntendIn{Goal: "no rationale", Footprint: []string{"src/**"}})
	git(t, repoDir, "worktree", "add", "--detach", filepath.Join(repoDir, "wt"), "HEAD")
	if err := os.WriteFile(filepath.Join(repoDir, "wt", "src/a.py"), []byte("def alpha():\n    return \"one\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	adopt := h.must("adopt", AdoptIn{Locator: "wt", Intent: intent["intent"].(string)})
	claim := h.must("claim", ClaimIn{Attempt: adopt["attempt"].(string), Fulfills: true})

	raw, ok := claim["rationale_empty_because"].(string)
	if !ok || !strings.Contains(raw, "C-4") {
		t.Fatalf("rationale_empty_because = %v, want the honest C-4 reason", claim["rationale_empty_because"])
	}
	if got := claim["rationale"].([]any); len(got) != 0 {
		t.Fatalf("rationale = %v, want none", got)
	}
}

func rationaleStrings(v any) []string {
	a, _ := v.([]any)
	out := make([]string, 0, len(a))
	for _, e := range a {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
