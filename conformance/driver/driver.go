// Package driver executes D-09 conformance fixtures against an arbitrary jiv
// binary and reports requirement coverage. It is the binary-driven half of
// the conformance suite: the runner owns scaffolding and judgment, the binary
// owns behavior, and the only coupling to jiv is the CLI contract (exit
// codes, stdout JSON) plus the admin seed surface.
//
// Scope: fixtures whose inputs translate to a verb flow are driven — the
// genesis intents, and since the admin seed surface, ledger-prefixed intent
// flows that expect acceptance. Everything else is reported as excluded with
// a named reason (verb translation, rejection verdicts the CLI channel
// cannot express), never silently dropped.
package driver

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"jiv.dev/jiv/conformance/requirements"
)

// Verdict is the judged outcome of one fixture against one binary.
type Verdict string

const (
	VerdictPass            Verdict = "pass"
	VerdictFail            Verdict = "fail"
	VerdictExpectedFailure Verdict = "expected_failure"
	VerdictExcluded        Verdict = "excluded"
)

// Options configures one conformance run.
type Options struct {
	Bin              string
	FixturesDir      string
	RequirementsPath string
	// Only restricts the run to fixtures mapped to these requirement ids.
	Only []string
}

// Expect is the fixture's expected verdict.
type Expect struct {
	OK     bool   `json:"ok"`
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// TreeRef names a durable-tree digest.
type TreeRef struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Fixture is the D-09 shape extended with the requirements[] mapping.
type Fixture struct {
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	Requirements []string          `json:"requirements"`
	Invariants   []string          `json:"invariants"`
	Type         string            `json:"type,omitempty"`
	Expect       Expect            `json:"expect"`
	Keys         map[string]string `json:"keys"`
	Now          string            `json:"now"`
	DurableTree  *TreeRef          `json:"durable_tree,omitempty"`
	Ledger       []json.RawMessage `json:"ledger"`
	Input        json.RawMessage   `json:"input"`
}

// LoadFixtures reads every *.json fixture under dir, recursively (the
// nonstatement/ subdirectory holds the deliberately non-statement payloads
// the frozen contract tests' flat walk skips), sorted by path.
func LoadFixtures(dir string) ([]*Fixture, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".json") {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var out []*Fixture
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		f := &Fixture{}
		if err := json.Unmarshal(b, f); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, f)
	}
	return out, nil
}

// LoadRequirements loads and validates the requirements file.
func LoadRequirements(path string) (*requirements.File, []requirements.Violation) {
	return requirements.Load(path)
}

// FlowResult is what the binary did for one fixture.
type FlowResult struct {
	ExitCode int
	Stdout   []byte
}

// ---- judgment ----

func stdoutCode(flow FlowResult) string {
	var out map[string]any
	if err := json.Unmarshal(flow.Stdout, &out); err != nil {
		return ""
	}
	code, _ := out["code"].(string)
	return code
}

func stdoutStatus(flow FlowResult) string {
	var out map[string]any
	if err := json.Unmarshal(flow.Stdout, &out); err != nil {
		return ""
	}
	s, _ := out["status"].(string)
	return s
}

