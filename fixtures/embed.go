// Package fixtures embeds the frozen golden fixtures (T-03) so any test can load them.
package fixtures

import "embed"

//go:embed conformance/*.json policy/*.yaml
var FS embed.FS
