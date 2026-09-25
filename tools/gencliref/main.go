// gencliref renders the docs-site CLI reference from the frozen CLI contract
// and the real jiv binary — BUILD-PLAN §5 WS11.2 (contracts/cli/commands.yaml,
// Draft 0.2 Article VI / Article X, FR-801..804).
//
// The reference is never hand-written: every command's example is executed
// against the binary in a sample repository and the actual output is embedded
// (volatile ids and timestamps normalized to stable tokens), and CI
// regenerates the page and fails on divergence so it cannot drift.
//
// Usage (from the repository root):
//
//	go run ./tools/gencliref            # regenerate docs/site/cli.html
//	go run ./tools/gencliref -check     # fail if the committed page is stale
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// GenerateOpts parameterizes one full generation run.
type GenerateOpts struct {
	ContractPath string // frozen contract (read-only)
	JivBin       string // jiv binary; built from ./cmd/jiv when empty
	RepoRoot     string // repository root (the seed fixture for the admin example)
	Work         string // scratch directory for the executed scenario
}

// Generate runs the full pipeline: parse the contract, execute the scenario,
// render the page. Deterministic: two runs on the same inputs render
// byte-identical HTML.
func Generate(opts GenerateOpts) ([]byte, error) {
	contract, err := ParseContract(opts.ContractPath)
	if err != nil {
		return nil, err
	}
	bin := opts.JivBin
	if bin == "" {
		bin, err = buildBinary(opts.RepoRoot, opts.Work)
		if err != nil {
			return nil, err
		}
	}
	scenario, err := ExecuteScenario(ScenarioOpts{
		Contract: contract,
		JivBin:   bin,
		RepoRoot: opts.RepoRoot,
		Work:     opts.Work,
	})
	if err != nil {
		return nil, err
	}
	return Render(contract, scenario)
}

func buildBinary(repoRoot, work string) (string, error) {
	bin := filepath.Join(work, "bin", "jiv")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return "", err
	}
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/jiv")
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build jiv: %v\n%s", err, out)
	}
	return bin, nil
}

func main() {
	contract := flag.String("contract", "contracts/cli/commands.yaml", "frozen CLI contract (read-only)")
	out := flag.String("out", "docs/site/cli.html", "page to (re)write")
	check := flag.Bool("check", false, "regenerate and fail on divergence instead of writing")
	jivBin := flag.String("jiv", "", "prebuilt jiv binary (default: build ./cmd/jiv into the scratch dir)")
	work := flag.String("work", "/tmp/jiv-cliref", "scratch directory for the executed examples")
	flag.Parse()

	repoRoot, err := os.Getwd()
	if err != nil {
		fatal(err)
	}
	page, err := Generate(GenerateOpts{
		ContractPath: *contract,
		JivBin:       *jivBin,
		RepoRoot:     repoRoot,
		Work:         *work,
	})
	if err != nil {
		fatal(err)
	}
	if *check {
		committed, rerr := os.ReadFile(*out)
		switch {
		case os.IsNotExist(rerr):
			fatal(fmt.Errorf("%s does not exist; regenerate with: go run ./tools/gencliref", *out))
		case rerr != nil:
			fatal(rerr)
		case bytes.Equal(committed, page):
			fmt.Printf("%s is up to date\n", *out)
			return
		default:
			line, want, got, ok := firstDiff(committed, page)
			if ok {
				fatal(fmt.Errorf("%s is stale at line %d — committed %q vs generated %q; regenerate with: go run ./tools/gencliref", *out, line, want, got))
			}
			fatal(fmt.Errorf("%s is stale; regenerate with: go run ./tools/gencliref", *out))
		}
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(*out, page, 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", *out, len(page))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "gencliref:", err)
	os.Exit(1)
}

// firstDiff locates the first diverging line between the committed page and
// fresh generation, so a staleness failure names the divergence instead of
// sending debugging to the CI logs of whichever platform failed.
func firstDiff(committed, generated []byte) (line int, want, got string, ok bool) {
	scan := func(b []byte) []string {
		return strings.Split(string(bytes.TrimSuffix(b, []byte("\n"))), "\n")
	}
	cw, gw := scan(committed), scan(generated)
	for i := 0; i < len(cw) && i < len(gw); i++ {
		if cw[i] != gw[i] {
			return i + 1, cw[i], gw[i], true
		}
	}
	if len(cw) != len(gw) { // one is a prefix of the other, differing only in trailing lines
		if len(cw) < len(gw) {
			return len(cw) + 1, "<end of committed page>", gw[len(cw)], true
		}
		return len(gw) + 1, cw[len(gw)], "<end of generated page>", true
	}
	return 0, "", "", false
}
