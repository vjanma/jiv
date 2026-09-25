// Package action is the one action registry (T-14, Article VI, FR-801..803).
// Every verb is a typed function registered here; the CLI, and later the
// HTTP API and MCP server, are thin shells that pass JSON in and get JSON
// out. There are exactly eight verb names; registering any other panics.
package action

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"jiv.dev/jiv/internal/errs"
)

// verbNames is the closed set (Article X). init is a bootstrap command, not a verb.
var verbNames = []string{"intend", "adopt", "claim", "verify", "compare", "admit", "revoke", "why"}

// Names returns the eight verb names in canonical order.
func Names() []string { return append([]string(nil), verbNames...) }

// IsVerb reports whether name is one of the eight.
func IsVerb(name string) bool {
	for _, v := range verbNames {
		if v == name {
			return true
		}
	}
	return false
}

// Call carries per-invocation context. Env is opaque to this package; the
// verbs package stores the opened repository in it.
type Call struct {
	Ctx    context.Context
	Budget int // tokens; 0 means no budget
	Env    any
}

// Context returns the call's context, defaulting to Background.
func (c *Call) Context() context.Context {
	if c.Ctx == nil {
		return context.Background()
	}
	return c.Ctx
}

// Verb is a typed verb. In and Out are plain structs with JSON tags.
type Verb[In, Out any] struct {
	Name    string
	Summary string
	Example string
	Run     func(c *Call, in In) (Out, error)
}

type entry struct {
	name    string
	summary string
	example string
	inType  reflect.Type
	outType reflect.Type
	run     func(c *Call, in any) (any, error)
}

// Registry holds registered verbs.
type Registry struct {
	verbs map[string]*entry
}

// New creates an empty registry.
func New() *Registry { return &Registry{verbs: map[string]*entry{}} }

// Register adds a verb. It panics on a name outside the eight or a repeat.
func (r *Registry) Register(v any) {
	e := toEntry(v)
	if !IsVerb(e.name) {
		panic(fmt.Sprintf("action: %q is not one of the eight verbs (Article X); a constitution amendment is required", e.name))
	}
	if _, dup := r.verbs[e.name]; dup {
		panic("action: verb registered twice: " + e.name)
	}
	r.verbs[e.name] = e
}

// toEntry adapts a Verb[In, Out] through reflection so the registry can be
// generic over verb types without generic methods.
func toEntry(v any) *entry {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Struct || !strings.HasPrefix(rv.Type().Name(), "Verb[") {
		panic("action: Register expects a Verb[In, Out]")
	}
	run := rv.FieldByName("Run")
	if run.IsNil() {
		panic("action: verb has no Run")
	}
	inType := run.Type().In(1)
	return &entry{
		name:    rv.FieldByName("Name").String(),
		summary: rv.FieldByName("Summary").String(),
		example: rv.FieldByName("Example").String(),
		inType:  inType,
		outType: run.Type().Out(0),
		run: func(c *Call, in any) (any, error) {
			out := run.Call([]reflect.Value{reflect.ValueOf(c), reflect.ValueOf(in).Elem()})
			var err error
			if !out[1].IsNil() {
				err = out[1].Interface().(error)
			}
			return out[0].Interface(), err
		},
	}
}

// Describe returns name, summary and example for a registered verb.
func (r *Registry) Describe(name string) (summary, example string, ok bool) {
	e, ok := r.verbs[name]
	if !ok {
		return "", "", false
	}
	return e.summary, e.example, true
}

// Types returns a registered verb's input and output types so the other
// surfaces (OpenAPI, MCP) can mirror the JSON shapes mechanically instead
// of restating them (Article VI: defined once).
func (r *Registry) Types(name string) (in, out reflect.Type, ok bool) {
	e, ok := r.verbs[name]
	if !ok {
		return nil, nil, false
	}
	return e.inType, e.outType, true
}

// UnknownVerbError is the teaching error for a name outside the eight.
// Invoke and the MCP server surface share it so the wording lives in one
// place (FR-802).
func UnknownVerbError(name string) *errs.Error {
	return errs.New("E_UNKNOWN_VERB", "not a jiv verb", name,
		"jiv has exactly eight verbs: "+strings.Join(verbNames, ", ")+" (Article X)",
		"jiv why <path:line|commit|claim>")
}