// judge compares a flow result against the fixture's expected verdict.
func judge(f *Fixture, flow FlowResult) (Verdict, string) {
	if f.Expect.OK {
		if flow.ExitCode != 0 {
			return VerdictFail, fmt.Sprintf("expected acceptance, got exit %d: %s", flow.ExitCode, trunc(string(flow.Stdout), 120))
		}
		if !json.Valid(flow.Stdout) {
			return VerdictFail, "expected acceptance but stdout is not JSON: " + trunc(string(flow.Stdout), 80)
		}
		if f.Expect.Status != "" && !strings.Contains(stdoutStatus(flow), f.Expect.Status) {
			return VerdictFail, fmt.Sprintf("expected status %q, got %q", f.Expect.Status, stdoutStatus(flow))
		}
		return VerdictPass, "accepted"
	}
	if flow.ExitCode == 0 {
		return VerdictFail, fmt.Sprintf("expected %s, binary accepted", f.Expect.Error)
	}
	if code := stdoutCode(flow); code != f.Expect.Error {
		return VerdictFail, fmt.Sprintf("expected error %s, got %s (exit %d)", f.Expect.Error, code, flow.ExitCode)
	}
	return VerdictPass, "rejected with the expected code"
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ---- genesis translation ----

const intentPredicateType = "https://jiv.dev/intent/v0"

// knownIntentFields are the intent-v0 predicate fields; anything else is
// unknown and the CLI must reject it with E_SCHEMA (Article VII).
var knownIntentFields = map[string]bool{
	"goal": true, "footprint": true, "external": true, "parent": true,
	"constraints": true, "principal": true, "created": true, "prev": true,
}

// inputPredicateType decodes an input envelope and returns its predicateType.
func inputPredicateType(input json.RawMessage) (string, error) {
	var env struct {
		Payload string `json:"payload"`
	}
	if err := json.Unmarshal(input, &env); err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return "", err
	}
	var stmt struct {
		PredicateType string `json:"predicateType"`
	}
	if err := json.Unmarshal(raw, &stmt); err != nil {
		return "", err
	}
	return stmt.PredicateType, nil
}

func decodePredicate(f *Fixture) (map[string]any, error) {
	var env struct {
		Payload string `json:"payload"`
	}
	if err := json.Unmarshal(f.Input, &env); err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return nil, err
	}
	var stmt struct {
		PredicateType string          `json:"predicateType"`
		Predicate     json.RawMessage `json:"predicate"`
	}
	if err := json.Unmarshal(raw, &stmt); err != nil {
		return nil, err
	}
	var pred map[string]any
	if err := json.Unmarshal(stmt.Predicate, &pred); err != nil {
		return nil, err
	}
	return pred, nil
}

// hasUnknownField reports whether the predicate carries a field outside the
// intent-v0 closed set — the one rejection the CLI provably reproduces with
// the graph's own code (E_SCHEMA, DisallowUnknownFields).
func hasUnknownField(pred map[string]any) bool {
	for k := range pred {
		if !knownIntentFields[k] {
			return true
		}
	}
	return false
}

// classify decides whether the runner can drive the fixture, and the
// reason it cannot when not. Seeded fixtures (a ledger prefix) are drivable
// when the input is a genesis-translatable intent and the run expects
// acceptance: the admin seed surface reaches the preconditions and the verb
// flow re-derives prev from the seeded head. Rejection-path and non-intent
// inputs still wait for the chapter PRs' verb translation.
func classify(f *Fixture, reqs *requirements.File) (bool, string) {
	seeded := len(f.Ledger) > 0
	// "verb" = conformance.TypeVerb; the runner keeps its own fixture mirror
	// and does not import the conformance package.
	if f.Type == "verb" {
		return false, "verb-level fixtures are judged in-process (conformance.RunAll through the verb checker); the binary runner's verb translation lands with the chapter PRs"
	}
	kind, err := inputPredicateType(f.Input)
	if err != nil {
		return false, "unreadable input envelope: " + err.Error()
	}
	if kind != intentPredicateType {
		if seeded {
			return false, "no verb translation for " + kind + " nodes; the seed surface reaches the preconditions, verb translation lands with the chapter PRs"
		}
		return false, "no verb translation for " + kind + " nodes in the skeleton"
	}
	pred, err := decodePredicate(f)
	if err != nil {
		return false, "unreadable predicate: " + err.Error()
	}
	if p, _ := pred["principal"].(string); p == "" {
		return false, "predicate carries no principal for the runner to select"
	}
	if v, ok := pred["prev"]; ok && v != nil && !seeded {
		return false, "non-null prev without a ledger prefix cannot establish chain state through the CLI"
	}
	if v, ok := pred["parent"]; ok && v != nil && !seeded {
		return false, "parent intent requires a ledger prefix to seed"
	}
	if !f.Expect.OK {
		if seeded {
			return false, "seeded rejection fixtures wait for the chapter PRs' verb translation"
		}
		cliExpressible := hasUnknownField(pred) && f.Expect.Error == "E_SCHEMA"
		declaredExpected := false
		for _, id := range f.Requirements {
			if entry, ok := reqs.ByID(id); ok && entry.ExpectedFailure != nil {
				declaredExpected = true
				break
			}
		}
		if !cliExpressible && !declaredExpected {
			return false, fmt.Sprintf("rejection expects %s, a graph-layer verdict the skeleton's genesis translation cannot express through the CLI channel (chapter PRs re-express it)", f.Expect.Error)
		}
	}
	return true, ""
}

