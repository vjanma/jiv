package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Section is one contract command's executed transcript.
type Section struct {
	Command         string              // contract command name
	Example         string              // the contract's example line (provenance)
	ExampleNote     string              // when the executed form differs from the example, why
	Setup           []string            // commands run to stage this example (rendered as transcript comments)
	ExecutedCommand string              // the exact command executed, placeholders resolved
	Output          string              // combined program output, as the binary produced it
	ExitCode        int                 // as the binary exited
	Named           map[string][]string // real values → placeholder tokens (prefixed + bare-hex forms)
}

// Scenario holds the executed evidence for every contract command plus the
// repository preparation shown once on the page.
type Scenario struct {
	Setup    []string
	Sections []Section // in contract order

	// The environment the scenario actually ran in; Render normalizes both
	// out of the transcripts (binary path → jiv, scratch dir → /tmp/jiv-cliref).
	BinPath  string
	WorkPath string
}

// ScenarioOpts parameterizes one executed scenario.
type ScenarioOpts struct {
	Contract *Contract
	JivBin   string
	RepoRoot string // the generator's own checkout (the seed fixture lives here)
	Work     string // scratch directory; wiped at the start of every run
}

// ---- execution plumbing ----

type runner struct {
	bin string
	env []string
}

// run executes the jiv binary with the given argv; display is the command
// line the transcript shows (identical arguments, jiv spelled plainly).
func (r *runner) run(dir, display string, stdin []byte, args ...string) (string, int, error) {
	cmd := exec.Command(r.bin, args...)
	cmd.Dir = dir
	cmd.Env = r.env
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		return "", -1, fmt.Errorf("%s: %w", display, err)
	}
	out := strings.TrimSpace(stdout.String())
	if stderr.Len() > 0 {
		if out != "" {
			out += "\n"
		}
		out += strings.TrimSpace(stderr.String())
	}
	return out, code, nil
}

func (r *runner) git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// scenarioEnv strips every JIV_* variable (the examples' flags carry all
// inputs — no ambient config may change what the binary does) and pins the
// git identity so commits are reproducible.
func scenarioEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "JIV_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"GIT_AUTHOR_NAME=vj", "GIT_AUTHOR_EMAIL=vj@example.com",
		"GIT_COMMITTER_NAME=vj", "GIT_COMMITTER_EMAIL=vj@example.com",
	)
}

var slugRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// slugify matches internal/sign's key-file naming rule.
func slugify(identity string) string {
	return slugRe.ReplaceAllString(identity, "_")
}

const sampleReaderPy = "def read(path):\n    return open(path).read().splitlines()\n"

const streamingReaderPy = "def read(path):\n    with open(path) as f:\n        for line in f:\n            yield line.rstrip(\"\\n\")\n"

const sampleCheckSh = `#!/bin/sh
# The repository's existing CI, wrapped as a check (FR-401): a real
# implementation routes through the repo's own pipeline; this stub runs
# deterministic checks so the executed transcript is stable.
set -e
test -f src/parser/reader.py
echo "checks: all green"
`

// seedFixture is the shape of fixtures/conformance/seeded-intent-chain.json.
type seedFixture struct {
	Keys   map[string]string `json:"keys"`
	Ledger []json.RawMessage `json:"ledger"`
}

// jsonField pulls a top-level string field from a jiv JSON output.
func jsonField(out, field string) string {
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return ""
	}
	s, _ := v[field].(string)
	return s
}

func exampleOf(c *Contract, name string) string {
	for _, cmd := range c.Commands {
		if cmd.Name == name {
			return cmd.Example
		}
	}
	return ""
}

