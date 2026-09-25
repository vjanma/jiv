package main

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	"jiv.dev/jiv/internal/docgen"
)

// ---- page model ----

// fileBlock shows a staged file's real content (the scenario wrote exactly
// these bytes — the block is rendered from the same data, never re-typed).
type fileBlock struct {
	path    string
	content string
}

// transcript is one executed shell line. cmd is the exact string the runner
// executed; out is the program's real output; exit is the real exit code.
type transcript struct {
	cmd  string
	out  string
	exit int
}

// item is one ordered piece of a section, so a page reads in exactly the
// order the scenario executed it.
type item struct {
	kind   int // itemPara, itemFile, itemRun
	para   string
	file   fileBlock
	t      transcript
	staged []string // staged-by-generator lines rendered before this transcript
}

const (
	itemPara = iota
	itemFile
	itemRun
)

// section is one headed block of the guide.
type section struct {
	anchor  string
	heading string
	items   []item
}

// guide is one rendered page's content.
type guide struct {
	title       string // <title> suffix, e.g. "Claude Code adapter"
	path        string // docs/site-relative path
	mapsTo      string // raw HTML for the .maps-to block
	intro       []string
	sections    []section
	inThisBuild string // raw HTML for the .in-this-build block
	footer      string // raw HTML
	n           *docgen.Normalizer
}

// builder executes a scenario and accumulates its page. Every helper runs
// the real command first and records the real result — rendering happens at
// the end, once all named tokens are known.
type builder struct {
	g       guide
	r       *runner
	work    string
	pending map[string][]string
	cur     *section
	staged  []string
}

func newBuilder(r *runner, work string) *builder {
	return &builder{r: r, work: work, pending: map[string][]string{}}
}

func (b *builder) heading(anchor, heading string) {
	b.g.sections = append(b.g.sections, section{anchor: anchor, heading: heading})
	b.cur = &b.g.sections[len(b.g.sections)-1]
	b.staged = nil
}

// para adds prose; it is lint-checked so an unqualified verdict word cannot
// reach a rendered page.
func (b *builder) para(p string) {
	b.check(p)
	b.cur.items = append(b.cur.items, item{kind: itemPara, para: p})
}

// file stages a file on disk and queues its block.
func (b *builder) file(abs, rel, content string) {
	b.check(content)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o755); err != nil {
		panic(err)
	}
	b.cur.items = append(b.cur.items, item{kind: itemFile, file: fileBlock{path: rel, content: content}})
}

// stage records what the generator itself staged (files, payloads) and
// renders it as comment lines before the next command — the same honesty
// convention as gencliref's setup comments.
func (b *builder) stage(line string) {
	b.staged = append(b.staged, line)
}

// run executes a shell line verbatim (env prefixes, pipes, redirects and
// all) in dir and records the real output and exit code.
func (b *builder) run(dir, cmd string) {
	stdout, stderr, exit, err := b.r.run(dir, cmd, nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", cmd, err))
	}
	b.record(cmd, appendErr(stdout, stderr), exit)
}

// runExpect records a transcript asserting a specific exit code — the guides
// show failures on purpose (fail-closed behavior), and a scenario that stops
// failing the way the page claims is a bug.
func (b *builder) runExpect(dir, cmd string, wantExit int) {
	stdout, stderr, exit, err := b.r.run(dir, cmd, nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", cmd, err))
	}
	if exit != wantExit {
		panic(fmt.Sprintf("%s: exit %d, want %d\n%s\n%s", cmd, exit, wantExit, stdout, stderr))
	}
	b.record(cmd, appendErr(stdout, stderr), exit)
}

// record appends the executed evidence, linting the displayed text.
func (b *builder) record(cmd, out string, exit int) {
	b.check(cmd)
	if out != "" {
		b.check(out)
	}
	b.cur.items = append(b.cur.items, item{kind: itemRun, staged: b.staged, t: transcript{cmd: cmd, out: out, exit: exit}})
	b.staged = nil
}

