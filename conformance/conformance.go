// Package conformance is the runner for the golden fixtures (T-05, SC-06,
// Article IX). It knows nothing about the implementation: a Checker is
// handed each fixture and reports what happened; the runner compares that
// to what the fixture expects and reports per-invariant results.
package conformance

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"testing"

	"jiv.dev/jiv/fixtures"
)

// Fixture is one golden test vector (see DECISIONS.md D-09).
//
// Fixture classes. Ledger-envelope fixtures (class "") are judged against
// the graph; verb-level fixtures (TypeVerb) carry a verb input and a caller
// and are judged through the action registry.
const TypeVerb = "verb"

type Fixture struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Type        string            `json:"type,omitempty"`
	Invariants  []string          `json:"invariants"`
	Expect      Expect            `json:"expect"`
	Keys        map[string]string `json:"keys"`
	Now         string            `json:"now"`
	DurableTree *Digest           `json:"durable_tree,omitempty"`
	Ledger      []json.RawMessage `json:"ledger"`
	Input       json.RawMessage   `json:"input,omitempty"`
	// Invocation is the verb-fixture field (TypeVerb): caller identity plus
	// verb input, judged in-process — never a ledger envelope.
	Invocation json.RawMessage `json:"invocation,omitempty"`
	// FileSet is the verb-fixture field for real-tree scaffolding: a file
	// set the checker materializes into the scaffold's HEAD tree before
	// invoking the verb, so compare's live diff runs against the exact
	// bytes whose git tree digest the generator baked into the fixture
	// (AC-7). Empty for every envelope fixture.
	FileSet map[string]string `json:"file_set,omitempty"`

	// Requirements maps the fixture to the requirement ids it enforces
	// (requirements.yaml); the expected-failure honoring consults them.
	Requirements []string `json:"requirements,omitempty"`
}

// Digest is a {kind, value} pair (Article VIII).
type Digest struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Expect is what a conforming implementation must do with the input.
type Expect struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Status string `json:"status,omitempty"`

	// Verb-level assertions (TypeVerb), enforced by the verb checker.
	Record   string         `json:"record,omitempty"`
	Redacted []string       `json:"redacted,omitempty"`
	Contains []string       `json:"contains,omitempty"`
	ChainMin int            `json:"chain_min,omitempty"`
	Fields   map[string]any `json:"fields,omitempty"`
	Audit    bool           `json:"audit,omitempty"`
}

// Result is what the checker did with the input.
type Result struct {
	// Code is the named error the input was rejected with, or "" if accepted.
	Code string
	// Status is the displayed status of the accepted node, if the fixture asks for one.
	Status string
	// Err carries detail for the report; it does not affect pass or fail.
	Err error
}

// Checker is implemented by the system under test.
type Checker interface {
	// Run loads every envelope in f.Ledger in order (each must be accepted,
	// and a rejection there is reported as Code "E_LEDGER_SETUP"), then
	// appends f.Input and reports the outcome.
	Run(f *Fixture) Result
}

