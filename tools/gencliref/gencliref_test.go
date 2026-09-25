package main

// Tests for the WS11.2 CLI reference generator (BUILD-PLAN §5 WS11.2).
//
// The generator renders docs/site/cli.html from the frozen contract
// contracts/cli/commands.yaml — never hand-written — and executes every
// command's example against the real jiv binary so the docs cannot lie.
// These tests are written first (CLAUDE.md rule 9) and define the contract:
//
//   1. the frozen contract table parses completely and in order;
//   2. FR-508 wording rules hold on every rendered string;
//   3. every example is executed (real binary, real output, no residue);
//   4. rendering is deterministic — two full runs produce identical bytes,
//      which is what makes the CI staleness guard possible;
//   5. the rendered page keeps the site's chrome and quickstart-first nav;
//   6. the generator never writes anything under contracts/.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// contractHelpGaps lists flag rows whose help text is missing from the
// frozen contract (contracts-v0.4). The generator never invents contract
// wording, so these render as an em dash; tracked by the contract-change
// issue opened when the generator was built.
var contractHelpGaps = map[string]bool{
	"init.principal":   true,
	"init.durable-ref": true,
	"init.sign-policy": true,
}

// repoRoot locates the checkout the test package lives in.
func repoRoot(t *testing.T) string {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(cwd, "..", "..")
	if _, err := os.Stat(filepath.Join(root, "contracts", "cli", "commands.yaml")); err != nil {
		t.Fatalf("cannot locate repo root from %s: %v", cwd, err)
	}
	return root
}

// buildJiv builds the real binary once per test process.
func buildJiv(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "jiv")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/jiv")
	cmd.Dir = repoRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build jiv: %v\n%s", err, out)
	}
	return bin
}

// unresolvedPlaceholder matches an `<intent-id>`-style contract placeholder
// that the scenario failed to resolve. (The admin example's stdin redirect
// `< envelope.json` does not match — a placeholder never starts with a space.)
var unresolvedPlaceholder = regexp.MustCompile(`<[a-z][a-z0-9-]*>`)

func hashTree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&b, "%s\x00%s\x00", path, hex.EncodeToString(sum[:]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	total := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(total[:])
}

// 1. The frozen contract parses completely and in order.
func TestParseContractTable(t *testing.T) {
	c, err := ParseContract(filepath.Join(repoRoot(t), "contracts", "cli", "commands.yaml"))
	if err != nil {
		t.Fatalf("parse contract: %v", err)
	}
	if !strings.HasPrefix(c.Version, "contracts-v") {
		t.Errorf("contract version %q does not start with contracts-v", c.Version)
	}
	wantOrder := []string{"intend", "adopt", "claim", "verify", "compare", "admit", "revoke", "why", "init", "admin"}
	if len(c.Commands) != len(wantOrder) {
		t.Fatalf("got %d commands, want %d", len(c.Commands), len(wantOrder))
	}
	for i, name := range wantOrder {
		if c.Commands[i].Name != name {
			t.Errorf("commands[%d] = %q, want %q (contract order is the reference order)", i, c.Commands[i].Name, name)
		}
	}
	bootstrap := map[string]bool{"init": true, "admin": true}
	for _, cmd := range c.Commands {
		if cmd.Summary == "" || cmd.Example == "" || cmd.IO == "" {
			t.Errorf("%s: summary, example and io must all be non-empty", cmd.Name)
		}
		if cmd.Bootstrap != bootstrap[cmd.Name] {
			t.Errorf("%s: bootstrap = %v, want %v", cmd.Name, cmd.Bootstrap, bootstrap[cmd.Name])
		}
		for _, f := range cmd.Flags {
			switch f.Kind {
			case "string", "list", "bool":
			default:
				t.Errorf("%s.%s: unknown flag kind %q", cmd.Name, f.Field, f.Kind)
			}
			if f.Help == "" && !contractHelpGaps[cmd.Name+"."+f.Field] {
				t.Errorf("%s.%s: empty help", cmd.Name, f.Field)
			}
		}
	}
	if len(c.GlobalFlags) != 3 {
		t.Errorf("global flags = %d, want 3 (--human, --json, --budget)", len(c.GlobalFlags))
	}
	if len(c.ExitCodes) != 4 {
		t.Errorf("exit codes = %d, want 4 (0/1/3/4, FR-801)", len(c.ExitCodes))
	}
	// Positional flags are load-bearing for executing the examples.
	wantPos := map[string]string{
		"intend.goal":   "string",
		"adopt.locator": "string",
		"claim.attempt": "string",
		"why.target":    "string",
	}
	for key, kind := range wantPos {
		parts := strings.SplitN(key, ".", 2)
		f := findFlag(c, parts[0], parts[1])
		if f == nil || !f.Positional {
			t.Errorf("%s must be positional (the contract's examples rely on it)", key)
		} else if f.Kind != kind {
			t.Errorf("%s kind = %s, want %s", key, f.Kind, kind)
		}
	}
	vf := findFlag(c, "verify", "claims")
	if vf == nil || !vf.ListPositional {
		t.Errorf("verify.claims must be list_positional (the example passes ids bare)")
	}
}

