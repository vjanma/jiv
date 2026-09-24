// Package journey is the reference producer for the cross-SDK conformance
// fixtures (WS9.3): it walks one claim's whole journey through the PUBLIC Go
// SDK — intend, adopt, claim (stamped), verify, admit, and the honest refusal
// of a stub verb — in a scratch copy of the quickstart's partner repository,
// and writes the captured wire bodies as fixtures for the TypeScript and
// Python suites to verify against (SC-04's mechanism at SDK level, NFR-04).
//
// No live WS6 ledger server exists (BUILD-PLAN WS6), so cross-SDK
// verification is decode conformance: the produced bodies must decode
// losslessly into each SDK's typed surface and re-encode to identical
// canonical JSON. That is what the three suites assert.
//
// Determinism. The bodies are the SDK's real output with two normalizations
// applied, both documented here and in clients/fixtures/README.md:
//
//   - The scratch repository and worktree paths become /repo and /wt.
//   - Content digests (sha256:… node ids and bare git shas) become ordinal
//     sentinels in first-appearance order across the body sequence. Receipt
//     node ids embed a per-run random nonce (internal/verbs/verify.go), so
//     digest bytes cannot be reproducible; distinct digests stay distinct,
//     and cross-references (a trailer naming its claim, an admission naming
//     its receipts) stay consistent because the map is shared.
//
// Everything else is pinned by the capture itself: the ledger clock (JIV_NOW)
// and the git identity and dates of the scratch commits. Regenerate with
//
//	go run ./tools/gensdkfixtures -out clients/fixtures/sdk-go
//
// and commit the result — the fixtures are never hand-edited.
package journey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"jiv.dev/jiv"
)

// The pinned clock, shared with the conformance corpus generator's JIV_NOW
// convention (D-09): every timestamp in the produced bodies reads as this
// instant.
const now = "2026-09-24T12:00:00Z"

// Files are the fixture bodies Capture writes, in the generator's
// normalization order (the first-appearance order for ordinal sentinels).
var Files = []string{"intend.json", "claim.json", "verify.json", "admit.json", "error.not-implemented.json"}

// Capture runs the journey in a scratch repository and writes the normalized
// bodies to out (created if missing).
func Capture(out string) error {
	base, err := os.MkdirTemp("", "jivconf-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(base)
	root := filepath.Join(base, "repo")
	wt := filepath.Join(base, "wt")

	// The ledger clock is read from the environment at Init/Open time.
	if err := os.Setenv("JIV_NOW", now); err != nil {
		return err
	}
	defer func() { _ = os.Unsetenv("JIV_NOW") }() // best-effort restore

	if err := buildRepo(root); err != nil {
		return err
	}
	client, _, err := jiv.Init(root, jiv.InitOptions{Principal: "user:vj@example.com"})
	if err != nil {
		return err
	}
	defer client.Close()
	ctx := context.Background()

	captured := make(map[string][]byte, len(Files))
	capture := func(name, verb string, in any) error {
		raw, err := client.InvokeJSON(ctx, verb, in)
		if err != nil {
			return fmt.Errorf("%s: %w", verb, err)
		}
		captured[name] = raw
		return nil
	}
	intentID := func() string { return idFrom(captured["intend.json"], "intent") }
	claimID := func() string { return idFrom(captured["claim.json"], "claim") }

	// Intend registers the goal and footprint, with the registry's advice.
	if err := capture(Files[0], "intend", jiv.IntendInput{
		Goal:      "make CSV parser streaming",
		Footprint: []string{"src/parser/**"},
	}); err != nil {
		return err
	}
	// Adopt materializes the agent's worktree against the intent. The adopt
	// output is transport plumbing for the slice, not a fixture body — its
	// attempt id feeds the claim.
	adopt, err := client.Adopt(ctx, jiv.AdoptInput{Locator: wt, Intent: intentID()})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(wt, "src/parser/reader.py"),
		[]byte("import io\n\ndef read(path):\n    with io.open(path) as f:\n        for line in f:\n            yield line.rstrip('\\n')\n"), 0o644); err != nil {
		return err
	}
	// Claim records authorship and stamps the Jiv-Claim trailer.
	if err := capture(Files[1], "claim", jiv.ClaimInput{
		Attempt: adopt.Attempt, Stamp: true, Fulfills: true,
		Rationale: "stream lines instead of reading the whole file",
	}); err != nil {
		return err
	}
	// Verify runs the repo's checks and records receipts.
	if err := capture(Files[2], "verify", jiv.VerifyInput{
		Claims: []string{claimID()}, Wait: true,
	}); err != nil {
		return err
	}
	// Admit evaluates the claim against the default policy.
	if err := capture(Files[3], "admit", jiv.AdmitInput{Claim: claimID(), Mode: "local"}); err != nil {
		return err
	}
	// The stub verb refuses honestly (T-52): the error body is the FR-802
	// teaching shape exactly as the registry produced it.
	_, revokeErr := client.InvokeJSON(ctx, "revoke", jiv.RevokeInput{Claim: claimID(), Reason: "regression in production"})
	if !jiv.IsErrorCode(revokeErr, "E_NOT_IMPLEMENTED") {
		return fmt.Errorf("revoke: %w", revokeErr)
	}
	var jivErr *jiv.Error
	if !errors.As(revokeErr, &jivErr) {
		return fmt.Errorf("revoke error is not a *jiv.Error: %v", revokeErr)
	}
	rawErr, err := json.Marshal(jivErr)
	if err != nil {
		return err
	}
	captured[Files[4]] = rawErr

	return writeNormalized(out, captured, pathReplacement{root, "/repo"}, pathReplacement{wt, "/wt"})
}

