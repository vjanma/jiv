package host

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
)

// claudeWorkspace builds a git repository that plays the part of a Claude
// Code session workspace: one commit on main with src/a.py.
func claudeWorkspace(t *testing.T) (string, *gitstore.Repo) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/a.py"), []byte("def alpha():\n    return 1\n"), 0o644)
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "initial")
	g, err := gitstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, g
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// capture runs the sidecar once against ws with the given receipt time and
// hook payload, the way the hook command delivers it.
func capture(t *testing.T, ws, at, hook string, payload map[string]any) {
	t.Helper()
	payload["hook_event_name"] = hook
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JIV_NOW", at)
	if err := CaptureHook(bytes.NewReader(b), ws); err != nil {
		t.Fatalf("CaptureHook(%s): %v", hook, err)
	}
}

func captureLog(t *testing.T, ws string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ws, ".jiv", "capture", "events.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func editPayload(file, old, new string) map[string]any {
	return map[string]any{
		"session_id":     "sess-1",
		"transcript_path": "/home/user/.claude/projects/repo/sess-1.jsonl",
		"tool_name":      "Edit",
		"tool_input": map[string]any{
			"file_path":  file,
			"old_string": old,
			"new_string": new,
			"credential": "SECRET-DO-NOT-PERSIST-0123456789",
		},
	}
}

func TestClaudeCodeRegistered(t *testing.T) {
	if _, err := Get("claude-code"); err != nil {
		t.Fatalf("Get(claude-code): %v", err)
	}
	found := false
	for _, k := range Kinds() {
		if k == "claude-code" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Kinds() = %v, missing claude-code", Kinds())
	}
}

// Article XII: the capture log records the allowlist and nothing else. The
// payload's tool arguments, transcript path and any secrets must be dropped
// at write time.
func TestSidecarDropsNonAllowlistedFields(t *testing.T) {
	ws, _ := claudeWorkspace(t)
	os.WriteFile(filepath.Join(ws, "src/a.py"), []byte("def alpha():\n    return \"one\"\n"), 0o644)

	payload := editPayload("src/a.py", "return 1", "return \"one\"")
	payload["tool_response"] = map[string]any{"filePath": "src/a.py", "structuredPatch": []any{map[string]any{"lines": []string{"-    return 1"}}}}
	capture(t, ws, "2026-09-24T11:02:00Z", "PostToolUse", payload)

	log := captureLog(t, ws)
	for _, banned := range []string{"SECRET-DO-NOT-PERSIST", "transcript", "tool_input", "old_string", "new_string", "credential", "file_path", "structuredPatch"} {
		if strings.Contains(log, banned) {
			t.Fatalf("capture log leaked %q:\n%s", banned, log)
		}
	}

	recs, err := parseCaptureLog(strings.NewReader(log))
	if err != nil {
		t.Fatalf("parse capture log: %v", err)
	}
	if len(recs) != 1 || recs[0].Type != "event" || recs[0].Hook != "PostToolUse" || recs[0].Tool != "Edit" {
		t.Fatalf("records = %+v", recs)
	}
	if recs[0].Exit == nil || *recs[0].Exit != 0 {
		t.Fatalf("exit = %v, want 0", recs[0].Exit)
	}
	if len(recs[0].Links) != 1 {
		t.Fatalf("links = %+v", recs[0].Links)
	}
	want := digest.SHA256([]byte("def alpha():\n    return \"one\"\n"))
	got := recs[0].Links[0]
	if got.Kind != "blob" || got.Digest.Kind != digest.KindSHA256 || got.Digest.Value != want.Value {
		t.Fatalf("link = %+v, want blob/%s", got, want.Value)
	}
	if recs[0].At != "2026-09-24T11:02:00Z" {
		t.Fatalf("at = %q", recs[0].At)
	}
}

