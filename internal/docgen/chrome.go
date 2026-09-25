// Page chrome shared by every generated docs page: the head, the top nav
// and the stylesheet link. Hand-written pages (index, concepts) keep their
// own copies; generated pages (CLI reference, guides) all render from here
// so their navigation cannot drift apart.
package docgen

import (
	"fmt"
	"html"
	"strings"
)

// navEntry is one top-nav link, site-root-relative.
type navEntry struct {
	label string
	href  string
}

// nav lists the site's top navigation in display order.
var nav = []navEntry{
	{"Quickstart", "index.html"},
	{"Ledger", "concepts/ledger.html"},
	{"Claims", "concepts/claims.html"},
	{"Policy", "concepts/policy.html"},
	{"Verification", "concepts/verification.html"},
	{"Identity", "concepts/identity.html"},
	{"CLI reference", "cli.html"},
	{"Adapters", "adapters/index.html"},
	{"Verifier guide", "verifiers.html"},
	{"Spec (draft 0.2)", "../SPEC.html"},
}

// PageHead renders the doctype through the nav bar. prefix turns
// site-root-relative hrefs into page-relative ones: "" for pages at the
// site root (cli.html, verifiers.html), "../" for pages one level down
// (adapters/*.html).
func PageHead(title, prefix string) string {
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>jiv — %s</title>\n", html.EscapeString(title))
	fmt.Fprintf(&b, "<link rel=\"stylesheet\" href=\"%sassets/site.css\">\n", prefix)
	b.WriteString("</head>\n<body>\n<nav class=\"top\"><div class=\"wrap\">\n")
	b.WriteString("  <span class=\"brand\">jiv</span>\n")
	for _, n := range nav {
		fmt.Fprintf(&b, "  <a href=\"%s%s\">%s</a>\n", prefix, n.href, html.EscapeString(n.label))
	}
	b.WriteString("</div></nav>\n")
	return b.String()
}
