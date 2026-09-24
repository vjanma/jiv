// Command jiv-claude-hook is the Claude Code hook sidecar (T-23, FR-201,
// Article XII): it reads one hook payload from stdin, appends the allowlisted
// record to the workspace's capture log, and always exits 0 — a capture
// failure must never block a Claude Code session. Install guide:
// fixtures/claude-code/README.md.
package main

import (
	"os"

	"jiv.dev/jiv/internal/host"
)

func main() {
	if err := host.CaptureHook(os.Stdin, workspaceDir()); err != nil {
		// Diagnose on stderr, never fail the session (FR-201).
		os.Stderr.WriteString("jiv-claude-hook: " + err.Error() + "\n")
	}
}

// workspaceDir is the directory Claude Code runs the hook in:
// CLAUDE_PROJECT_DIR when set, otherwise the process working directory.
func workspaceDir() string {
	if d := os.Getenv("CLAUDE_PROJECT_DIR"); d != "" {
		return d
	}
	if d, err := os.Getwd(); err == nil {
		return d
	}
	return "."
}
