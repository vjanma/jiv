// Package schemas holds the frozen jiv v0 JSON Schema files (T-01, T-02).
package schemas

import "embed"

//go:embed *.json
var FS embed.FS
