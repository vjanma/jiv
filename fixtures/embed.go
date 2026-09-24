// Package fixtures embeds the frozen golden fixtures (T-03) so any test can load them.
//
// fixtures/codex is the opposite of the conformance corpus: hand-authored
// synthetic vendor doubles for the Codex surfaces, every one provenance-marked
// "synthetic-hand-authored" (see fixtures/codex/README.md).
package fixtures

import "embed"

//go:embed conformance/*.json policy/*.yaml
var FS embed.FS

// CodexFS embeds the synthetic Codex vendor fixtures consumed by the
// codex-cloud adapter's contract tests (T-61).
//
//go:embed codex/*.json
var CodexFS embed.FS
