// Package schema embeds the frozen jiv v0 JSON Schemas and validates
// documents against them. Unknown fields are rejected by every schema
// (G-8, Article XII); this package is the only place that knowledge lives.
package schema

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	jivschemas "jiv.dev/jiv/schemas"
)

// Kind names map to schema files schemas/<kind>-v0.json.
var kinds = []string{"intent", "attempt", "event", "claim", "receipt", "admission", "revocation", "lease", "policy", "policy-node", "audit"}

// PredicateTypes maps node kinds to their in-toto predicateType.
var PredicateTypes = map[string]string{
	"intent":      "https://jiv.dev/intent/v0",
	"attempt":     "https://jiv.dev/attempt/v0",
	"event":       "https://jiv.dev/event/v0",
	"claim":       "https://jiv.dev/claim/v0",
	"receipt":     "https://jiv.dev/receipt/v0",
	"admission":   "https://jiv.dev/admission/v0",
	"revocation":  "https://jiv.dev/revocation/v0",
	"lease":       "https://jiv.dev/lease/v0",
	"policy-node": "https://jiv.dev/policy/v0",
	"audit":       "https://jiv.dev/audit/v0",
}

const base = "https://jiv.dev/schemas/"

var (
	once     sync.Once
	compiled map[string]*jsonschema.Schema
	compErr  error
)

func compileAll() {
	c := jsonschema.NewCompiler()
	c.UseLoader(loader{})
	compiled = map[string]*jsonschema.Schema{}
	for _, k := range kinds {
		s, err := c.Compile(base + k + "-v0.json")
		if err != nil {
			compErr = fmt.Errorf("schema %s: %w", k, err)
			return
		}
		compiled[k] = s
	}
}

type loader struct{}

func (loader) Load(url string) (any, error) {
	if !strings.HasPrefix(url, base) {
		return nil, fmt.Errorf("schema loader: refusing non-jiv url %q", url)
	}
	name := strings.TrimPrefix(url, base)
	b, err := fs.ReadFile(jivschemas.FS, name)
	if err != nil {
		return nil, err
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(b))
}

// Kinds returns every schema kind, sorted.
func Kinds() []string {
	out := append([]string(nil), kinds...)
	sort.Strings(out)
	return out
}

// Get returns the compiled schema for a kind.
func Get(kind string) (*jsonschema.Schema, error) {
	once.Do(compileAll)
	if compErr != nil {
		return nil, compErr
	}
	s, ok := compiled[kind]
	if !ok {
		return nil, fmt.Errorf("unknown schema kind %q", kind)
	}
	return s, nil
}

// Raw returns the schema file bytes for a kind.
func Raw(kind string) ([]byte, error) {
	return fs.ReadFile(jivschemas.FS, kind+"-v0.json")
}

// Files returns the embedded schema filesystem.
func Files() embed.FS { return jivschemas.FS }

// Validate checks doc (a decoded JSON value: map[string]any etc.) against the
// schema for kind. The returned error lists every violation.
func Validate(kind string, doc any) error {
	s, err := Get(kind)
	if err != nil {
		return err
	}
	// Round-trip through JSON so typed Go structs validate as plain JSON values.
	if _, ok := doc.(map[string]any); !ok {
		b, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		doc, err = jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			return err
		}
	}
	if err := s.Validate(doc); err != nil {
		return fmt.Errorf("%s-v0: %w", kind, err)
	}
	return nil
}

// ValidateBytes validates raw JSON bytes against the schema for kind.
func ValidateBytes(kind string, b []byte) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("%s-v0: malformed json: %w", kind, err)
	}
	return Validate(kind, doc)
}

// KindForPredicateType resolves a predicateType to a node kind.
func KindForPredicateType(pt string) (string, bool) {
	for k, v := range PredicateTypes {
		if v == pt {
			return k, true
		}
	}
	return "", false
}