// buildRepo creates the quickstart's partner repository — a python-ish
// parser, a ci check script, one pinned commit on main.
func buildRepo(dir string) error {
	if err := os.MkdirAll(filepath.Join(dir, "src/parser"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "src/parser/reader.py"),
		[]byte("def read(path):\n    return open(path).read().splitlines()\n"), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"),
		[]byte("#!/bin/sh\nset -e\ngrep -q 'def read' src/parser/reader.py\necho ci ok\n"), 0o755); err != nil {
		return err
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "initial"}} {
		if err := git(dir, args...); err != nil {
			return err
		}
	}
	return nil
}

// git runs one git command with a pinned identity and dates, so every commit
// digest the journey produces is reproducible.
func git(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=jivconf", "GIT_AUTHOR_EMAIL=jivconf@example.com",
		"GIT_COMMITTER_NAME=jivconf", "GIT_COMMITTER_EMAIL=jivconf@example.com",
		"GIT_AUTHOR_DATE=2026-09-24T12:00:00+0000", "GIT_COMMITTER_DATE=2026-09-24T12:00:00+0000",
		"GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %v\n%s", args, err, out)
	}
	return nil
}

// idFrom pulls one top-level id field out of a captured body.
func idFrom(raw []byte, field string) string {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return ""
	}
	id, _ := body[field].(string)
	return id
}

// Digest values the normalizer replaces, wherever they appear: node ids are
// sha256:-prefixed hex (they vary per run because signatures are part of the
// signed statement), and the same ids also surface bare — as 64-hex in
// refs/jiv/claims tree refs, full or abbreviated (7-40 hex) git shas (D-20)
// — including embedded in composite strings like the Jiv-Claim trailer and
// admission prose. One combined pattern with leftmost-first alternation: the
// sha256: form wins where both would match, and replacement output is never
// rescanned, so minted sentinels stay put.
var digestPattern = regexp.MustCompile(`sha256:[0-9a-f]{64}|\b[0-9a-f]{64}\b|\b[0-9a-f]{7,40}\b`)

// ordinalFor returns the stable sentinel for one digest value, minting the
// next ordinal on first sight.
func ordinalFor(digest string, ordinals map[string]string, next *int) string {
	if sentinel, ok := ordinals[digest]; ok {
		return sentinel
	}
	sentinel := fmt.Sprintf("sha256:%064x", *next)
	ordinals[digest] = sentinel
	*next++
	return sentinel
}

// pathReplacement rewrites one scratch path to its fixed sentinel.
type pathReplacement struct{ from, to string }

// writeNormalized normalizes the captured bodies (shared ordinal map, in
// Files order) and writes them to out as indented JSON with a trailing
// newline. Map keys are re-sorted by encoding/json, so the bytes depend only
// on the normalized tree.
func writeNormalized(out string, captured map[string][]byte, paths ...pathReplacement) error {
	ordinals := map[string]string{}
	next := 0
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for _, name := range Files {
		var body any
		if err := json.Unmarshal(captured[name], &body); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		normalized := normalize(body, paths, ordinals, &next)
		b, err := json.MarshalIndent(normalized, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, name), append(b, '\n'), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// normalize rewrites the strings that vary between runs: the scratch paths
// become their sentinels, and every digest value becomes an ordinal sentinel
// (first appearance, walk order: map keys sorted, slices in index order).
func normalize(v any, paths []pathReplacement, ordinals map[string]string, next *int) any {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(t))
		for _, k := range keys {
			out[k] = normalize(t[k], paths, ordinals, next)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = normalize(e, paths, ordinals, next)
		}
		return out
	case string:
		for _, p := range paths {
			t = strings.ReplaceAll(t, p.from, p.to)
		}
		if digestPattern.MatchString(t) {
			return digestPattern.ReplaceAllStringFunc(t, func(d string) string {
				s := ordinalFor(d, ordinals, next)
				if strings.HasPrefix(d, "sha256:") {
					return s
				}
				return strings.TrimPrefix(s, "sha256:")
			})
		}
		return t
	default:
		return v
	}
}