// translateIntent converts an intent fixture — genesis or over a seeded
// prefix — into the intend verb flow: the verb, the stdin JSON (runner-owned
// fields stripped, unknown fields kept so the verb can reject them), and the
// principal.
func translateIntent(f *Fixture) (string, []byte, string, error) {
	pred, err := decodePredicate(f)
	if err != nil {
		return "", nil, "", fmt.Errorf("fixture %s: %w", f.Name, err)
	}
	kind, err := inputPredicateType(f.Input)
	if err != nil {
		return "", nil, "", fmt.Errorf("fixture %s: %w", f.Name, err)
	}
	if kind != intentPredicateType {
		return "", nil, "", fmt.Errorf("fixture %s: predicate %s has no verb translation in the skeleton", f.Name, kind)
	}
	principal, _ := pred["principal"].(string)
	if principal == "" {
		return "", nil, "", fmt.Errorf("fixture %s: predicate carries no principal for the runner to select", f.Name)
	}
	// Runner-owned fields: the binary derives them from the clock, the
	// ledger head, and its config — a conforming input does not carry them.
	delete(pred, "principal")
	delete(pred, "created")
	delete(pred, "prev")
	stdin, err := json.Marshal(pred)
	if err != nil {
		return "", nil, "", err
	}
	return "intend", stdin, principal, nil
}

// seedLedger appends the fixture's ledger prefix through the binary's admin
// surface. Every seed must be accepted (D-09); the first rejection is the
// E_LEDGER_SETUP setup failure — the binary could not be brought to the
// fixture's precondition — returned as the reason for a fail verdict, with
// ok=false.
func seedLedger(ws, bin string, ledger []json.RawMessage, env []string) (reason string, ok bool) {
	for i, seed := range ledger {
		out, code, err := runIn(ws, bin, []string{"admin", "append-envelope"}, []byte(seed), env)
		if err != nil {
			return fmt.Sprintf("seed %d could not run: %v", i, err), false
		}
		if code != 0 {
			return fmt.Sprintf("E_LEDGER_SETUP: seed %d rejected (exit %d): %s", i, code, trunc(string(out), 120)), false
		}
	}
	return "", true
}

// ---- scaffolding ----

// slug mirrors the keystore's identity-to-filename mapping (sign.slug).
var slugRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// deriveFixtureKey derives the deterministic Ed25519 half for an identity —
// the same derivation the fixture generator uses — and reports whether the
// declared public half matches.
func deriveFixtureKey(identity, declaredPublic string) (privB64, pubB64 string, publicMatches bool, err error) {
	sum := sha256.Sum256([]byte("jiv-fixture-key:" + identity))
	priv := ed25519.NewKeyFromSeed(sum[:])
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return "", "", false, fmt.Errorf("derived key for %s is not an Ed25519 public key", identity)
	}
	pubB64 = base64.StdEncoding.EncodeToString(pub)
	return base64.StdEncoding.EncodeToString(priv), pubB64, pubB64 == declaredPublic, nil
}