// ExecuteScenario walks every contract command's example against the real
// binary in a fresh sample repository. Dependencies between the examples
// (the claim id feeds verify/admit/revoke/why; a sibling claim must exist
// before admission) follow the quickstart's chronology, which is why the
// executed order is not the contract order.
func ExecuteScenario(opts ScenarioOpts) (*Scenario, error) {
	c := opts.Contract
	// Wipe only the scenario's own artifacts, never Work/bin — the jiv binary
	// is built there and must survive between runs.
	for _, d := range []string{"repo", "conf-repo", "wt-a", "wt-b"} {
		if err := os.RemoveAll(filepath.Join(opts.Work, d)); err != nil {
			return nil, err
		}
	}
	repoDir := filepath.Join(opts.Work, "repo")
	confDir := filepath.Join(opts.Work, "conf-repo")
	for _, dir := range []string{
		filepath.Join(repoDir, "src", "parser"),
		filepath.Join(repoDir, ".jiv", "checks"),
		confDir,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "src", "parser", "reader.py"), []byte(sampleReaderPy), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".jiv", "checks", "ci.sh"), []byte(sampleCheckSh), 0o755); err != nil {
		return nil, err
	}

	r := &runner{bin: opts.JivBin, env: scenarioEnv()}
	if _, err := r.git(repoDir, "init", "-q", "-b", "main"); err != nil {
		return nil, err
	}
	if _, err := r.git(repoDir, "add", "-A"); err != nil {
		return nil, err
	}
	if _, err := r.git(repoDir, "commit", "-q", "--allow-empty", "-m", "initial parser"); err != nil {
		return nil, err
	}

	sc := &Scenario{Setup: []string{
		"$ # sample repository at /tmp/jiv-cliref/repo, one commit on main",
		"$ mkdir -p repo/src/parser repo/.jiv/checks",
		"$ cat > repo/src/parser/reader.py        # def read(path): return open(path).read().splitlines()",
		"$ cat > repo/.jiv/checks/ci.sh          # the repository's existing CI, wrapped as a check",
		"$ (cd repo && git init -q -b main && git add -A && git commit -q -m \"initial parser\")",
	}}

	// step runs one contract example and asserts its expected exit code.
	step := func(dir, name, display string, wantCode int, stdin []byte, args ...string) (string, error) {
		out, code, err := r.run(dir, display, stdin, args...)
		if err != nil {
			return "", err
		}
		if code != wantCode {
			return "", fmt.Errorf("%s exited %d, want %d\n%s", name, code, wantCode, out)
		}
		return out, nil
	}
	sections := map[string]Section{}
	add := func(sec Section) error {
		if _, dup := sections[sec.Command]; dup {
			return fmt.Errorf("scenario ran %s twice", sec.Command)
		}
		sections[sec.Command] = sec
		return nil
	}

	// init — example verbatim; also the working setup for every later example.
	out, err := step(repoDir, "init", "jiv init --principal user:you@example.com", 0, nil, "init", "--principal", "user:you@example.com")
	if err != nil {
		return nil, err
	}
	if err := add(Section{Command: "init", Example: exampleOf(c, "init"), ExecutedCommand: "jiv init --principal user:you@example.com", Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// intend — example verbatim.
	example := exampleOf(c, "intend")
	out, err = step(repoDir, "intend", example, 0, nil, "intend", "make CSV parser streaming", "--footprint", "src/parser/**")
	if err != nil {
		return nil, err
	}
	intent := jsonField(out, "intent")
	if intent == "" {
		return nil, fmt.Errorf("intend output has no intent id:\n%s", out)
	}
	if err := add(Section{Command: "intend", Example: example, ExecutedCommand: example, Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// adopt — the first producer's attempt in a worktree of the sample repo.
	if _, err := r.git(repoDir, "worktree", "add", "../wt-a", "HEAD"); err != nil {
		return nil, err
	}
	example = exampleOf(c, "adopt")
	out, err = step(repoDir, "adopt", fmt.Sprintf("jiv adopt --host git-worktree --locator ../wt-a --intent %s", intent), 0, nil,
		"adopt", "--host", "git-worktree", "--locator", "../wt-a", "--intent", intent)
	if err != nil {
		return nil, err
	}
	attemptA := jsonField(out, "attempt")
	if attemptA == "" {
		return nil, fmt.Errorf("adopt output has no attempt id:\n%s", out)
	}
	if err := add(Section{Command: "adopt", Example: example, Setup: []string{
		"$ # setup — a host workspace to adopt: the same repo checked out as a worktree",
		"$ git worktree add ../wt-a HEAD",
	}, ExecutedCommand: fmt.Sprintf("jiv adopt --host git-worktree --locator ../wt-a --intent %s", intent), Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// claim — the contract example plus the two flags the quickstart journey
	// needs: the claim fulfills the intent (so admit has a decision to make,
	// FR-104) and carries a producer rationale (C-4).
	wtA := filepath.Join(opts.Work, "wt-a")
	if err := os.WriteFile(filepath.Join(wtA, "src", "parser", "reader.py"), []byte(streamingReaderPy), 0o644); err != nil {
		return nil, err
	}
	out, err = step(repoDir, "claim", fmt.Sprintf("jiv claim --attempt %s --stamp --fulfills --rationale \"stream lines instead of reading the whole file\"", attemptA), 0, nil,
		"claim", "--attempt", attemptA, "--stamp", "--fulfills", "--rationale", "stream lines instead of reading the whole file")
	if err != nil {
		return nil, err
	}
	claimA := jsonField(out, "claim")
	if claimA == "" {
		return nil, fmt.Errorf("claim output has no claim id:\n%s", out)
	}
	if err := add(Section{Command: "claim", Example: exampleOf(c, "claim"), ExampleNote: "the scenario adds --fulfills (this claim fulfills the intent once admitted, FR-104) and a producer rationale (C-4) so the admit, why and compare examples below show the full journey", Setup: []string{
		"$ # setup — the producer edits the worktree, then claims the attempt",
		"$ cat > ../wt-a/src/parser/reader.py    # streaming rewrite of read()",
	}, ExecutedCommand: fmt.Sprintf("jiv claim --attempt %s --stamp --fulfills --rationale \"stream lines instead of reading the whole file\"", attemptA), Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// verify — example with the claim id resolved.
	example = exampleOf(c, "verify")
	out, err = step(repoDir, "verify", fmt.Sprintf("jiv verify %s --wait", claimA), 0, nil, "verify", claimA, "--wait")
	if err != nil {
		return nil, err
	}
	if err := add(Section{Command: "verify", Example: example, ExecutedCommand: fmt.Sprintf("jiv verify %s --wait", claimA), Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// compare — two sibling claims; the sibling is staged here because an
	// admitted claim closes its intent (FR-105), which would make a later
	// adopt impossible.
	if _, err := r.git(repoDir, "worktree", "add", "../wt-b", "HEAD"); err != nil {
		return nil, err
	}
	out, err = step(repoDir, "adopt-sibling", fmt.Sprintf("jiv adopt --host git-worktree --locator ../wt-b --intent %s --parent %s", intent, attemptA), 0, nil,
		"adopt", "--host", "git-worktree", "--locator", "../wt-b", "--intent", intent, "--parent", attemptA)
	if err != nil {
		return nil, err
	}
	attemptB := jsonField(out, "attempt")
	if attemptB == "" {
		return nil, fmt.Errorf("sibling adopt output has no attempt id:\n%s", out)
	}
	wtB := filepath.Join(opts.Work, "wt-b")
	if err := os.WriteFile(filepath.Join(wtB, "src", "parser", "reader.py"), []byte(sampleReaderPy+"def read_upper(path):\n    return [line.upper() for line in read(path)]\n"), 0o644); err != nil {
		return nil, err
	}
	outSibling, err := step(repoDir, "claim-sibling", fmt.Sprintf("jiv claim --attempt %s", attemptB), 0, nil, "claim", "--attempt", attemptB)
	if err != nil {
		return nil, err
	}
	claimB := jsonField(outSibling, "claim")
	if claimB == "" {
		return nil, fmt.Errorf("sibling claim output has no claim id:\n%s", outSibling)
	}
	example = exampleOf(c, "compare")
	out, err = step(repoDir, "compare", fmt.Sprintf("jiv compare %s %s", claimA, claimB), 0, nil, "compare", claimA, claimB)
	if err != nil {
		return nil, err
	}
	if err := add(Section{Command: "compare", Example: example, Setup: []string{
		"$ # setup — run before the admit example below: an admitted claim closes its",
		"$ # intent (FR-105), and compare wants two sibling claims (US-4)",
		"$ git worktree add ../wt-b HEAD",
		fmt.Sprintf("$ jiv adopt --host git-worktree --locator ../wt-b --intent %s --parent %s", intent, attemptA),
		"$ printf 'def read_upper(path): ...' >> ../wt-b/src/parser/reader.py   # a second producer's edit",
		fmt.Sprintf("$ jiv claim --attempt %s", attemptB),
	}, ExecutedCommand: fmt.Sprintf("jiv compare %s %s", claimA, claimB), Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// admit — the gate's decision, the same evaluation core as CI uses.
	example = exampleOf(c, "admit")
	out, err = step(repoDir, "admit", fmt.Sprintf("jiv admit %s --mode local", claimA), 0, nil, "admit", claimA, "--mode", "local")
	if err != nil {
		return nil, err
	}
	if err := add(Section{Command: "admit", Example: example, ExecutedCommand: fmt.Sprintf("jiv admit %s --mode local", claimA), Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// revoke — honest stub (T-52): the named teaching error is the real output.
	example = exampleOf(c, "revoke")
	out, err = step(repoDir, "revoke", fmt.Sprintf("jiv revoke %s --reason \"regression in production\"", claimA), 1, nil, "revoke", claimA, "--reason", "regression in production")
	if err != nil {
		return nil, err
	}
	if err := add(Section{Command: "revoke", Example: example, ExecutedCommand: fmt.Sprintf("jiv revoke %s --reason \"regression in production\"", claimA), Output: out, ExitCode: 1}); err != nil {
		return nil, err
	}

	// why — the provenance query resolves the target from path:line.
	example = exampleOf(c, "why")
	out, err = step(repoDir, "why", "jiv why src/parser/reader.py:1", 0, nil, "why", "src/parser/reader.py:1")
	if err != nil {
		return nil, err
	}
	if err := add(Section{Command: "why", Example: example, ExecutedCommand: "jiv why src/parser/reader.py:1", Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// admin — the seed surface needs a conformance-marked repository
	// (QUESTIONS.md Q13) and the fixture signer's public key as a trust
	// anchor; the envelope comes from the frozen conformance fixtures.
	fixturePath := filepath.Join(opts.RepoRoot, "fixtures", "conformance", "seeded-intent-chain.json")
	fixtureData, err := os.ReadFile(fixturePath)
	if err != nil {
		return nil, err
	}
	var fixture seedFixture
	if err := json.Unmarshal(fixtureData, &fixture); err != nil {
		return nil, fmt.Errorf("parse %s: %w", fixturePath, err)
	}
	if len(fixture.Ledger) == 0 {
		return nil, fmt.Errorf("%s has no ledger entries", fixturePath)
	}
	identities := make([]string, 0, len(fixture.Keys))
	for id := range fixture.Keys {
		identities = append(identities, id)
	}
	sort.Strings(identities)
	anchorDir := filepath.Join(confDir, ".jiv", "keys")
	if err := os.MkdirAll(anchorDir, 0o700); err != nil {
		return nil, err
	}
	// The trust anchor is the same key-file shape the keystore reads
	// (internal/sign keyFile) with the private half omitted.
	keyJSON, err := json.Marshal(map[string]string{
		"identity":  identities[0],
		"issuer":    "local-dev",
		"algorithm": "ed25519",
		"public":    fixture.Keys[identities[0]],
	})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(anchorDir, slugify(identities[0])+".json"), keyJSON, 0o600); err != nil {
		return nil, err
	}
	if _, err := r.git(confDir, "init", "-q", "-b", "main"); err != nil {
		return nil, err
	}
	if _, err := r.git(confDir, "commit", "-q", "--allow-empty", "-m", "seed"); err != nil {
		return nil, err
	}
	if _, err = step(confDir, "admin-init", "jiv init --principal user:you@example.com --conformance", 0, nil, "init", "--principal", "user:you@example.com", "--conformance"); err != nil {
		return nil, err
	}
	example = exampleOf(c, "admin")
	out, err = step(confDir, "admin", "jiv admin append-envelope < envelope.json", 0, fixture.Ledger[0], "admin", "append-envelope")
	if err != nil {
		return nil, err
	}
	if err := add(Section{Command: "admin", Example: example, Setup: []string{
		"$ # setup — the seed surface refuses outside a conformance-marked repository",
		"$ # (QUESTIONS.md Q13), so the example runs in a second repository",
		"$ git init -q -b main /tmp/jiv-cliref/conf-repo && git -C /tmp/jiv-cliref/conf-repo commit -q --allow-empty -m seed",
		"$ (cd /tmp/jiv-cliref/conf-repo && jiv init --principal user:you@example.com --conformance)",
		"$ # the envelope comes from fixtures/conformance/seeded-intent-chain.json (first",
		"$ # ledger entry); its signer's public key is installed as a trust anchor in .jiv/keys/",
		"$ cat > .jiv/keys/" + slugify(identities[0]) + ".json",
	}, ExecutedCommand: "jiv admin append-envelope < envelope.json", Output: out, ExitCode: 0}); err != nil {
		return nil, err
	}

	// Backfill every section's named-value map now that all ids are known.
	rawNamed := map[string]string{
		"<intent-id>":        intent,
		"<attempt-id>":       attemptA,
		"<claim-id>":         claimA,
		"<sibling-claim-id>": claimB,
	}
	namedBase := map[string][]string{}
	for token, value := range rawNamed {
		namedBase[token] = []string{value, strings.TrimPrefix(value, "sha256:")}
	}
	namedCompare := map[string][]string{
		"<intent-id>":  {intent, strings.TrimPrefix(intent, "sha256:")},
		"<attempt-id>": {attemptA, strings.TrimPrefix(attemptA, "sha256:")},
		"<claim-a>":    {claimA, strings.TrimPrefix(claimA, "sha256:")},
		"<claim-b>":    {claimB, strings.TrimPrefix(claimB, "sha256:")},
	}

	sc.Sections = make([]Section, 0, len(c.Commands))
	for _, cmd := range c.Commands {
		sec, ok := sections[cmd.Name]
		if !ok {
			return nil, fmt.Errorf("scenario produced no section for contract command %s", cmd.Name)
		}
		if cmd.Name == "compare" {
			sec.Named = namedCompare
		} else {
			sec.Named = namedBase
		}
		sc.Sections = append(sc.Sections, sec)
	}
	sc.BinPath = opts.JivBin
	sc.WorkPath = opts.Work
	return sc, nil
}
