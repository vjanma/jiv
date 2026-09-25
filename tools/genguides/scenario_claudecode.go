package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// The Claude Code scenario's staged content: the reader states across the
// session (S1 write → hookless gap edit), the new file S2 writes, the sidecar
// hook settings, and the two session transcripts the rationale channel reads.
const (
	claudeS1ReaderPy = "def read(path):\n    with open(path) as f:\n        for line in f:\n            yield line.rstrip(\"\\n\")\n"

	claudeGapReaderPy = "def read(path):\n    with open(path) as f:\n        for line in f:\n            yield line.rstrip(\"\\n\")  # keep newlines out\n"

	claudeEmitPy = "def emit(lines):\n    print(\"\\n\".join(lines))\n"

	claudeSettingsJSON = `{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "jiv-claude-hook"}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "jiv-claude-hook"}]}],
    "PreToolUse": [{"hooks": [{"type": "command", "command": "jiv-claude-hook"}]}],
    "PostToolUse": [{"hooks": [{"type": "command", "command": "jiv-claude-hook"}]}]
  }
}
`

	claudeTranscriptS1 = "{\"type\":\"assistant\",\"message\":{\"role\":\"assistant\",\"content\":" +
		"[{\"type\":\"text\",\"text\":\"Rewrote read() to stream lines; the tree is ready for verification.\"}]}}\n"

	claudeTranscriptS2 = "{\"type\":\"assistant\",\"message\":{\"role\":\"assistant\",\"content\":" +
		"[{\"type\":\"text\",\"text\":\"Added emit() for line output; reader changes in the gap window were not captured by hooks.\"}]}}\n"

	secretMarker = "SECRET-DO-NOT-PERSIST-0123456789"
)