// scaffold prepares one temp workspace: git base, jiv init, key install.
// Policy bootstrap lands with the chapter PRs that exercise policy tiers.
func scaffold(bin, principal string, keys map[string]string) (string, error) {
	ws, err := os.MkdirTemp("", "jivconf-")
	if err != nil {
		return "", err
	}
	gitCmd := exec.Command("git", "init", "-q")
	gitCmd.Dir = ws
	if out, err := gitCmd.Output(); err != nil {
		os.RemoveAll(ws)
		return "", fmt.Errorf("git init: %w: %s", err, out)
	}
	initEnv := append(os.Environ(), "JIV_PRINCIPAL="+principal)
	// init must succeed: a binary that cannot bootstrap a workspace is a
	// harness error, not a fixture verdict. The workspace is always
	// conformance-marked: the runner is the conformance tool, and the
	// refusal outside marked repos is proven at the admin layer (AC-6).
	if out, code, err := runIn(ws, bin, []string{"init", "--principal", principal, "--conformance"}, nil, initEnv); err != nil || code != 0 {
		os.RemoveAll(ws)
		return "", fmt.Errorf("jiv init: exit %d: %v: %s", code, err, out)
	}
	keysDir := filepath.Join(ws, ".jiv", "keys")
	if err := os.MkdirAll(keysDir, 0o700); err != nil {
		os.RemoveAll(ws)
		return "", err
	}
	identities := make([]string, 0, len(keys))
	for id := range keys {
		identities = append(identities, id)
	}
	sort.Strings(identities)
	for _, identity := range identities {
		privB64, pubB64, publicMatches, err := deriveFixtureKey(identity, keys[identity])
		if err != nil {
			os.RemoveAll(ws)
			return "", err
		}
		// Install the private half only when the declared public half
		// matches the derivation; otherwise the file is a public-only
		// trust anchor and the binary must refuse to sign as it.
		kf := map[string]string{
			"identity":  identity,
			"issuer":    "local-dev",
			"algorithm": "ed25519",
			"public":    pubB64,
		}
		if publicMatches {
			kf["private"] = privB64
		}
		b, err := json.Marshal(kf)
		if err != nil {
			os.RemoveAll(ws)
			return "", err
		}
		slug := slugRe.ReplaceAllString(identity, "_")
		if err := os.WriteFile(filepath.Join(keysDir, slug+".json"), b, 0o600); err != nil {
			os.RemoveAll(ws)
			return "", err
		}
	}
	return ws, nil
}

// runIn runs bin with args in dir, optional stdin, and env. A non-zero exit
// is a verdict-carrying result (the decision channel is exit codes), so it
// is returned in exitCode, not as an error; only failures to execute at all
// come back as errors.
func runIn(dir, bin string, args []string, stdin []byte, env []string) (stdout []byte, exitCode int, err error) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return out, exitErr.ExitCode(), nil
		}
		return out, -1, err
	}
	return out, 0, nil
}

// ---- report ----

// Summary counts each fixture once, regardless of how many requirements it
// maps to.
type Summary struct {
	Pass            int `json:"pass"`
	Fail            int `json:"fail"`
	ExpectedFailure int `json:"expected_failure"`
	Excluded        int `json:"excluded"`
}

// FixtureRow is one fixture's verdict inside a requirement row.
type FixtureRow struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	// Invariants are the G-n ids the fixture exercises, as declared in the
	// fixture file — the matrix's per-fixture invariant column.
	Invariants []string `json:"invariants,omitempty"`
	Verdict    Verdict  `json:"verdict"`
	Reason     string   `json:"reason,omitempty"`
}

// InvariantRow is the per-invariant verdict aggregation (WS10.3): every
// fixture that declares the invariant contributes its verdict, each fixture
// counted once regardless of how many requirements it maps to.
type InvariantRow struct {
	ID              string `json:"id"`
	Pass            int    `json:"pass"`
	Fail            int    `json:"fail"`
	ExpectedFailure int    `json:"expected_failure"`
	Excluded        int    `json:"excluded"`
}

// ByInvariant aggregates verdicts per fixture-declared invariant (G-1..G-8),
// sorted by id — the same per-invariant reporting the in-process runner
// logs, retained in the binary-driven report (SC-06, WS10.3). A fixture with
// no verdict (filtered out by -only) contributes nothing; an excluded
// fixture shows in the excluded count, visible and never silently dropped.
func ByInvariant(fixtures []*Fixture, verdicts map[string]Verdict) []InvariantRow {
	type counter struct {
		row InvariantRow
	}
	m := map[string]*counter{}
	ids := []string{}
	for _, f := range fixtures {
		v, ok := verdicts[f.Name]
		if !ok {
			continue // filtered out of the run: contributes nothing
		}
		for _, inv := range f.Invariants {
			c, ok := m[inv]
			if !ok {
				c = &counter{}
				m[inv] = c
				ids = append(ids, inv)
			}
			switch v {
			case VerdictPass:
				c.row.Pass++
			case VerdictFail:
				c.row.Fail++
			case VerdictExpectedFailure:
				c.row.ExpectedFailure++
			case VerdictExcluded:
				c.row.Excluded++
			}
		}
	}
	sort.Strings(ids)
	out := make([]InvariantRow, 0, len(ids))
	for _, id := range ids {
		row := m[id].row
		row.ID = id
		out = append(out, row)
	}
	return out
}

