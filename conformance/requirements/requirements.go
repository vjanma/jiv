// Package requirements loads and validates requirements.yaml — the curated
// extraction of the spec's normative text. It is shared by the audit tool
// (cmd/jivaudit), which enforces extraction completeness, and the conformance
// driver (conformance/driver), which reads it for coverage reporting.
package requirements

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// ExpectedFailure records why a requirement's conformant fixtures are
// expected to fail against the current binary, naming the implementing task.
// A failing fixture under such a requirement is a true positive of the
// locked-default reading, not a suite bug.
type ExpectedFailure struct {
	Reason string `yaml:"reason" json:"reason"`
	Task   string `yaml:"task" json:"task"`
}

// Requirement is one extracted normative unit.
type Requirement struct {
	ID              string           `yaml:"id" json:"id"`
	Family          string           `yaml:"family" json:"family"`
	Chapter         string           `yaml:"chapter" json:"chapter"`
	Locator         string           `yaml:"locator" json:"locator"`
	Quote           string           `yaml:"quote" json:"quote"`
	Keyword         string           `yaml:"keyword" json:"keyword"`
	Class           string           `yaml:"class" json:"class"`
	Kind            string           `yaml:"kind" json:"kind"`
	DefaultNote     string           `yaml:"default_note,omitempty" json:"default_note,omitempty"`
	ExpectedFailure *ExpectedFailure `yaml:"expected_failure,omitempty" json:"expected_failure,omitempty"`
	Fixtures        []string         `yaml:"fixtures" json:"fixtures"`
}

// Waiver excuses one keyword-bearing spec unit from being a requirement.
type Waiver struct {
	Snippet string `yaml:"snippet" json:"snippet"`
	Reason  string `yaml:"reason" json:"reason"`
}

// File is the parsed requirements.yaml document.
type File struct {
	Requirements []Requirement `yaml:"requirements" json:"requirements"`
	Waivers      []Waiver      `yaml:"waivers" json:"waivers"`
}

// Violation is one schema or audit problem, kind-classified.
type Violation struct {
	Kind   string
	ID     string
	Detail string
}

func (v Violation) String() string {
	if v.ID != "" {
		return fmt.Sprintf("%s [%s]: %s", v.Kind, v.ID, v.Detail)
	}
	return fmt.Sprintf("%s: %s", v.Kind, v.Detail)
}

var (
	familyEnum = map[string]bool{
		"functional": true, "nfr": true, "success": true, "invariant": true,
		"constitution": true, "policy-kind": true, "verb-contract": true,
		"edge-case": true, "threat": true, "clarification": true,
	}
	// Normative chapters may carry requirements; anything else (tasks,
	// sources, ...) is informative and must yield zero entries.
	chapterEnum = map[string]bool{
		"constitution": true, "scope": true, "stories": true,
		"requirements": true, "nfr": true, "success": true, "design": true,
		"datamodel": true, "policy": true, "contracts": true,
		"security": true, "clarify": true,
	}
	keywordEnum = map[string]bool{
		"shall": true, "must": true, "should": true, "may": true,
		"required": true, "imperative": true,
	}
	classEnum = map[string]bool{"must": true, "should": true, "may": true}
	kindEnum  = map[string]bool{
		"fixture": true, "process": true, "metric": true,
		"deferred-surface": true,
	}
	// idFamily maps an id prefix to the only family and chapter it may carry.
	idFamily = map[string]struct {
		family  string
		chapter string
	}{
		"FR-":  {"functional", "requirements"},
		"NFR-": {"nfr", "nfr"},
		"SC-":  {"success", "success"},
		"G-":   {"invariant", "design"},
		"ART-": {"constitution", "constitution"},
		"PK-":  {"policy-kind", "policy"},
		"VC-":  {"verb-contract", "contracts"},
		"EC-":  {"edge-case", "success"},
		"TH-":  {"threat", "security"},
		"C-":   {"clarification", "clarify"},
	}
)

// Parse decodes and validates requirements.yaml bytes.
func Parse(data []byte) (*File, []Violation) {
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, []Violation{{Kind: "yaml", Detail: err.Error()}}
	}
	return &f, f.Validate()
}

// Load reads and validates a requirements.yaml file.
func Load(path string) (*File, []Violation) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []Violation{{Kind: "io", Detail: err.Error()}}
	}
	return Parse(data)
}

// ByID returns the requirement with the given id.
func (f *File) ByID(id string) (Requirement, bool) {
	for _, r := range f.Requirements {
		if r.ID == id {
			return r, true
		}
	}
	return Requirement{}, false
}

// Validate enforces the schema: enums, id-family consistency, and the
// informative-chapter rule.
func (f *File) Validate() []Violation {
	var vs []Violation
	seen := map[string]bool{}
	for _, r := range f.Requirements {
		switch {
		case !familyEnum[r.Family]:
			vs = append(vs, Violation{"family-enum", r.ID, "family " + r.Family})
		case !chapterEnum[r.Chapter]:
			vs = append(vs, Violation{"informative-chapter", r.ID, "chapter " + r.Chapter + " is informative and must yield zero entries"})
		case !keywordEnum[r.Keyword]:
			vs = append(vs, Violation{"keyword-enum", r.ID, "keyword " + r.Keyword})
		case !classEnum[r.Class]:
			vs = append(vs, Violation{"class-enum", r.ID, "class " + r.Class})
		case !kindEnum[r.Kind]:
			vs = append(vs, Violation{"kind-enum", r.ID, "kind " + r.Kind})
		}
		if want, ok := idFamily[prefix(r.ID)]; ok && (r.Family != want.family || r.Chapter != want.chapter) {
			vs = append(vs, Violation{"id-family", r.ID,
				fmt.Sprintf("id prefix %s wants family %s chapter %s, got %s/%s",
					prefix(r.ID), want.family, want.chapter, r.Family, r.Chapter)})
		}
		if seen[r.ID] {
			vs = append(vs, Violation{"duplicate-id", r.ID, "duplicate requirement id"})
		}
		seen[r.ID] = true
		if r.Quote == "" {
			vs = append(vs, Violation{"empty-field", r.ID, "quote is empty"})
		}
	}
	return vs
}

// prefix returns the id family prefix: everything up to and including the
// first "-" (FR-504 → "FR-", G-7 → "G-").
func prefix(id string) string {
	for i := 0; i < len(id); i++ {
		if id[i] == '-' {
			return id[:i+1]
		}
	}
	return id
}