// claudeCodeScenario executes the Claude Code adapter guide: hook sidecar
// install, a captured two-session attempt with a real capture gap between
// sessions, the Article XII drop-at-write demonstration, labelled rationale
// channels, and the corrupt-capture fail-closed refusal.
func claudeCodeScenario(opts GenerateOpts, jivBin, hookBin string) guide {
	r := &runner{baseEnv: baseEnv()}
	work := filepath.Join(opts.Work, "claude")
	must(os.RemoveAll(work))
	repo := filepath.Join(work, "repo")
	wt := filepath.Join(work, "wt-a")
	wtCorrupt := filepath.Join(work, "wt-b")
	for _, d := range []string{repo, wt, wtCorrupt} {
		must(os.MkdirAll(d, 0o755))
	}

	b := newBuilder(r, work)
	b.g = guide{
		title: "Claude Code adapter",
		path:  "adapters/claude-code.html",
		mapsTo: `<div class="maps-to"><span class="label">Maps to</span>
<code>docs/SPEC.html</code> &ldquo;host adapters&rdquo; &middot; FR-201..FR-204, FR-301, FR-304 &middot;
Article XII &middot; decisions C-4 (rationale channel), C-1 (host set)</div>`,
		footer: `Part of the <a href="index.html">adapter guides</a> · Summarizes
<a href="../../SPEC.html">docs/SPEC.html</a> (draft 0.2).`,
	}
	b.g.intro = []string{
		`<p>The <strong>Claude Code adapter</strong> captures an attempt from the hooks Claude Code
fires around every tool call. A sidecar — <code>jiv-claude-hook</code>, a separate binary —
receives each hook payload on stdin, reduces it to the Article XII allowlist, and appends one
NDJSON record to the workspace's capture log. jiv never runs inside the session and the
session never learns about jiv; adoption reads the capture log at claim time.</p>`,
		`<p>The guide below hooks a sample repository, runs two sessions with a real capture gap
between them (the second session starts after a change landed with no hook watching), shows
the allowlist dropping a marked secret on the floor, and ends with the adapter refusing a
workspace whose capture log has been corrupted. Everything is executed against the real
sidecar and the real binary.</p>`,
	}

	// ---- setup ----
	b.heading("setup", "Install the sidecar and hook the workspace")
	b.para(`<p>Build the sidecar once and register it as the hook command for the four surfaces the
adapter consumes — session markers and the two tool-use hooks (FR-201). The settings live in
the workspace the session will run in; here that is a linked worktree of the sample
repository, matching the M1 shape.</p>`)
	b.para(`<p>Build it from the jiv checkout:</p>`)
	b.run(opts.RepoRoot, fmt.Sprintf("go build -o %s/bin/jiv-claude-hook ./cmd/jiv-claude-hook", opts.Work))
	b.stageSampleRepo(repo)
	runSilent(r, repo,
		"git init -q . && git add .",
		"git commit -qm 'seed the sample parser'",
		"git worktree add -q ../wt-a -b claude-attempt",
	)
	b.stage("worktree ../wt-a created from the sample repository")
	b.file(wt+"/.claude/settings.json", "wt-a/.claude/settings.json", claudeSettingsJSON)

	// ---- intent + adopt before the session (M1 order) ----
	b.heading("adopt", "Create the intent and adopt before the session works")
	b.para(`<p>The M1 order: session starts, adopt binds the attempt, the agent works, claim reads
the capture. Adopting before the work starts is what makes the base tree meaningful — the
attempt's base is the workspace as the session found it.</p>`)
	b.jivJSON(repo, pinned("15:00", jivBin, "init --principal user:vj@example.com"))
	intent := b.jivJSON(repo, pinned("15:01", jivBin, `intend "stream the CSV reader" --footprint 'src/parser/**'`))
	intentID := jivID(intent["intent"])
	b.seed("intent-id", "sha256:"+intentID, intentID)
	adopt := b.jivJSON(repo, pinned("15:02", jivBin, "adopt --host claude-code --locator ../wt-a --intent sha256:"+intentID))
	attemptID := jivID(adopt["attempt"])
	b.seed("attempt-id", "sha256:"+attemptID, attemptID)

	// ---- session 1 ----
	b.heading("session-1", "Session 1: a captured edit")
	b.para(`<p>Claude Code invokes the hook command with the event JSON on stdin. Each invocation
below is the sidecar receiving exactly what the hook delivers — including fields the allowlist
will throw away. The <code>Write</code> payload deliberately carries the tool's arguments with
a marker secret; the step after the session shows it never reached storage.</p>`)
	hook(b, hookBin, "15:03", wt, `{"session_id":"s1","hook_event_name":"SessionStart"}`)
	hook(b, hookBin, "15:04", wt, `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{"file_path":"src/parser/reader.py","content":"def read(path):\n    with open(path) as f:\n`+secretMarker+`\n"}}`)
	writeFileSilent(wt+"/src/parser/reader.py", claudeS1ReaderPy)
	hook(b, hookBin, "15:04", wt, `{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Write","tool_input":{"file_path":"src/parser/reader.py"},"tool_response":{"is_error":false}}`)
	b.stage("transcript file the session wrote; the Stop hook passes its path")
	b.file(filepath.Join(work, "transcript-s1.json"), "transcript-s1.json (the session transcript)", claudeTranscriptS1)
	hook(b, hookBin, "15:05", wt, `{"session_id":"s1","hook_event_name":"Stop","transcript_path":"`+filepath.Join(work, "transcript-s1.json")+`"}`)

	b.heading("capture", "What the capture log holds after one session")
	b.para(`<p>The capture log is the adapter's entire evidence base — <code>.jiv/capture/events.ndjson</code>
in the workspace, plus the rationale channel at session close. Reading it back is the
drop-at-write proof: the payload's arguments and the marker secret are gone, and what remains
is the allowlist — tool identity, timing, exit state, and the blob link of the written file
(PostToolUse hashes the file as the hook observed it, so authorship has something to anchor
to).</p>`)
	b.run(wt, "cat .jiv/capture/events.ndjson")
	b.run(wt, "cat .jiv/capture/rationale.ndjson")
	b.runExpect(wt, fmt.Sprintf("grep -rc %s .jiv/capture/ || true", secretMarker), 0)

	// ---- gap ----
	b.heading("gap", "The gap: a change with no hook watching")
	b.para(`<p>Sessions end; hooks stop firing. A change that lands in that window — here, a second
revision of <code>reader.py</code> made between the two sessions — reaches the capture log as
nothing at all. jiv does not invent events for it; the gap surfaces later as coverage
<code>partial</code> with a declared interval, and the path's authorship is <code>unknown</code>
(FR-304). The silent edit below is the scenario standing in for that lost window.</p>`)
	b.stage("a change lands while no hook is capturing (the gap window)")
	writeFileSilent(wt+"/src/parser/reader.py", claudeGapReaderPy)

	// ---- session 2 ----
	b.heading("session-2", "Session 2: timing evidence and a covered edit")
	b.para(`<p>The second session makes two kinds of tool calls. A <code>Bash</code> invocation is
recorded as timing evidence only — the sidecar cannot attribute tree effects to a shell
command, so its paths (if any change) would be <code>unknown</code>. A <code>Write</code> of a
new file is fully covered: pre-hook, file state, post-hook with its blob link.</p>`)
	hook(b, hookBin, "15:10", wt, `{"session_id":"s2","hook_event_name":"SessionStart"}`)
	hook(b, hookBin, "15:11", wt, `{"session_id":"s2","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"python3 -m unittest discover -q"}}`)
	hook(b, hookBin, "15:11", wt, `{"session_id":"s2","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"python3 -m unittest discover -q"},"tool_response":{"is_error":false}}`)
	hook(b, hookBin, "15:12", wt, `{"session_id":"s2","hook_event_name":"PreToolUse","tool_name":"Write","tool_input":{"file_path":"src/parser/emit.py"}}`)
	b.file(wt+"/src/parser/emit.py", "wt-a/src/parser/emit.py", claudeEmitPy)
	hook(b, hookBin, "15:12", wt, `{"session_id":"s2","hook_event_name":"PostToolUse","tool_name":"Write","tool_input":{"file_path":"src/parser/emit.py"},"tool_response":{"is_error":false}}`)
	b.stage("second session transcript; the Stop hook passes its path")
	b.file(filepath.Join(work, "transcript-s2.json"), "transcript-s2.json (the session transcript)", claudeTranscriptS2)
	hook(b, hookBin, "15:13", wt, `{"session_id":"s2","hook_event_name":"Stop","transcript_path":"`+filepath.Join(work, "transcript-s2.json")+`"}`)

	// ---- claim ----
	b.heading("claim", "Claim the attempt")
	b.para(`<p>Adoption already bound the attempt; claim reads the capture and turns it into
evidence. Coverage comes out <code>partial</code> with the between-sessions interval declared;
authorship is mixed — the file whose final bytes match a hook link is <code>agent</code>, the
file edited inside the gap is <code>unknown</code>. Rationale arrives on two labelled
channels: the producer's own <code>--rationale</code> text, and the final assistant message
the sidecar extracted at session close, tagged <code>adapter-extracted</code> (C-4). Nothing
on the claim is composed by jiv.</p>`)
	runSilent(r, wt, "git add -A", "git commit -qm 'stream the reader, add emit'")
	claim := b.jivJSON(repo, pinned("15:15", jivBin,
		`claim --attempt sha256:`+attemptID+` --fulfills --stamp --rationale "Streaming reader and emit helper; gap window noted."`,
	))
	claimID := jivID(claim["claim"])
	b.seed("claim-id", "sha256:"+claimID, claimID)
	b.jivJSON(repo, pinned("15:16", jivBin, "verify --claims sha256:"+claimID))
	b.jivJSON(repo, pinned("15:17", jivBin, "admit --mode local --claim sha256:"+claimID))

	// ---- fail closed ----
	b.heading("fail-closed", "Fail-closed: a corrupted capture log")
	b.para(`<p>A capture log jiv cannot fully parse is refused, never approximated (G-8, Article
VII). Copy the workspace, tear the log, and both halves of the boundary fail: the sidecar
declines to append (diagnostic on stderr, exit 0 — a capture failure never blocks the
session), and the adapter refuses to bind an attempt whose capture it cannot read.</p>`)
	b.stage("wt-b = a copy of the captured workspace")
	runSilent(r, work, "cp -a wt-a wt-b")
	b.run(wtCorrupt, "printf 'not-json-at-all\\n' >> .jiv/capture/events.ndjson")
	hook(b, hookBin, "15:18", wtCorrupt, `{"session_id":"s3","hook_event_name":"SessionStart"}`)
	b.runExpect(repo, pinned("15:19", jivBin, "adopt --host claude-code --locator ../wt-b --intent sha256:"+intentID), 1)

	// ---- honesty ----
	b.heading("honesty", "What this capture can and cannot prove")
	b.para(`<p>The sidecar records only the allowlist: tool identity, timing, action and exit
state, and links (blob digests). Even the session id is dropped at write time — the record set
is the allowlist, nothing more. Tool arguments, tool responses and transcript paths are read
and never stored; the transcript is read once per session close and reduced to its final
assistant message.</p>`)
	b.para(`<p>Known limits, stated rather than hidden: pairing of pre/post hooks is LIFO per tool
(Claude Code payloads carry no tool-call id), so interleaved calls of the same tool are paired
in reverse completion order; <code>Bash</code> and other non-file tools contribute timing
evidence only; concurrent sessions in one workspace share one capture stream, so gap intervals
may span inter-session holes; and the rationale channel records the last session close's final
assistant message. Every changed path whose candidate bytes do not match a captured link is
attributed <code>unknown</code> — the same honest floor the <a href="git-worktree.html">git-worktree
adapter</a> starts from, with strictly more coverage when hooks survive.</p>`)

	b.produced([]string{
		`<p>The hook payloads, transcripts and worktree are staged by the generator; the sidecar
invocations and every jiv command are executed for real, with the clock pinned per invocation
(<code>JIV_NOW</code>) so the capture intervals and receipt timestamps read consistently.</p>`,
	})
	return b.finish(jivBin)
}

// hook runs one sidecar invocation exactly as Claude Code would: the payload
// on stdin, the workspace as the working directory, the clock pinned.
func hook(b *builder, hookBin, clock, ws, payload string) {
	b.run(ws, fmt.Sprintf("echo '%s' | JIV_NOW=2026-09-24T%s:00Z %s", payload, clock, hookBin))
}

// writeFileSilent writes scenario content without queueing a file block.
func writeFileSilent(path, content string) {
	must(os.MkdirAll(filepath.Dir(path), 0o755))
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		panic(err)
	}
}