// RequirementRow groups the fixture verdicts under one requirement id.
type RequirementRow struct {
	ID       string       `json:"id"`
	Class    string       `json:"class"`
	Kind     string       `json:"kind"`
	Quote    string       `json:"quote,omitempty"`
	Fixtures []FixtureRow `json:"fixtures"`
}

// Report is the coverage report for one run.
type Report struct {
	Binary        string           `json:"binary"`
	BinaryVersion map[string]any   `json:"binary_version"`
	Summary       Summary          `json:"summary"`
	Invariants    []InvariantRow   `json:"invariants"`
	Requirements  []RequirementRow `json:"requirements"`
}

// ExitCode: 0 when nothing failed unexpectedly, 1 otherwise. Harness errors
// are returned as errors, not verdicts.
func (r *Report) ExitCode() int {
	if r.Summary.Fail > 0 {
		return 1
	}
	return 0
}

func probeVersion(bin string) map[string]any {
	out, err := exec.Command(bin, "version").Output()
	if err != nil {
		// A binary without a working version probe still runs; the report
		// simply carries no version.
		return nil
	}
	var v map[string]any
	if err := json.Unmarshal(out, &v); err != nil {
		return nil
	}
	return v
}

// Run executes the suite against the binary and returns the report.
func Run(opts Options) (*Report, error) {
	reqs, errs := LoadRequirements(opts.RequirementsPath)
	if len(errs) > 0 {
		return nil, fmt.Errorf("requirements.yaml invalid: %v", errs)
	}
	fixtures, err := LoadFixtures(opts.FixturesDir)
	if err != nil {
		return nil, err
	}
	if len(fixtures) == 0 {
		return nil, fmt.Errorf("no fixtures under %s", opts.FixturesDir)
	}

	only := map[string]bool{}
	for _, id := range opts.Only {
		only[id] = true
	}

	type result struct {
		verdict Verdict
		reason  string
	}
	results := map[string]result{}
	for _, f := range fixtures {
		// Mapping quality is a data gate, not a verdict: a fixture that
		// maps nothing or an unknown id is a suite bug (exit 2).
		if len(f.Requirements) == 0 {
			return nil, fmt.Errorf("fixture %s maps no requirement id", f.Name)
		}
		for _, id := range f.Requirements {
			if _, ok := reqs.ByID(id); !ok {
				return nil, fmt.Errorf("fixture %s maps unknown requirement id %s", f.Name, id)
			}
		}
		if len(only) > 0 {
			selected := false
			for _, id := range f.Requirements {
				if only[id] {
					selected = true
				}
			}
			if !selected {
				continue
			}
		}
		if driven, why := classify(f, reqs); !driven {
			results[f.Name] = result{VerdictExcluded, why}
			continue
		}
		verb, stdin, principal, err := translateIntent(f)
		if err != nil {
			return nil, err
		}
		ws, err := scaffold(opts.Bin, principal, f.Keys)
		if err != nil {
			return nil, err
		}
		env := append(os.Environ(),
			"JIV_PRINCIPAL="+principal,
			"JIV_NOW="+f.Now,
		)
		// Seed the ledger prefix through the admin surface before the verb
		// flow runs; a rejected seed is the E_LEDGER_SETUP setup failure,
		// reported as a fail so the run does not stay green over it.
		if msg, ok := seedLedger(ws, opts.Bin, f.Ledger, env); !ok {
			os.RemoveAll(ws)
			results[f.Name] = result{VerdictFail, msg}
			continue
		}
		out, code, err := runIn(ws, opts.Bin, []string{verb, "-"}, stdin, env)
		if err != nil {
			os.RemoveAll(ws)
			return nil, fmt.Errorf("fixture %s: %w", f.Name, err)
		}
		os.RemoveAll(ws)
		verdict, reason := judge(f, FlowResult{ExitCode: code, Stdout: out})
		if verdict == VerdictFail {
			// A failure under a requirement whose entry declares an
			// expected_failure is a true positive of the locked-default
			// reading, not a suite bug.
			for _, id := range f.Requirements {
				if entry, ok := reqs.ByID(id); ok && entry.ExpectedFailure != nil {
					verdict = VerdictExpectedFailure
					reason = entry.ExpectedFailure.Reason + "; task: " + entry.ExpectedFailure.Task
					break
				}
			}
		}
		results[f.Name] = result{verdict, reason}
	}

	rep := &Report{
		Binary:        opts.Bin,
		BinaryVersion: probeVersion(opts.Bin),
		Requirements:  []RequirementRow{},
	}
	for _, entry := range reqs.Requirements {
		if len(only) > 0 && !only[entry.ID] {
			continue
		}
		rep.Requirements = append(rep.Requirements, RequirementRow{ID: entry.ID, Class: entry.Class, Kind: entry.Kind, Quote: entry.Quote, Fixtures: []FixtureRow{}})
	}
	for i := range rep.Requirements {
		row := &rep.Requirements[i]
		for _, f := range fixtures {
			matches := len(only) == 0
			if !matches {
				for _, id := range f.Requirements {
					if only[id] {
						matches = true
					}
				}
			}
			if !matches {
				continue
			}
			mapped := false
			for _, id := range f.Requirements {
				if id == row.ID {
					mapped = true
				}
			}
			if !mapped {
				continue
			}
			res, ok := results[f.Name]
			if !ok {
				continue
			}
			row.Fixtures = append(row.Fixtures, FixtureRow{Name: f.Name, Type: f.Type, Invariants: f.Invariants, Verdict: res.verdict, Reason: res.reason})
		}
	}
	for _, f := range fixtures {
		res, ok := results[f.Name]
		if !ok {
			continue
		}
		switch res.verdict {
		case VerdictPass:
			rep.Summary.Pass++
		case VerdictFail:
			rep.Summary.Fail++
		case VerdictExpectedFailure:
			rep.Summary.ExpectedFailure++
		case VerdictExcluded:
			rep.Summary.Excluded++
		}
	}
	verdicts := make(map[string]Verdict, len(results))
	for name, res := range results {
		verdicts[name] = res.verdict
	}
	rep.Invariants = ByInvariant(fixtures, verdicts)
	return rep, nil
}

