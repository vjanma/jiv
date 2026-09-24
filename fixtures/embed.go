// Package fixtures embeds the frozen golden fixtures (T-03) so any test can load them.
//
// fixtures/codex is the opposite of the conformance corpus: hand-authored
// synthetic vendor doubles for the Codex surfaces, every one provenance-marked
// "synthetic-hand-authored" (see fixtures/codex/README.md).
package fixtures

import "embed"

//go:embed conformance/*.json conformance/nonstatement/*.json policy/*.yaml
var FS embed.FS

// CodexFS embeds the synthetic Codex vendor fixtures consumed by the
// codex-cloud adapter's contract tests (T-61).
//
//go:embed codex/*.json
var CodexFS embed.FS

// ClaudeCodeFS embeds the synthetic recorded Claude Code sessions consumed by
// the claude-code adapter's replay harness and the claude-code verb-level
// tests (T-23). See fixtures/claude-code/README.md for the format and
// provenance rules.
//
//go:embed claude-code/*.json
var ClaudeCodeFS embed.FS
