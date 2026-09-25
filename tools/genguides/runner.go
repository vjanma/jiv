package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// buildBinaries builds the jiv CLI and the Claude Code hook sidecar into the
// scratch bin directory, exactly as gencliref builds the CLI. The guides
// embed only output produced by these real binaries (Article IX: executed
// examples, never hand-copied).
func buildBinaries(repoRoot, work string) (jiv, hook string, err error) {
	binDir := filepath.Join(work, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", "", err
	}
	jiv = filepath.Join(binDir, "jiv")
	hook = filepath.Join(binDir, "jiv-claude-hook")
	if out, berr := build(repoRoot, "./cmd/jiv", jiv); berr != nil {
		return "", "", fmt.Errorf("build jiv: %v\n%s", berr, out)
	}
	if out, berr := build(repoRoot, "./cmd/jiv-claude-hook", hook); berr != nil {
		return "", "", fmt.Errorf("build jiv-claude-hook: %v\n%s", berr, out)
	}
	return jiv, hook, nil
}

func build(repoRoot, pkg, out string) ([]byte, error) {
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = repoRoot
	return cmd.CombinedOutput()
}

// runner executes scenario commands. Every transcript line the guides render
// is the exact string this runner executes through the shell — env prefixes,
// pipes and redirects included — so display and execution cannot drift.
type runner struct {
	baseEnv []string
}

// run executes cmd in dir and returns stdout and stderr separately. The
// error return is for infrastructure failures (missing binary, fork limits);
// nonzero exit codes are ordinary results the scenarios assert on.
func (r *runner) run(dir, cmd string, stdin []byte) (stdout, stderr string, exit int, err error) {
	c := exec.Command("sh", "-c", cmd)
	c.Dir = dir
	c.Env = r.baseEnv
	c.Stdin = strings.NewReader(string(stdin))
	var outBuf, errBuf strings.Builder
	c.Stdout = &outBuf
	c.Stderr = &errBuf
	if err := c.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		} else {
			return "", "", -1, err
		}
	}
	return outBuf.String(), errBuf.String(), exit, nil
}

// appendErr folds stderr into the transcript the way gencliref renders
// combined output: stdout lines, then any stderr lines trimmed of their
// trailing newline.
func appendErr(stdout, stderr string) string {
	if stderr == "" {
		return stdout
	}
	return strings.TrimRight(stdout, "\n") + "\n" + stderr
}

// gitIdentity are the env vars every scenario's git invocations need (the
// scratch environment has no global git identity) plus pinned commit dates —
// unpinned dates would make commit SHAs (and everything downstream that
// prints them) nondeterministic, which the staleness guard forbids.
var gitIdentity = []string{
	"GIT_AUTHOR_NAME=vj", "GIT_AUTHOR_EMAIL=vj@example.com",
	"GIT_COMMITTER_NAME=vj", "GIT_COMMITTER_EMAIL=vj@example.com",
	"GIT_AUTHOR_DATE=2026-09-24T13:50:00Z", "GIT_COMMITTER_DATE=2026-09-24T13:50:00Z",
}

// baseEnv is the inherited environment for every scenario command: git
// identity, no JIV_* variables (the guides set them per command, in the
// open — ambient config must never change what the binary does), and a
// locale the normalizer can rely on.
func baseEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "JIV_") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, gitIdentity...)
	return append(env, "LC_ALL=C", "TZ=UTC")
}