// Load reads every embedded fixture from the corpus and its nonstatement/
// subdirectory (deliberately non-statement payloads), sorted by name.
func Load() ([]*Fixture, error) {
	dirs := []string{"conformance", "conformance/nonstatement"}
	var out []*Fixture
	for _, dir := range dirs {
		entries, err := fs.ReadDir(fixtures.FS, dir)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			b, err := fs.ReadFile(fixtures.FS, dir+"/"+e.Name())
			if err != nil {
				return nil, err
			}
			var f Fixture
			if err := json.Unmarshal(b, &f); err != nil {
				return nil, fmt.Errorf("%s: %w", e.Name(), err)
			}
			out = append(out, &f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Outcome is the verdict for one fixture.
type Outcome struct {
	Fixture *Fixture
	Result  Result
	Pass    bool
	Reason  string
}

// Judge compares a result to a fixture's expectation.
func Judge(f *Fixture, r Result) Outcome {
	o := Outcome{Fixture: f, Result: r}
	switch {
	case f.Expect.OK && r.Code != "":
		o.Reason = fmt.Sprintf("expected accept, got %s (%v)", r.Code, r.Err)
	case f.Expect.OK && f.Expect.Status != "" && r.Status != f.Expect.Status:
		o.Reason = fmt.Sprintf("expected status %q, got %q", f.Expect.Status, r.Status)
	case !f.Expect.OK && r.Code == "":
		o.Reason = fmt.Sprintf("expected %s, got accept", f.Expect.Error)
	case !f.Expect.OK && r.Code != f.Expect.Error:
		o.Reason = fmt.Sprintf("expected %s, got %s (%v)", f.Expect.Error, r.Code, r.Err)
	default:
		o.Pass = true
	}
	return o
}

// Report runs every fixture through c and returns the outcomes.
func Report(c Checker) ([]Outcome, error) {
	fx, err := Load()
	if err != nil {
		return nil, err
	}
	var out []Outcome
	for _, f := range fx {
		out = append(out, Judge(f, c.Run(f)))
	}
	return out, nil
}

// ByInvariant groups outcomes by the invariants they cover: passes and fails per G-n.
func ByInvariant(outs []Outcome) map[string][2]int {
	m := map[string][2]int{}
	for _, o := range outs {
		for _, inv := range o.Fixture.Invariants {
			v := m[inv]
			if o.Pass {
				v[0]++
			} else {
				v[1]++
			}
			m[inv] = v
		}
	}
	return m
}

// RunAll runs every fixture as a subtest of t and fails on any mismatch.
func RunAll(t *testing.T, c Checker) {
	t.Helper()
	fx, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// A checker may declare the fixture classes it judges; anything else is
	// skipped, visibly — skipped is not passed.
	if h, ok := c.(interface{ Handles(*Fixture) bool }); ok {
		var filtered []*Fixture
		for _, f := range fx {
			if h.Handles(f) {
				filtered = append(filtered, f)
			}
		}
		if skipped := len(fx) - len(filtered); skipped > 0 {
			t.Logf("skipped %d fixtures outside this checker's class", skipped)
		}
		fx = filtered
	}
	// Expected failures (suite spec, Decision 2): a failure under a
	// requirement whose row declares an expected_failure is a true positive
	// of the locked-default reading — logged with its reason and task, never
	// a test failure. The honoring is loaded once; when the file cannot be
	// located it vanishes loudly (failures resurface), never silently.
	reqs := locateRequirements(t)
	for _, f := range fx {
		f := f
		t.Run(f.Name, func(t *testing.T) {
			o := Judge(f, c.Run(f))
			if re, is := reclassify(reqs, o); is {
				t.Logf("%s: %s\n  %s", f.Name, re.Reason, f.Description)
				return
			}
			if !o.Pass {
				t.Errorf("%s: %s\n  %s", f.Name, o.Reason, f.Description)
			}
		})
	}
	outs := make([]Outcome, 0, len(fx))
	for _, f := range fx {
		outs = append(outs, Judge(f, c.Run(f)))
	}
	inv := ByInvariant(outs)
	keys := make([]string, 0, len(inv))
	for k := range inv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("%s: %d pass, %d fail", k, inv[k][0], inv[k][1])
	}
}

// Stub is the empty implementation the runner is validated against (T-05):
// it accepts nothing and knows nothing, so every fixture must fail.
type Stub struct{}

// Run reports a sentinel verdict no fixture may ever expect, so every
// fixture fails against the stub — including the E_NOT_IMPLEMENTED stub
// contracts of unimplemented surfaces, which a no-op echo would otherwise
// satisfy trivially.
func (Stub) Run(*Fixture) Result {
	return Result{Code: "E_STUB", Err: fmt.Errorf("stub checker")}
}