func TestSidecarPairsPreAndPost(t *testing.T) {
	ws, g := claudeWorkspace(t)
	os.WriteFile(filepath.Join(ws, "src/a.py"), []byte("def alpha():\n    return \"one\"\n"), 0o644)

	capture(t, ws, "2026-09-24T11:01:00Z", "PreToolUse", editPayload("src/a.py", "return 1", "return \"one\""))
	capture(t, ws, "2026-09-24T11:02:00Z", "PostToolUse", editPayload("src/a.py", "return 1", "return \"one\""))

	a := ClaudeCode{}
	h, err := a.Attach(context.Background(), g, ws, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	events, err := a.Events(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %+v, want one paired event", events)
	}
	ev := events[0]
	if ev.Seq != 1 || ev.Tool != "Edit" || ev.Action != "tool-use" {
		t.Fatalf("event = %+v", ev)
	}
	if ev.At != "2026-09-24T11:01:00Z" {
		t.Fatalf("at = %q, want the PreToolUse receipt time", ev.At)
	}
	if ev.Exit != 0 {
		t.Fatalf("exit = %v, want 0 from the PostToolUse", ev.Exit)
	}
	if len(ev.Links) != 1 || ev.Links[0].Digest.Kind != digest.KindSHA256 {
		t.Fatalf("links = %+v", ev.Links)
	}

	// A PostToolUse with no open Pre still records: completion evidence
	// survives the loss of the start marker.
	capture(t, ws, "2026-09-24T11:03:00Z", "PostToolUse", editPayload("src/a.py", "x", "y"))
	events, err = a.Events(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1].At != "2026-09-24T11:03:00Z" {
		t.Fatalf("events = %+v", events)
	}

	// An unmatched PreToolUse records a pending event, not a dropped one.
	capture(t, ws, "2026-09-24T11:04:00Z", "PreToolUse", editPayload("src/a.py", "y", "z"))
	events, err = a.Events(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[2].Exit != "pending" || events[2].At != "2026-09-24T11:04:00Z" {
		t.Fatalf("unmatched pre = %+v", events[2])
	}
}

// A hook payload the sidecar cannot make sense of must never break the
// session and never poison the log.
func TestSidecarIgnoresUnrelatedHooksAndGarbage(t *testing.T) {
	ws, _ := claudeWorkspace(t)

	capture(t, ws, "2026-09-24T11:00:00Z", "Notification", map[string]any{"session_id": "s"})
	if log := captureLog(t, ws); log != "" {
		t.Fatalf("Notification hook wrote a record:\n%s", log)
	}

	t.Setenv("JIV_NOW", "2026-09-24T11:00:00Z")
	if err := CaptureHook(strings.NewReader("this is not json"), ws); err == nil {
		t.Fatal("garbage payload: want an error, got nil (the binary maps it to exit 0)")
	}
	if log := captureLog(t, ws); log != "" {
		t.Fatalf("garbage payload wrote a record:\n%s", log)
	}
}

func TestSidecarRefusesAppendToCorruptLog(t *testing.T) {
	ws, _ := claudeWorkspace(t)
	capture(t, ws, "2026-09-24T11:00:00Z", "SessionStart", map[string]any{"session_id": "s"})

	path := filepath.Join(ws, ".jiv", "capture", "events.ndjson")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("half a line without a newline")
	f.Close()

	err = CaptureHook(strings.NewReader(`{"session_id":"s","hook_event_name":"SessionStart"}`), ws)
	if err == nil {
		t.Fatal("appending to a corrupt capture log: want an error")
	}
	// The refusal must not have appended anything.
	b, _ := os.ReadFile(path)
	if !strings.HasSuffix(string(b), "without a newline") {
		t.Fatalf("corrupt log was modified:\n%s", b)
	}
}

// Hook events name files; a payload pointing outside the workspace must be
// recorded without links, never followed.
func TestSidecarSkipsEscapingPaths(t *testing.T) {
	ws, _ := claudeWorkspace(t)
	payload := editPayload("../../etc/passwd", "x", "y")
	payload["tool_response"] = map[string]any{"filePath": "../../etc/passwd"}
	capture(t, ws, "2026-09-24T11:02:00Z", "PostToolUse", payload)

	recs, err := parseCaptureLog(strings.NewReader(captureLog(t, ws)))
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || len(recs[0].Links) != 0 {
		t.Fatalf("records = %+v, want one event with no links", recs)
	}
}

func TestClaudeCodeAttachValidatesWorkspace(t *testing.T) {
	ws, g := claudeWorkspace(t)
	a := ClaudeCode{}
	if _, err := a.Attach(context.Background(), g, filepath.Join(filepath.Dir(ws), "missing"), "HEAD"); !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("missing workspace: %v", err)
	}
	// A directory that is its own repository does not share the object store.
	other, _ := claudeWorkspace(t)
	if _, err := a.Attach(context.Background(), g, other, "HEAD"); !errs.Is(err, "E_HOST_UNREACHABLE") {
		t.Fatalf("non-shared workspace: %v", err)
	}
	if _, err := a.Attach(context.Background(), g, ws, "HEAD"); err != nil {
		t.Fatalf("valid workspace: %v", err)
	}
}

func TestGapsBetweenCaptureSegments(t *testing.T) {
	ws, g := claudeWorkspace(t)
	os.WriteFile(filepath.Join(ws, "src/a.py"), []byte("def alpha():\n    return \"one\"\n"), 0o644)

	capture(t, ws, "2026-09-24T11:00:00Z", "SessionStart", map[string]any{"session_id": "s"})
	capture(t, ws, "2026-09-24T11:01:00Z", "PreToolUse", editPayload("src/a.py", "return 1", "return \"one\""))
	capture(t, ws, "2026-09-24T11:02:00Z", "PostToolUse", editPayload("src/a.py", "return 1", "return \"one\""))
	// hooks lost; nothing recorded until the session resumes
	capture(t, ws, "2026-09-24T11:08:00Z", "SessionStart", map[string]any{"session_id": "s"})
	capture(t, ws, "2026-09-24T11:09:00Z", "Stop", map[string]any{"session_id": "s"})

	a := ClaudeCode{}
	h, err := a.Attach(context.Background(), g, ws, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	gaps, err := a.Gaps(h)
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{{"2026-09-24T11:02:00Z", "2026-09-24T11:08:00Z"}}
	if len(gaps) != len(want) || gaps[0] != want[0] {
		t.Fatalf("gaps = %v, want %v", gaps, want)
	}

	// A normal close (stop) followed by nothing produces no trailing gap.
	ws2, g2 := claudeWorkspace(t)
	capture(t, ws2, "2026-09-24T11:00:00Z", "SessionStart", map[string]any{"session_id": "s"})
	capture(t, ws2, "2026-09-24T11:09:00Z", "Stop", map[string]any{"session_id": "s"})
	h2, err := (ClaudeCode{}).Attach(context.Background(), g2, ws2, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	gaps, err = h2Gaps(t, h2)
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 0 {
		t.Fatalf("gaps after clean stop = %v, want none", gaps)
	}
}

func h2Gaps(t *testing.T, h *Handle) ([][2]string, error) {
	t.Helper()
	return (ClaudeCode{}).Gaps(h)
}

// The snapshot is the candidate tree; the capture log is jiv's own runtime
// state and must never enter it, whether untracked or committed. Tracked
// .jiv content the repository itself owns (checks) must survive.
func TestSnapshotExcludesCaptureDir(t *testing.T) {
	ws, g := claudeWorkspace(t)
	os.MkdirAll(filepath.Join(ws, ".jiv/checks"), 0o755)
	os.WriteFile(filepath.Join(ws, ".jiv/checks/ci.sh"), []byte("#!/bin/sh\necho ci ok\n"), 0o755)
	gitRun(t, ws, "add", "-A")
	gitRun(t, ws, "commit", "-q", "-m", "checks")

	// Case 1: untracked capture log.
	os.MkdirAll(filepath.Join(ws, ".jiv/capture"), 0o755)
	os.WriteFile(filepath.Join(ws, ".jiv/capture/events.ndjson"), []byte("{\"type\":\"start\"}\n"), 0o644)
	os.WriteFile(filepath.Join(ws, "src/new.py"), []byte("def gamma():\n    return 3\n"), 0o644)
	tree, err := g.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	listing := gitRun(t, ws, "ls-tree", "-r", "--name-only", tree.Value)
	if !strings.Contains(listing, "src/new.py") || !strings.Contains(listing, ".jiv/checks/ci.sh") {
		t.Fatalf("snapshot lost workspace content:\n%s", listing)
	}
	if strings.Contains(listing, ".jiv/capture") {
		t.Fatalf("capture log entered the snapshot:\n%s", listing)
	}

	// Case 2: the user tracked the capture log themselves.
	gitRun(t, ws, "add", ".jiv/capture/events.ndjson")
	gitRun(t, ws, "commit", "-q", "-m", "oops, tracked the capture log")
	tree, err = g.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	listing = gitRun(t, ws, "ls-tree", "-r", "--name-only", tree.Value)
	if strings.Contains(listing, ".jiv/capture") {
		t.Fatalf("tracked capture log entered the snapshot:\n%s", listing)
	}
	if !strings.Contains(listing, ".jiv/checks/ci.sh") {
		t.Fatalf("snapshot lost tracked checks:\n%s", listing)
	}
}

// Event links must name content that git can produce: the link digest is the
// sha256 of the committed blob, so claim-time matching against the candidate
// tree is meaningful.
func TestFileDigestsMatchGitContent(t *testing.T) {
	ws, g := claudeWorkspace(t)
	os.WriteFile(filepath.Join(ws, "src/a.py"), []byte("def alpha():\n    return \"one\"\n"), 0o644)
	gitRun(t, ws, "add", "-A")
	gitRun(t, ws, "commit", "-q", "-m", "edit a")
	tree, err := g.TreeOf("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	digests, err := g.FileDigests(tree)
	if err != nil {
		t.Fatal(err)
	}
	if len(digests) != 1 {
		t.Fatalf("digests = %v, want one path", digests)
	}
	for path, want := range map[string]string{
		"src/a.py": digest.SHA256([]byte("def alpha():\n    return \"one\"\n")).Value,
	} {
		if digests[path].Value != want {
			t.Fatalf("%s: digest %v, want %s", path, digests[path], want)
		}
		if digests[path].Kind != digest.KindSHA256 {
			t.Fatalf("%s: kind %q", path, digests[path].Kind)
		}
	}
}

func TestClassifyCoverage(t *testing.T) {
	link := func(v string) Link {
		return Link{Kind: "blob", Digest: digest.Digest{Kind: digest.KindSHA256, Value: v}}
	}
	da := digest.Digest{Kind: digest.KindSHA256, Value: "aa"}
	db := digest.Digest{Kind: digest.KindSHA256, Value: "bb"}
	events := []Event{{Seq: 1, Links: []Link{link("aa")}}, {Seq: 2, Links: []Link{link("bb")}}}

	// No events: tree-only regardless of unexplained changes (FR-204).
	cov, covered := ClassifyCoverage(nil, nil, []string{"a", "b"}, map[string]digest.Digest{"a": da, "b": db})
	if cov != "tree-only" || len(covered) != 0 {
		t.Fatalf("no events: %q %v", cov, covered)
	}
	// Events explaining every change: events.
	cov, covered = ClassifyCoverage(events, nil, []string{"a", "b"}, map[string]digest.Digest{"a": da, "b": db})
	if cov != "events" || !covered["a"] || !covered["b"] {
		t.Fatalf("full coverage: %q %v", cov, covered)
	}
	// A gap interval: partial.
	cov, _ = ClassifyCoverage(events, [][2]string{{"t1", "t2"}}, []string{"a", "b"}, map[string]digest.Digest{"a": da, "b": db})
	if cov != "partial" {
		t.Fatalf("gap: %q", cov)
	}
	// An unexplained change with events present: partial.
	cov, covered = ClassifyCoverage(events, nil, []string{"a", "b", "c"}, map[string]digest.Digest{"a": da, "b": db, "c": {Kind: digest.KindSHA256, Value: "cc"}})
	if cov != "partial" || covered["c"] {
		t.Fatalf("unexplained: %q %v", cov, covered)
	}
	// An unexplained change with no events stays tree-only, not partial.
	cov, _ = ClassifyCoverage(nil, nil, []string{"c"}, map[string]digest.Digest{"c": {Kind: digest.KindSHA256, Value: "cc"}})
	if cov != "tree-only" {
		t.Fatalf("no events unexplained: %q", cov)
	}
}

// The hook binary is the real deployment shape for M1: exit 0 always, the
// capture log the only side effect.
func TestClaudeCodeHookBinary(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "jiv-claude-hook")
	build := exec.Command("go", "build", "-o", bin, "./cmd/jiv-claude-hook")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	ws, _ := claudeWorkspace(t)
	os.WriteFile(filepath.Join(ws, "src/a.py"), []byte("def alpha():\n    return \"one\"\n"), 0o644)
	pm := editPayload("src/a.py", "return 1", "return \"one\"")
	pm["hook_event_name"] = "PostToolUse"
	payload, _ := json.Marshal(pm)

	run := func(stdin string) {
		t.Helper()
		cmd := exec.Command(bin)
		cmd.Dir = ws
		cmd.Stdin = strings.NewReader(stdin)
		cmd.Env = append(os.Environ(), "JIV_NOW=2026-09-24T11:02:00Z")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("hook binary failed (a hook must never break the session): %v\n%s", err, out)
		}
	}
	run(string(payload))
	if log := captureLog(t, ws); !strings.Contains(log, `"tool":"Edit"`) {
		t.Fatalf("capture log after binary run:\n%s", log)
	}
	run("still not json") // must exit 0 and write nothing
}
