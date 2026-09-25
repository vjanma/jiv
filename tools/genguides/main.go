// genguides renders the docs-site adapter guides and verifier guide —
// BUILD-PLAN §5 WS11.3 (Draft 0.2 FR-201..206, Article X, Article XII,
// decisions C-1, C-4, D-25).
//
// Like gencliref (WS11.2), the guides are never hand-written: every example
// is executed against the real jiv binary and its hook sidecars, the actual
// output is embedded (volatile values normalized), and CI regenerates the
// pages and fails on divergence so they cannot drift. The guide generator
// differs in two ways, both deliberate:
//
//   - every transcript line is a shell string executed verbatim (env
//     prefixes, pipes and redirects included), so what the reader sees is
//     what ran — there is no separate argv model to drift;
//   - the clock is pinned with JIV_NOW, so timestamps stay readable and the
//     capture-gap intervals and TTL dates they show teach real semantics.
//
// Usage (from the repository root):
//
//	go run ./tools/genguides          # regenerate the guide pages
//	go run ./tools/genguides -check   # fail if any committed page is stale
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

// GenerateOpts parameterizes one full generation run.
type GenerateOpts struct {
	RepoRoot string // repository root (README/spec links are relative to it)
	JivBin   string // jiv binary; built from ./cmd/jiv when empty
	HookBin  string // sidecar binary; built from ./cmd/jiv-claude-hook when empty
	Work     string // scratch directory for the executed scenarios
}

// guidePages lists every page the generator owns, in generation order.
var guidePages = []string{
	"adapters/index.html", "adapters/git-worktree.html", "adapters/claude-code.html",
	"adapters/codex-cloud.html", "verifiers.html",
}

// Generate runs the full pipeline: build binaries, execute the scenarios,
// render the pages. Deterministic: two runs on the same inputs render
// byte-identical HTML (the scratch directory is fresh per run and the
// normalizer maps it to the canonical display token).
func Generate(opts GenerateOpts) (map[string][]byte, error) {
	jivBin, hookBin := opts.JivBin, opts.HookBin
	if jivBin == "" || hookBin == "" {
		var err error
		jivBin, hookBin, err = buildBinaries(opts.RepoRoot, opts.Work)
		if err != nil {
			return nil, err
		}
	}
	// Fresh scratch per run: adapters derive stable workspace paths from the
	// repository location, so a fixed scratch path would collide with
	// workspaces left behind by an earlier (interrupted) run whose repo was
	// since deleted. The normalizer keeps the displayed paths canonical.
	scratch, err := os.MkdirTemp("", "jiv-guides-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	opts.Work = scratch
	pages := map[string][]byte{
		"adapters/index.html":       renderAdaptersIndex(adaptersIndexScenario(opts, jivBin)),
		"adapters/git-worktree.html": renderGuide(gitWorktreeScenario(opts, jivBin)),
		"adapters/claude-code.html":  renderGuide(claudeCodeScenario(opts, jivBin, hookBin)),
		"adapters/codex-cloud.html":  renderGuide(codexScenario(opts, jivBin)),
		"verifiers.html":             renderGuide(verifierScenario(opts, jivBin)),
	}
	return pages, nil
}

func main() {
	check := flag.Bool("check", false, "regenerate and fail on divergence instead of writing")
	jivBin := flag.String("jiv", "", "prebuilt jiv binary (default: build ./cmd/jiv into the scratch dir)")
	hookBin := flag.String("hook", "", "prebuilt sidecar binary (default: build ./cmd/jiv-claude-hook)")
	work := flag.String("work", "/tmp/jiv-guides", "scratch directory for the executed examples")
	flag.Parse()

	repoRoot, err := os.Getwd()
	if err != nil {
		fatal(err)
	}
	pages, err := Generate(GenerateOpts{RepoRoot: repoRoot, JivBin: *jivBin, HookBin: *hookBin, Work: *work})
	if err != nil {
		fatal(err)
	}
	stale := false
	for _, rel := range guidePages {
		page := pages[rel]
		out := filepath.Join("docs", "site", filepath.FromSlash(rel))
		committed, rerr := os.ReadFile(out)
		switch {
		case os.IsNotExist(rerr):
			fmt.Printf("%s does not exist yet\n", out)
			stale = true
		case rerr != nil:
			fatal(rerr)
		case bytes.Equal(committed, page):
			fmt.Printf("%s is up to date\n", out)
		default:
			line, want, got, ok := firstDiff(committed, page)
			if ok {
				fmt.Printf("%s is stale at line %d — committed %q vs generated %q\n", out, line, want, got)
			} else {
				fmt.Printf("%s is stale\n", out)
			}
			stale = true
		}
	}
	if *check {
		if stale {
			fatal(fmt.Errorf("guide pages are stale; regenerate with: go run ./tools/genguides"))
		}
		fmt.Println("guide pages are up to date")
		return
	}
	for rel, page := range pages {
		out := filepath.Join("docs", "site", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			fatal(err)
		}
		if err := os.WriteFile(out, page, 0o644); err != nil {
			fatal(err)
		}
		fmt.Printf("wrote %s (%d bytes)\n", out, len(page))
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "genguides:", err)
	os.Exit(1)
}