func findFlag(c *Contract, cmd, field string) *Flag {
	for _, cm := range c.Commands {
		if cm.Name != cmd {
			continue
		}
		for i := range cm.Flags {
			if cm.Flags[i].Field == field {
				return &cm.Flags[i]
			}
		}
	}
	return nil
}

// 2. FR-508: no rendered string says verified/correct/safe without "policy"
// adjacent — the same rule internal/verbs enforces on its own literals.
func TestFR508Lint(t *testing.T) {
	violations := []string{
		"this build is verified",
		"the claim is correct",
		"safe to merge",
		"Verified!",
	}
	for _, s := range violations {
		if LintFR508(s) == nil {
			t.Errorf("LintFR508(%q) = nil, want a violation", s)
		}
	}
	clean := []string{
		"admitted under policy default@0",
		"verified under policy default@0 (tier standard)",
		"register a goal and footprint",
		"evaluate the policy tier over a claim's receipts",
	}
	for _, s := range clean {
		if err := LintFR508(s); err != nil {
			t.Errorf("LintFR508(%q) = %v, want nil", s, err)
		}
	}

	// Every contract string the page will render must pass.
	c, err := ParseContract(filepath.Join(repoRoot(t), "contracts", "cli", "commands.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range c.Commands {
		for _, s := range []string{cmd.Summary, cmd.Example, cmd.IO} {
			if err := LintFR508(s); err != nil {
				t.Errorf("%s: contract string violates FR-508: %v", cmd.Name, err)
			}
		}
		for _, f := range cmd.Flags {
			if err := LintFR508(f.Help); err != nil {
				t.Errorf("%s.%s: flag help violates FR-508: %v", cmd.Name, f.Field, err)
			}
		}
	}
}

// 3. Every example is executed against the real binary; outputs are real.
func TestExecuteExamples(t *testing.T) {
	bin := buildJiv(t)
	root := repoRoot(t)
	c, err := ParseContract(filepath.Join(root, "contracts", "cli", "commands.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sc, err := ExecuteScenario(ScenarioOpts{
		Contract: c,
		JivBin:   bin,
		RepoRoot: root,
		Work:     filepath.Join(t.TempDir(), "jiv-cliref"),
	})
	if err != nil {
		t.Fatalf("execute scenario: %v", err)
	}
	if len(sc.Sections) != len(c.Commands) {
		t.Fatalf("scenario produced %d sections, want %d (one per contract command)", len(sc.Sections), len(c.Commands))
	}
	byName := map[string]Section{}
	for _, s := range sc.Sections {
		byName[s.Command] = s
		if strings.TrimSpace(s.Output) == "" {
			t.Errorf("%s: executed output is empty — examples must embed real output", s.Command)
		}
		if unresolvedPlaceholder.MatchString(s.ExecutedCommand) {
			t.Errorf("%s: executed command still contains an unresolved placeholder: %s", s.Command, s.ExecutedCommand)
		}
	}
	// init: real created-files listing
	if !strings.Contains(byName["init"].Output, `"created"`) {
		t.Errorf("init output missing created files:\n%s", byName["init"].Output)
	}
	// intend: advice with a policy reference
	if !strings.Contains(byName["intend"].Output, `"advice"`) {
		t.Errorf("intend output missing advice:\n%s", byName["intend"].Output)
	}
	// admit: the scenario claim carries --fulfills, so the decision is admit
	if !strings.Contains(byName["admit"].Output, `"decision": "admit"`) {
		t.Errorf("admit output should record decision admit:\n%s", byName["admit"].Output)
	}
	if byName["admit"].ExitCode != 0 {
		t.Errorf("admit exit code = %d, want 0", byName["admit"].ExitCode)
	}
	// revoke is E_NOT_IMPLEMENTED in this build (T-52) — the reference shows
	// the stub's named error, never prose about it. compare is implemented
	// since PR #12 and must show its real per-claim report (T-51, FR-704).
	if !strings.Contains(byName["revoke"].Output, "E_NOT_IMPLEMENTED") {
		t.Errorf("revoke output should carry the stub's E_NOT_IMPLEMENTED error:\n%s", byName["revoke"].Output)
	}
	if byName["revoke"].ExitCode != 1 {
		t.Errorf("revoke exit code = %d, want 1 (teaching error)", byName["revoke"].ExitCode)
	}
	if strings.Contains(byName["compare"].Output, "E_NOT_IMPLEMENTED") {
		t.Errorf("compare output is the stub's teaching error; the verb landed in PR #12:\n%s", byName["compare"].Output)
	}
	if byName["compare"].ExitCode != 0 {
		t.Errorf("compare exit code = %d, want 0:\n%s", byName["compare"].ExitCode, byName["compare"].Output)
	}
	if !strings.Contains(byName["compare"].Output, `"per_claim"`) {
		t.Errorf("compare output missing the per_claim report:\n%s", byName["compare"].Output)
	}
	// why: the admitted claim resolves from path:line
	if !strings.Contains(byName["why"].Output, `"record"`) {
		t.Errorf("why output missing record:\n%s", byName["why"].Output)
	}
	// admin: the envelope lands (exit 0; the appended state is chain-checked,
	// which the exit code reflects — output shape asserted by structure tests)
	if byName["admin"].ExitCode != 0 {
		t.Errorf("admin exit code = %d, want 0 (the seeded envelope must append cleanly):\n%s", byName["admin"].ExitCode, byName["admin"].Output)
	}
	// claim: tree-only coverage is part of the honest authorship story
	if !strings.Contains(byName["claim"].Output, "tree-only") {
		t.Errorf("claim output missing coverage:\n%s", byName["claim"].Output)
	}
}

// 4. Determinism: two full runs (fresh scratch dirs, fresh ledgers) render
// byte-identical HTML. This is what lets CI regenerate and diff.
func TestRenderDeterministic(t *testing.T) {
	bin := buildJiv(t)
	root := repoRoot(t)
	opts := func(work string) GenerateOpts {
		return GenerateOpts{
			ContractPath: filepath.Join(root, "contracts", "cli", "commands.yaml"),
			JivBin:       bin,
			RepoRoot:     root,
			Work:         filepath.Join(work, "jiv-cliref"),
		}
	}
	one, err := Generate(opts(t.TempDir()))
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	two, err := Generate(opts(t.TempDir()))
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if string(one) != string(two) {
		// Show the first diverging line — normalization missed a volatile value.
		a, b := strings.Split(string(one), "\n"), strings.Split(string(two), "\n")
		for i := 0; i < len(a) && i < len(b); i++ {
			if a[i] != b[i] {
				t.Fatalf("renders differ at line %d:\n  run1: %s\n  run2: %s", i+1, a[i], b[i])
			}
		}
		t.Fatalf("renders differ in length: %d vs %d", len(one), len(two))
	}
	// Volatile values must not survive normalization.
	for _, re := range []*regexp.Regexp{
		regexp.MustCompile(`sha256:[0-9a-f]{64}`),
		regexp.MustCompile(`\b[0-9a-f]{40}\b`),
		regexp.MustCompile(`20\d\d-\d\d-\d\dT\d\d:\d\d:\d\d`),
	} {
		if re.MatchString(string(one)) {
			t.Errorf("rendered page still contains a volatile value matching %s", re)
		}
	}
}

// 5. The rendered page keeps the site chrome and renders every contract row.
func TestRenderedPageStructure(t *testing.T) {
	bin := buildJiv(t)
	root := repoRoot(t)
	page, err := Generate(GenerateOpts{
		ContractPath: filepath.Join(root, "contracts", "cli", "commands.yaml"),
		JivBin:       bin,
		RepoRoot:     root,
		Work:         filepath.Join(t.TempDir(), "jiv-cliref"),
	})
	if err != nil {
		t.Fatal(err)
	}
	html := string(page)
	for _, want := range []string{
		"assets/site.css",             // site stylesheet
		"index.html",                  // quickstart-first nav entry
		"contracts/cli/commands.yaml", // provenance banner
		"never hand-edit",             // staleness instruction
		"WS5.2",                       // pointer to the fuller golden corpus
		"Exit codes",                  // contract exit_codes section
		"Global flags",                // contract global_flags section
		`id="intend"`,                 // one section per command
		`id="adopt"`,
		`id="claim"`,
		`id="verify"`,
		`id="compare"`,
		`id="admit"`,
		`id="revoke"`,
		`id="why"`,
		`id="init"`,
		`id="admin"`,
		"E_NOT_IMPLEMENTED",               // honest stub output
		"admitted under policy default@0", // FR-508-clean admit text
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
	if got := strings.Count(html, "<h2 id=\""); got != 13 {
		t.Errorf("page has %d h2 sections, want 13 (how-run + global flags + exit codes + 10 commands)", got)
	}
	// Every flag row renders.
	c, err := ParseContract(filepath.Join(root, "contracts", "cli", "commands.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range c.Commands {
		if cmd.Name == "intend" {
			for _, f := range cmd.Flags {
				if !strings.Contains(html, htmlEscape(f.Help)) {
					t.Errorf("intend flag help %q not rendered", f.Help)
				}
			}
		}
	}
}

// 6. The generator reads contracts/ but never writes it.
func TestGeneratorLeavesContractsFrozen(t *testing.T) {
	root := repoRoot(t)
	before := hashTree(t, filepath.Join(root, "contracts"))
	bin := buildJiv(t)
	if _, err := Generate(GenerateOpts{
		ContractPath: filepath.Join(root, "contracts", "cli", "commands.yaml"),
		JivBin:       bin,
		RepoRoot:     root,
		Work:         filepath.Join(t.TempDir(), "jiv-cliref"),
	}); err != nil {
		t.Fatal(err)
	}
	after := hashTree(t, filepath.Join(root, "contracts"))
	if before != after {
		t.Error("contracts/ changed during generation — the generator must treat it as read-only")
	}
}
