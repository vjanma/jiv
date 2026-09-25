package main

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"os/exec"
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
	setup []string // what the generator staged before this command (comment lines)
	cmd   string
	out   string
	exit  int
}

// section is one headed block of the guide.
type section struct {
	anchor  string
	heading string
	paras   []string        // raw HTML
	files   []fileBlock     // staged files shown before the transcripts that use them
	runlog  []transcript    // executed commands in order
	notes   []string        // raw HTML printed after the transcripts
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
// the end, when all named tokens are known.
type builder struct {
	g    guide
	r    *runner
	work string
	cur  *section
}

func (b *builder) heading(anchor, heading string) {
	b.g.sections = append(b.g.sections, section{anchor: anchor, heading: heading})
	b.cur = &b.g.sections[len(b.g.sections)-1]
}

// para adds prose; it is lint-checked so an unqualified verdict word cannot
// reach a rendered page.
func (b *builder) para(p string) {
	if err := docgen.LintFR508(html.UnescapeString(p)); err != nil {
		panic(fmt.Sprintf("prose failed the FR-508 lint: %v\n  %s", err, p))
	}
	b.cur.paras = append(b.cur.paras, p)
}

// note adds prose after a section's transcripts (same lint).
func (b *builder) note(p string) {
	if err := docgen.LintFR508(html.UnescapeString(p)); err != nil {
		panic(fmt.Sprintf("note failed the FR-508 lint: %v\n  %s", err, p))
	}
	b.cur.notes = append(b.cur.notes, p)
}

// file stages a file on disk and queues its block.
func (b *builder) file(abs, rel string, content string) {
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o755); err != nil {
		panic(err)
	}
	b.cur.files = append(b.cur.files, fileBlock{path: rel, content: content})
}

// setup records a staged-by-generator line for the next transcript.
func (b *builder) setup(line string) {
	b.cur.runlog = append(b.cur.runlog, transcript{setup: []string{line}})
}

// run executes a shell line verbatim (env prefixes, pipes, redirects and
// all) in dir and records the real output and exit code.
func (b *builder) run(dir, cmd string) {
	if err := docgen.LintFR508(cmd); err != nil {
		panic(fmt.Sprintf("command failed the FR-508 lint: %v\n  %s", err, cmd))
	}
	stdout, stderr, exit, err := b.r.run(dir, cmd, nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", cmd, err))
	}
	b.cur.runlog = append(b.cur.runlog, transcript{
		setup: nil,
		cmd:   cmd,
		out:   appendErr(stdout, stderr),
		exit:  exit,
	})
}

// jivJSON runs a jiv command expected to print one JSON object on stdout and
// returns it parsed, so scenarios can extract ids for token registration.
func (b *builder) jivJSON(dir, cmd string) map[string]any {
	stdout, stderr, exit, err := b.r.run(dir, cmd, nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", cmd, err))
	}
	if exit != 0 {
		panic(fmt.Sprintf("%s: exit %d\n%s\n%s", cmd, exit, stdout, stderr))
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(stdout), &m); err != nil {
		panic(fmt.Sprintf("%s: output is not a JSON object: %v\n%s", cmd, err, stdout))
	}
	b.record(cmd, appendErr(stdout, stderr), exit)
	return m
}

// runExpect records a transcript without asserting success — the guides show
// failures on purpose (fail-closed behavior).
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

func (b *builder) record(cmd, out string, exit int) {
	b.cur.runlog = append(b.cur.runlog, transcript{cmd: cmd, out: out, exit: exit})
}

// name registers a real value under a named placeholder token. The
// normalizer replaces every form (prefixed and bare) with the token.
func (b *builder) name(token string, forms ...string) {
	named := map[string][]string{token: forms}
	for form, tok := range named[token] == nil && false == true && token != "" && map[string][]string{}.apply() {
		_ = form
		_ = tok
	}
}

// seed merges a token→forms registration into the normalizer. Called before
// render; the normalizer is built once with the full table.
func (b *builder) seed(token string, forms ...string) {
	if b.pending == nil {
		b.pending = map[string][]string{}
	}
	b.pending[token] = forms
}

// ---- rendering ----

func renderGuide(g guide) []byte {
	var b strings.Builder
	b.WriteString(docgen.PageHead(g.title, docgen.SiteRoot))
	b.WriteString("\n<div class=\"wrap\">\n")
	b.WriteString(g.mapsTo + "\n")
	for _, p := range g.intro {
		b.WriteString(p + "\n")
	}
	for _, s := range g.sections {
		fmt.Fprintf(&b, "\n<h2 id=%q>%s</h2>\n", s.anchor, html.EscapeString(s.heading))
		for _, f := range s.files {
			writeFileBlock(&b, f)
		}
		writeRunlog(&b, g.n, s.runlog)
		for _, p := range s.paras {
			b.WriteString(p + "\n")
		}
		for _, p := range s.notes {
			b.WriteString(p + "\n")
		}
	}
	fmt.Fprintf(&b, "\n<div class=\"in-this-build\"><span class=\"label\">In this build</span>\n%s</div>\n", g.inThisBuild)
	b.WriteString("\n<footer>\n  " + g.footer + "\n</footer>\n</div>\n</body>\n</html>\n")
	return []byte(b.String())
}

// writeFileBlock renders a staged file as a titled code block.
func writeFileBlock(b *strings.Builder, f fileBlock) {
	fmt.Fprintf(b, "<pre class=\"file\"><span class=\"path\">%s</span><code>", html.EscapeString(f.path))
	b.WriteString(html.EscapeString(strings.TrimRight(f.content, "\n")))
	b.WriteString("</code></pre>\n")
}

// writeRunlog renders a section's executed history: staged lines as
// transcript comments, then command/output/exit — everything normalized
// through the page's normalizer.
func writeRunlog(b *strings.Builder, n *docgen.Normalizer, log []transcript) {
	open := false
	flush := func() {
		if open {
			b.WriteString("</code></pre>\n")
			open = false
		}
	}
	for _, t := range log {
		if t.cmd == "" {
			// staged lines accumulate into the next transcript's comment block
			if !open {
				b.WriteString("<pre class=\"transcript\"><code>")
				open = true
			}
			for _, s := range t.setup {
				fmt.Fprintf(b, "<span class=\"staged\"># %s</span>\n", html.EscapeString(n.Apply(s)))
			}
			continue
		}
		if !open {
			b.WriteString("<pre class=\"transcript\"><code>")
			open = true
		}
		fmt.Fprintf(b, "<span class=\"cmd\">$ %s</span>\n", html.EscapeString(n.Apply(t.cmd)))
		if t.out != "" {
			b.WriteString(html.EscapeString(strings.TrimRight(n.Apply(t.out), "\n")) + "\n")
		}
		if t.exit != 0 {
			fmt.Fprintf(b, "<span class=\"exit\"># exit code %d</span>\n", t.exit)
		}
	}
	flush()
}