// RenderHuman renders the report for people.
func RenderHuman(r *Report) string {
	var b strings.Builder
	version := "version probe failed"
	if r.BinaryVersion != nil {
		version = trunc(fmt.Sprint(r.BinaryVersion), 120)
	}
	fmt.Fprintf(&b, "jivconf: binary %s (%s)\n", r.Binary, version)
	fmt.Fprintf(&b, "summary: %d pass, %d fail, %d expected_failure, %d excluded\n",
		r.Summary.Pass, r.Summary.Fail, r.Summary.ExpectedFailure, r.Summary.Excluded)
	if len(r.Invariants) > 0 {
		b.WriteString("invariants:\n")
		for _, row := range r.Invariants {
			fmt.Fprintf(&b, "  %s: %d pass, %d fail, %d expected_failure, %d excluded\n",
				row.ID, row.Pass, row.Fail, row.ExpectedFailure, row.Excluded)
		}
	}
	for _, row := range r.Requirements {
		if len(row.Fixtures) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s (%s, %s)\n", row.ID, row.Class, row.Kind)
		for _, fx := range row.Fixtures {
			line := fmt.Sprintf("  [%s] %s", fx.Verdict, fx.Name)
			if fx.Type != "" {
				line += " (" + fx.Type + ")"
			}
			if fx.Reason != "" {
				line += " — " + fx.Reason
			}
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}
