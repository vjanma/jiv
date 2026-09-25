// Package mcp serves the action registry as MCP tools (T-60, FR-804).
//
// The package is a projection, not a surface with its own semantics: one
// tool per registered verb, tool names and JSON behavior identical to the
// CLI (Article VI parity — defined once in the registry, exposed through
// every surface), input schemas mirrored from the verbs' In structs, and
// tool results carrying exactly the registry's JSON output. Nothing may
// appear here that is not first a verb, and nothing a verb does may be
// hidden here (Article X: exactly eight verbs; Article VI: no MCP-only
// capability).
//
// The transport follows the MCP 2025-06-18 specification (stdio: one
// JSON-RPC 2.0 message per line; initialize negotiation; tools/list;
// tools/call). Tool descriptions are composed from the registry's own
// words — purpose, every input field, every output field, one worked
// example — because PEARLS Legibility audited agent tool ecosystems and
// found 97.1% of tools with defective descriptions; a description that is
// derived rather than hand-written cannot rot apart from the thing it
// describes.
package mcp

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/verbs"
)

// Tool is one projected verb: the MCP shape of a registry entry.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Tools projects the registry into MCP tools in canonical verb order.
// The set is derived, never hand-listed: a verb added to the registry
// appears here automatically, and the tests assert the projection is
// complete in both directions (no tool without a verb, no verb without
// a tool — FR-804).
func Tools(reg *action.Registry) []Tool {
	var out []Tool
	for _, name := range action.Names() { // the canonical eight, in order
		in, _, ok := reg.Types(name)
		if !ok {
			continue // not registered in this build; never invent a tool
		}
		summary, example, _ := reg.Describe(name)
		out = append(out, Tool{
			Name:        name,
			Description: describeTool(name, summary, example, in),
			InputSchema: InputSchema(in),
		})
	}
	return out
}

// describeTool composes one tool description from the registry's own words
// (FR-804, PEARLS Legibility): purpose (the registered summary), every
// input field with its kind, every output field, and one worked example
// (the registered example). Sections are labeled and complete; the tests
// cross-check every field against the reflected In/Out structs, so a
// dropped or invented field fails before release.
func describeTool(name, summary, example string, in reflect.Type) string {
	var b strings.Builder
	b.WriteString(summary)
	b.WriteString("\n\nInputs: ")
	b.WriteString(strings.Join(inputFields(in), ", "))
	b.WriteString("\nOutputs: ")
	if _, out, ok := verbs.Registry().Types(name); ok {
		b.WriteString(strings.Join(jsonFieldNames(out), ", "))
	}
	b.WriteString("\nExample: ")
	b.WriteString(example)
	return b.String()
}

// inputFields renders an In struct's json fields with human kinds:
// "goal (string), footprint (array of string), ...".
func inputFields(in reflect.Type) []string {
	var out []string
	for i := 0; i < in.NumField(); i++ {
		f := in.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name == "" {
			continue
		}
		out = append(out, name+" ("+kindLabel(f.Type)+")")
	}
	return out
}

// jsonFieldNames lists a struct's json-tag field names in declaration
// order — the same derivation the OpenAPI contract test performs on the
// same structs (Article VI: one shape, three surfaces).
func jsonFieldNames(t reflect.Type) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name == "" {
			continue
		}
		out = append(out, name)
	}
	return out
}

// InputSchema mirrors a verb's In struct as a JSON Schema object: json
// tag names for properties, structural kinds for types, omitempty driving
// required — the same rule the OpenAPI contract test enforces. Field sets
// are closed (Article VII): an argument that is not in the In struct is
// rejected, not ignored.
func InputSchema(in reflect.Type) map[string]any {
	props := map[string]any{}
	var required []string
	for i := 0; i < in.NumField(); i++ {
		f := in.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		parts := strings.Split(tag, ",")
		if parts[0] == "" {
			continue
		}
		props[parts[0]] = schemaType(f.Type)
		if !slices.Contains(parts[1:], "omitempty") {
			required = append(required, parts[0])
		}
	}
	schema := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// schemaType maps a Go type to its JSON Schema node. Structs enumerate
// their json fields as properties one level deep (depth-capped), so a
// caller never meets an opaque nested object (PEARLS Legibility).
func schemaType(t reflect.Type) any {
	return schemaTypeDepth(t, 0)
}

func schemaTypeDepth(t reflect.Type, depth int) any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": schemaTypeDepth(t.Elem(), depth)}
	case reflect.Map:
		return map[string]any{"type": "object"}
	case reflect.Struct:
		if depth >= 1 {
			return map[string]any{"type": "object"}
		}
		props := map[string]any{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name := strings.Split(tag, ",")[0]
			if name == "" {
				continue
			}
			props[name] = schemaTypeDepth(f.Type, depth+1)
		}
		return map[string]any{"type": "object", "properties": props}
	default: // interfaces and anything else stay unconstrained
		return map[string]any{}
	}
}

// kindLabel is the human-readable kind used in descriptions. Structs
// enumerate their json fields — "model (object: family, id, version)" —
// because a nested object whose shape is hidden from the caller is a
// PEARLS Legibility defect.
func kindLabel(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array of " + kindLabel(t.Elem())
	case reflect.Map:
		return "object"
	case reflect.Struct:
		var names []string
		for i := 0; i < t.NumField(); i++ {
			tag := t.Field(i).Tag.Get("json")
			if tag == "-" {
				continue
			}
			name := strings.Split(tag, ",")[0]
			if name == "" {
				continue
			}
			names = append(names, name)
		}
		if len(names) == 0 {
			return "object"
		}
		return "object: " + strings.Join(names, ", ")
	default:
		return "any"
	}
}

// toolsListResult renders the exact JSON document a client receives from
// tools/list — the bytes the golden file pins. Generated, never typed by
// hand (Article IX).
func toolsListResult(reg *action.Registry) []byte {
	b, err := json.MarshalIndent(map[string]any{"tools": Tools(reg)}, "", "  ")
	if err != nil {
		panic("mcp: tools/list result must always marshal: " + err.Error())
	}
	return b
}