// Registered lists registered verb names, sorted.
func (r *Registry) Registered() []string {
	var out []string
	for k := range r.verbs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Invoke runs a verb with a JSON input and returns JSON output. Inputs with
// unknown fields or malformed JSON are rejected with a teaching error
// (Article VII, FR-802); output is truncated to the call's budget with a
// steering message (FR-803).
func (r *Registry) Invoke(c *Call, name string, input []byte) ([]byte, error) {
	if !IsVerb(name) {
		return nil, UnknownVerbError(name)
	}
	e, ok := r.verbs[name]
	if !ok {
		return nil, errs.New("E_NOT_IMPLEMENTED", "verb is not implemented in this build", name,
			"the specification defines it (see docs/SPEC.html, Part IV); this build stops before that task",
			"see STATUS.md for the task that implements "+name)
	}
	if len(bytes.TrimSpace(input)) == 0 {
		input = []byte("{}")
	}
	in := reflect.New(e.inType).Interface()
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(in); err != nil {
		return nil, errs.New("E_SCHEMA", "input does not match the verb's fields", err.Error(),
			"inputs are closed field sets; a typo or an unknown field is rejected, never ignored (Article VII)",
			e.example)
	}
	if dec.More() {
		return nil, errs.New("E_SCHEMA", "trailing data after the JSON input", "", "one JSON object per invocation", e.example)
	}
	out, err := e.run(c, in)
	if err != nil {
		return nil, errs.Wrap(err, "E_INTERNAL", name+" failed", e.example)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, errs.Internal(err)
	}
	if c.Budget > 0 {
		b = Truncate(b, c.Budget, name)
	}
	return b, nil
}

// EstimateTokens approximates token count as bytes/4 (Article XI will
// replace this with a measured figure).
func EstimateTokens(b []byte) int { return (len(b) + 3) / 4 }

// Truncate shrinks a JSON object to fit budget tokens (FR-803). It first
// halves the largest arrays and long strings, then drops whole top-level
// fields largest first, never the headline fields, and appends a
// _steering object naming what was omitted and how to request it.
func Truncate(b []byte, budget int, verb string) []byte {
	if EstimateTokens(b) <= budget {
		return b
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		return b
	}
	omitted := map[string]any{}
	var dropped []string
	steering := func() map[string]any {
		om := map[string]any{}
		for k, v := range omitted {
			om[k] = v
		}
		switch {
		case len(dropped) > 3:
			om["fields"] = fmt.Sprintf("%d fields omitted: %s, …", len(dropped), strings.Join(dropped[:3], ", "))
		case len(dropped) > 0:
			om["fields"] = strings.Join(dropped, ", ") + " omitted"
		}
		return map[string]any{"omitted": om, "how": fmt.Sprintf("rerun jiv %s with a larger --budget, or request one field at a time", verb)}
	}
	fits := func() bool {
		doc["_steering"] = steering()
		cur, _ := json.Marshal(doc)
		delete(doc, "_steering")
		return EstimateTokens(cur) <= budget
	}
	for pass := 0; pass < 64 && !fits(); pass++ {
		if !shrinkOnce(doc, "", omitted) {
			break
		}
	}
	for pass := 0; pass < 64 && !fits(); pass++ {
		key, ok := dropLargest(doc, omitted)
		if !ok {
			break
		}
		if key != "" {
			dropped = append(dropped, key)
		}
	}
	doc["_steering"] = steering()
	out, _ := json.Marshal(doc)
	return out
}

// headline fields survive truncation so the answer keeps its shape.
var headline = map[string]bool{"record": true, "decision": true, "text": true, "state": true, "why": true, "target": true,
	"claim": true, "intent": true, "attempt": true, "admission": true, "audit": true, "policy": true, "code": true, "message": true}

// dropLargest removes the largest non-headline top-level field and returns
// its name; when only headline objects remain it reduces one to its id and
// returns "" with ok true; false when nothing is left to drop.
func dropLargest(doc map[string]any, omitted map[string]any) (string, bool) {
	bestKey, bestSize := "", 0
	for k, v := range doc {
		if k == "_steering" || headline[k] {
			continue
		}
		vb, _ := json.Marshal(v)
		// Ties break by key: map iteration order is randomized per run and
		// identical input must truncate identically (golden reproducibility).
		if len(vb) > bestSize || (len(vb) == bestSize && bestKey != "" && k < bestKey) {
			bestKey, bestSize = k, len(vb)
		}
	}
	if bestKey == "" {
		// Everything left is headline; shrink headline objects to their id if
		// they are objects. Pick the smallest first — every reduction destroys
		// one object, so free the cheapest bytes before sacrificing the
		// informative ones — with the key as the tie-break, because map
		// iteration order is randomized per run.
		bestKey, bestSize = "", -1
		for k, v := range doc {
			if k == "_steering" {
				continue
			}
			if _, ok := v.(map[string]any); !ok {
				continue
			}
			vb, _ := json.Marshal(v)
			if bestKey == "" || len(vb) < bestSize || (len(vb) == bestSize && k < bestKey) {
				bestKey, bestSize = k, len(vb)
			}
		}
		if bestKey == "" {
			return "", false
		}
		m := doc[bestKey].(map[string]any)
		id, has := m[bestKey]
		if !has {
			id = m["id"]
		}
		doc[bestKey] = map[string]any{"omitted": "object truncated", "id": id}
		omitted[bestKey] = "object reduced to its id"
		return "", true
	}
	delete(doc, bestKey)
	return bestKey, true
}

// shrinkOnce halves the largest array or long string in doc; returns false if nothing to shrink.
func shrinkOnce(doc map[string]any, prefix string, omitted map[string]any) bool {
	bestKey, bestSize := "", 0
	for k, v := range doc {
		if k == "_steering" {
			continue
		}
		size := 0
		switch x := v.(type) {
		case []any:
			if len(x) > 1 {
				vb, _ := json.Marshal(x)
				size = len(vb)
			}
		case string:
			if len(x) > 200 {
				size = len(x)
			}
		case map[string]any:
			if hasShrinkable(x) {
				vb, _ := json.Marshal(x)
				size = len(vb)
			}
		}
		if size > bestSize || (size == bestSize && bestKey != "" && k < bestKey) {
			bestKey, bestSize = k, size
		}
	}
	if bestKey == "" {
		return false
	}
	path := bestKey
	if prefix != "" {
		path = prefix + "." + bestKey
	}
	switch x := doc[bestKey].(type) {
	case []any:
		keep := len(x) / 2
		doc[bestKey] = x[:keep]
		omitted[path] = fmt.Sprintf("%d of %d items", len(x)-keep, countTotal(omitted, path, len(x)))
	case string:
		doc[bestKey] = x[:len(x)/2] + "…"
		omitted[path] = "string truncated"
	case map[string]any:
		return shrinkOnce(x, path, omitted)
	}
	return true
}

func hasShrinkable(m map[string]any) bool {
	for _, v := range m {
		switch x := v.(type) {
		case []any:
			if len(x) > 1 {
				return true
			}
		case string:
			if len(x) > 200 {
				return true
			}
		case map[string]any:
			if hasShrinkable(x) {
				return true
			}
		}
	}
	return false
}

// Annotate adds "<field>_empty_because" beside every empty array named in
// reasons, so every empty result says why it is empty (FR-802).
func Annotate(doc map[string]any, reasons map[string]string) map[string]any {
	for k, why := range reasons {
		v, ok := doc[k]
		if !ok {
			continue
		}
		rv := reflect.ValueOf(v)
		if (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Map) && rv.Len() == 0 {
			doc[k+"_empty_because"] = why
		}
	}
	return doc
}

func countTotal(omitted map[string]any, path string, current int) int {
	// Keep the original total across repeated halvings.
	if prev, ok := omitted[path].(string); ok {
		var a, b int
		if n, _ := fmt.Sscanf(prev, "%d of %d items", &a, &b); n == 2 {
			return b
		}
	}
	return current
}