// jivJSON runs a jiv command expected to print one JSON object on stdout and
// returns it parsed, so scenarios can extract ids for token registration.
func (b *builder) jivJSON(dir, cmd string) map[string]any {
	stdout, _, exit, err := b.r.run(dir, cmd, nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", cmd, err))
	}
	if exit != 0 {
		panic(fmt.Sprintf("%s: exit %d\n%s", cmd, exit, stdout))
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(stdout), &m); err != nil {
		panic(fmt.Sprintf("%s: output is not a JSON object: %v\n%s", cmd, err, stdout))
	}
	b.record(cmd, stdout, exit)
	return m
}

// seed registers a real value under a named placeholder token; the
// normalizer replaces every form (prefixed and bare) with the token.
func (b *builder) seed(token string, forms ...string) {
	b.pending[token] = forms
}

// check applies the FR-508 lint to a string that will be rendered.
func (b *builder) check(s string) {
	if err := docgen.LintFR508(html.UnescapeString(s)); err != nil {
		panic(fmt.Sprintf("rendered text failed the FR-508 lint: %v\n  %s", err, s))
	}
}

// finish builds the page's normalizer from the seeded tokens. The work token
// is the canonical display path (gencliref's convention): transcripts always
// show /tmp/jiv-guides regardless of the scratch dir actually used.
func (b *builder) finish(bin string) guide {
	b.g.n = docgen.NewPinnedNormalizer(b.pending, bin, b.work, "/tmp/jiv-guides")
	return b.g
}

// ---- rendering ----

// chromePrefix returns the nav/asset href prefix for a page path.
func chromePrefix(path string) string {
	if strings.HasPrefix(path, "adapters/") {
		return "../"
	}
	return ""
}

func renderGuide(g guide) []byte {
	var b strings.Builder
	b.WriteString(docgen.PageHead(g.title, chromePrefix(g.path)))
	b.WriteString("\n<div class=\"wrap\">\n")
	b.WriteString(g.mapsTo + "\n")
	for _, p := range g.intro {
		b.WriteString(p + "\n")
	}
	for _, s := range g.sections {
		fmt.Fprintf(&b, "\n<h2 id=\"%s\">%s</h2>\n", s.anchor, html.EscapeString(s.heading))
		for _, it := range s.items {
			switch it.kind {
			case itemPara:
				b.WriteString(it.para + "\n")
			case itemFile:
				writeFileBlock(&b, it.file)
			case itemRun:
				writeTranscript(&b, g.n, it)
			}
		}
	}
	fmt.Fprintf(&b, "\n<div class=\"in-this-build\"><span class=\"label\">In this build</span>\n%s</div>\n", g.inThisBuild)
	b.WriteString("\n<footer>\n  " + g.footer + "\n</footer>\n</div>\n</body>\n</html>\n")
	return []byte(b.String())
}

// renderAdaptersIndex renders the overview page — same engine, its own name
// for readability at the call site.
func renderAdaptersIndex(g guide) []byte {
	return renderGuide(g)
}

// writeFileBlock renders a staged file as a titled code block.
func writeFileBlock(b *strings.Builder, f fileBlock) {
	fmt.Fprintf(b, "<pre class=\"file\"><span class=\"path\">%s</span>\n<code>", html.EscapeString(f.path))
	b.WriteString(html.EscapeString(strings.TrimRight(f.content, "\n")))
	b.WriteString("</code></pre>\n")
}

// writeTranscript renders one executed command: staged comment lines, the
// command exactly as executed, the program's real output, and the exit code
// when nonzero — everything normalized through the page's normalizer.
func writeTranscript(b *strings.Builder, n *docgen.Normalizer, it item) {
	b.WriteString("<pre class=\"transcript\"><code>")
	for _, s := range it.staged {
		fmt.Fprintf(b, "<span class=\"staged\"># %s</span>\n", html.EscapeString(n.Apply(s)))
	}
	fmt.Fprintf(b, "<span class=\"cmd\">$ %s</span>\n", html.EscapeString(n.Apply(it.t.cmd)))
	if it.t.out != "" {
		b.WriteString(html.EscapeString(strings.TrimRight(n.Apply(it.t.out), "\n")) + "\n")
	}
	if it.t.exit != 0 {
		fmt.Fprintf(b, "<span class=\"exit\"># exit code %d</span>\n", it.t.exit)
	}
	b.WriteString("</code></pre>\n")
}
