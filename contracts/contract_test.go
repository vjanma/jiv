// Package contracts holds the frozen contract tests (contracts-v0.0) that every
// workstream runs (`go test ./contracts/...`). The suite is the freeze gate:
//
//   - the four contract schemas compile (draft 2020-12, santhosh-tekuri/jsonschema/v6);
//   - conformance-fixture claim statements validate against the contract claim schema,
//     and the contract claim schema accepts/rejects exactly what schemas/claim-v0.json does;
//   - the OpenAPI document covers the live action registry one-to-one, with request and
//     response shapes mirrored from the verbs' In/Out structs (Article VI parity);
//   - the CLI table matches the hand-written verbFlags mapping, the init switch, the
//     global-flag cases in run(), and the registry's Describe output, field for field;
//   - the token schema accepts a valid WS3.1 claim set and rejects malformed ones, with
//     the expiry check carried here as the documented verifier-side semantic rule.
//
// When one of these tests fails, a contract or an implementation drifted — reconcile
// them (new contracts tag + sign-off per contracts/README.md) before merging.
package contracts

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/verbs"
)

const (
	claimSchemaPath   = "contracts/schemas/claim.schema.json"
	verdictSchemaPath = "contracts/schemas/verdict.schema.json"
	traceSchemaPath   = "contracts/schemas/trace.schema.json"
	tokenSchemaPath   = "contracts/schemas/token.schema.json"
	openAPIPath       = "contracts/http/openapi.yaml"
	cliTablePath      = "contracts/cli/commands.yaml"
	// The node schema the graph layer validates claim statements against; the
	// contract claim schema must agree with it document by document.
	nodeClaimSchemaPath = "schemas/claim-v0.json"
	fixturesDir         = "fixtures/conformance"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate contract_test.go on disk")
	}
	return filepath.Dir(filepath.Dir(thisFile)) // contracts/ -> repo root
}

func mustRead(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// compileSchema registers the schema document under its own $id (falling back to the
// repo-relative path) so internal #/... references resolve, then compiles it.
func compileSchema(t *testing.T, rel string) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(mustRead(t, rel)))
	if err != nil {
		t.Fatalf("%s: parse JSON: %v", rel, err)
	}
	key := rel
	if m, ok := doc.(map[string]any); ok {
		if id, ok := m["$id"].(string); ok && id != "" {
			key = id
		}
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(key, doc); err != nil {
		t.Fatalf("%s: register as %q: %v", rel, key, err)
	}
	sch, err := c.Compile(key)
	if err != nil {
		t.Fatalf("%s: compile: %v", rel, err)
	}
	return sch
}

func decodeYAML(t *testing.T, rel string) map[string]any {
	t.Helper()
	var doc any
	if err := yaml.Unmarshal([]byte(mustRead(t, rel)), &doc); err != nil {
		t.Fatalf("%s: parse YAML: %v", rel, err)
	}
	return asMap(t, doc, rel)
}

func asMap(t *testing.T, v any, what string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: expected a mapping, got %T", what, v)
	}
	return m
}

// ---- fixture handling: fixtures are scenario wrappers around DSSE envelopes ----

type dsseEnvelope struct {
	Payload []byte `json:"payload"` // encoding/json decodes std base64 into []byte
}

type fixtureFile struct {
	Name   string         `json:"name"`
	Type   string         `json:"type,omitempty"` // "verb" = conformance.TypeVerb
	Ledger []dsseEnvelope `json:"ledger"`
	Input  *dsseEnvelope  `json:"input"`
	Expect struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	} `json:"expect"`
}

// statements decodes every DSSE payload the fixture carries (ledger + input) into
// its in-toto statement document.
func (f *fixtureFile) statements(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	decode := func(env *dsseEnvelope, what string) {
		var doc map[string]any
		if err := json.Unmarshal(env.Payload, &doc); err != nil {
			t.Fatalf("fixture %s: %s payload: %v", f.Name, what, err)
		}
		out = append(out, doc)
	}
	for i := range f.Ledger {
		decode(&f.Ledger[i], fmt.Sprintf("ledger[%d]", i))
	}
	// A verb fixture's input is a verb invocation (caller + verb input), not
	// a DSSE envelope; its seeded ledger prefix still validates.
	if f.Input != nil && f.Type != "verb" {
		decode(f.Input, "input")
	}
	return out
}

func isClaimStatement(doc map[string]any) bool {
	return doc["_type"] == "https://in-toto.io/Statement/v1" &&
		doc["predicateType"] == "https://jiv.dev/claim/v0"
}

type fixtureStatement struct {
	fixture   string
	stmt      map[string]any
	fixtureOK bool // the fixture's expect.ok: whether the scenario should validate
}

func loadFixtureStatements(t *testing.T) []fixtureStatement {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(repoRoot(t), fixturesDir))
	if err != nil {
		t.Fatalf("list %s: %v", fixturesDir, err)
	}
	var out []fixtureStatement
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var f fixtureFile
		if err := json.Unmarshal([]byte(mustRead(t, filepath.Join(fixturesDir, e.Name()))), &f); err != nil {
			t.Fatalf("%s/%s: parse fixture wrapper: %v", fixturesDir, e.Name(), err)
		}
		for i, stmt := range f.statements(t) {
			out = append(out, fixtureStatement{
				fixture:   fmt.Sprintf("%s[%d]", e.Name(), i),
				stmt:      stmt,
				fixtureOK: f.Expect.OK,
			})
		}
	}
	if len(out) == 0 {
		t.Fatalf("no statements decoded from %s — the fixture wrapper format changed; update the extractor", fixturesDir)
	}
	return out
}

// ---- schema compilation and fixture parity ----

func TestContractSchemasCompile(t *testing.T) {
	for _, rel := range []string{claimSchemaPath, verdictSchemaPath, traceSchemaPath, tokenSchemaPath} {
		rel := rel
		t.Run(filepath.Base(rel), func(t *testing.T) {
			compileSchema(t, rel)
		})
	}
}

func TestConformanceClaimFixturesValidateAgainstContractSchema(t *testing.T) {
	sch := compileSchema(t, claimSchemaPath)
	stmts := loadFixtureStatements(t)
	found := 0
	for _, s := range stmts {
		if !isClaimStatement(s.stmt) {
			continue
		}
		err := sch.Validate(s.stmt)
		if s.fixtureOK {
			found++
			if err != nil {
				t.Errorf("%s: claim statement rejected by %s in an expect-ok fixture: %v", s.fixture, claimSchemaPath, err)
			}
		}
		// For expect-fail fixtures a schema rejection is permitted but not required:
		// some are rejected by graph invariants, not by JSON Schema.
		if !s.fixtureOK && err == nil {
			found++ // still exercises the contract shape on the positive path
		}
	}
	if found == 0 {
		t.Fatal("no claim-shaped statements exercised in the conformance fixtures — the extractor or the fixture format changed")
	}
}

// compileNodeClaimSchema compiles schemas/claim-v0.json with every sibling node schema
// registered under its $id first — the node schemas cross-reference common-v0.json by
// absolute URL, so a lone-file compile cannot resolve.
func compileNodeClaimSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(repoRoot(t), "schemas"))
	if err != nil {
		t.Fatalf("list schemas/: %v", err)
	}
	c := jsonschema.NewCompiler()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		rel := filepath.Join("schemas", e.Name())
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(mustRead(t, rel)))
		if err != nil {
			t.Fatalf("%s: parse JSON: %v", rel, err)
		}
		m, _ := doc.(map[string]any)
		id, _ := m["$id"].(string)
		if id == "" {
			t.Fatalf("%s: node schema has no $id; registration is ambiguous", rel)
		}
		if err := c.AddResource(id, doc); err != nil {
			t.Fatalf("%s: register as %q: %v", rel, id, err)
		}
	}
	sch, err := c.Compile("https://jiv.dev/schemas/claim-v0.json")
	if err != nil {
		t.Fatalf("schemas/claim-v0.json: compile: %v", err)
	}
	return sch
}

// TestClaimContractSchemaAgreesWithNodeSchema is the anti-fork check promised by the
// contract claim schema's description: on every statement in the conformance corpus the
// contract schema and schemas/claim-v0.json must reach the same accept/reject verdict.
func TestClaimContractSchemaAgreesWithNodeSchema(t *testing.T) {
	contract := compileSchema(t, claimSchemaPath)
	node := compileNodeClaimSchema(t)
	for _, s := range loadFixtureStatements(t) {
		nodeErr := node.Validate(s.stmt)
		contractErr := contract.Validate(s.stmt)
		if (nodeErr == nil) != (contractErr == nil) {
			t.Errorf("%s: verdict divergence: %s says %v, %s says %v",
				s.fixture, nodeClaimSchemaPath, nodeErr, claimSchemaPath, contractErr)
		}
	}
}

// ---- token schema: accept/reject plus the verifier-side expiry rule ----

func validToken() map[string]any {
	return map[string]any{
		"principal": "user:vj@example.com",
		"agent_id":  "agent:jiv/run-3f9a",
		"scope": []any{
			map[string]any{"verb": "adopt", "path": "**"},
			map[string]any{"verb": "claim", "path": "src/**"},
		},
		"expiry": "2026-09-24T20:00:00Z",
	}
}

func TestTokenSchemaAcceptReject(t *testing.T) {
	sch := compileSchema(t, tokenSchemaPath)

	valid := map[string]string{
		"full example claim set": mustJSON(t, validToken()),
		"single grant": mustJSON(t, map[string]any{
			"principal": "user:a@b.c", "agent_id": "agent:x/1",
			"scope":  []any{map[string]any{"verb": "why", "path": "a/**"}},
			"expiry": "2026-09-24T20:00:00.123456789Z",
		}),
	}
	for name, doc := range valid {
		doc := doc
		t.Run("accept/"+name, func(t *testing.T) {
			v, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if err := sch.Validate(v); err != nil {
				t.Fatalf("expected valid, got: %v", err)
			}
		})
	}

	mutate := func(base func(map[string]any)) string {
		doc := validToken()
		base(doc)
		return mustJSON(t, doc)
	}
	invalid := map[string]string{
		"missing agent_id": mutate(func(d map[string]any) { delete(d, "agent_id") }),
		"missing expiry":   mutate(func(d map[string]any) { delete(d, "expiry") }),
		"unknown field":    mutate(func(d map[string]any) { d["admin"] = true }),
		"verb init is not a verb (bootstrap only)": mutate(func(d map[string]any) {
			d["scope"] = []any{map[string]any{"verb": "init", "path": "**"}}
		}),
		"scope-exceeding verb outside the registry": mutate(func(d map[string]any) {
			d["scope"] = []any{map[string]any{"verb": "deploy", "path": "**"}}
		}),
		"empty path": mutate(func(d map[string]any) {
			d["scope"] = []any{map[string]any{"verb": "claim", "path": ""}}
		}),
		"identity without a kind prefix": mutate(func(d map[string]any) { d["principal"] = "vj@example.com" }),
		"malformed time":                 mutate(func(d map[string]any) { d["expiry"] = "2026-09-24" }),
		"scope not an array":             mutate(func(d map[string]any) { d["scope"] = "claim" }),
	}
	for name, doc := range invalid {
		doc := doc
		t.Run("reject/"+name, func(t *testing.T) {
			v, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if err := sch.Validate(v); err == nil {
				t.Fatal("expected rejection, got none")
			}
		})
	}
}

// tokenExpired is the verifier-side expiry rule the token schema documents: JSON Schema
// 2020-12 has no clock-comparison keyword, so the schema accepts an expiry in the past
// and the ledger (WS3.2) rejects it against the verifier's clock. This test carries that
// semantic check so the contract documents it, not just the schema description.
func tokenExpired(expiry string, now time.Time) bool {
	ts, err := time.Parse(time.RFC3339, expiry)
	return err != nil || !now.Before(ts)
}

func TestTokenExpiryIsASemanticVerifierCheck(t *testing.T) {
	sch := compileSchema(t, tokenSchemaPath)
	expired := validToken()
	expired["expiry"] = "2020-01-01T00:00:00Z"

	v, err := jsonschema.UnmarshalJSON(strings.NewReader(mustJSON(t, expired)))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := sch.Validate(v); err != nil {
		t.Fatalf("schema unexpectedly rejects an expired (but well-formed) token; the documented split is schema=syntax, verifier=clock: %v", err)
	}
	if !tokenExpired("2020-01-01T00:00:00Z", time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("verifier rule must reject an expiry in the past")
	}
	if tokenExpired("2026-09-24T20:00:00Z", time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("verifier rule must accept an expiry in the future")
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// ---- OpenAPI <-> action registry parity ----

var verbInOutTypes = map[string][2]reflect.Type{
	"intend":  {reflect.TypeOf(verbs.IntendIn{}), reflect.TypeOf(verbs.IntendOut{})},
	"adopt":   {reflect.TypeOf(verbs.AdoptIn{}), reflect.TypeOf(verbs.AdoptOut{})},
	"claim":   {reflect.TypeOf(verbs.ClaimIn{}), reflect.TypeOf(verbs.ClaimOut{})},
	"verify":  {reflect.TypeOf(verbs.VerifyIn{}), reflect.TypeOf(verbs.VerifyOut{})},
	"compare": {reflect.TypeOf(verbs.CompareIn{}), reflect.TypeOf(verbs.CompareOut{})},
	"admit":   {reflect.TypeOf(verbs.AdmitIn{}), reflect.TypeOf(verbs.AdmitOut{})},
	"revoke":  {reflect.TypeOf(verbs.RevokeIn{}), reflect.TypeOf(verbs.RevokeOut{})},
	"why":     {reflect.TypeOf(verbs.WhyIn{}), reflect.TypeOf(verbs.WhyOut{})},
}

func openAPISchemaName(verb string, out bool) string {
	suffix := "In"
	if out {
		suffix = "Out"
	}
	return strings.ToUpper(verb[:1]) + verb[1:] + suffix
}

func TestOpenAPIParityWithRegistry(t *testing.T) {
	doc := decodeYAML(t, openAPIPath)
	paths := asMap(t, doc["paths"], "paths")
	components := asMap(t, doc["components"], "components")
	schemas := asMap(t, components["schemas"], "components.schemas")

	wantEndpoints := map[string]string{
		"init": "/v0/init", "intend": "/v0/intend", "adopt": "/v0/adopt", "claim": "/v0/claim",
		"verify": "/v0/verify", "compare": "/v0/compare", "admit": "/v0/admit",
		"revoke": "/v0/revoke", "why": "/v0/why",
	}

	// Path set must match the registry surface one-to-one: a dropped endpoint, a
	// renamed one, or an added capability the CLI lacks are all drift.
	gotPaths := map[string]bool{}
	for p := range paths {
		gotPaths[p] = true
	}
	wantPaths := map[string]bool{}
	for _, p := range wantEndpoints {
		wantPaths[p] = true
	}
	for p := range wantPaths {
		if !gotPaths[p] {
			t.Errorf("openapi is missing endpoint %s", p)
		}
	}
	for p := range gotPaths {
		if !wantPaths[p] {
			t.Errorf("openapi has endpoint %s that no registered verb or init claims (Article VI parity)", p)
		}
	}

	for verb, path := range wantEndpoints {
		verb, path := verb, path
		t.Run("endpoint/"+verb, func(t *testing.T) {
			op := postOperation(t, paths, path)
			if op["operationId"] != verb {
				t.Errorf("%s: operationId = %v, want %q", path, op["operationId"], verb)
			}
			wantIn := "#/components/schemas/" + openAPISchemaName(verb, false)
			if got := requestSchemaRef(t, path, op); got != wantIn {
				t.Errorf("%s: request schema %q, want %q", path, got, wantIn)
			}
			wantOut := "#/components/schemas/" + openAPISchemaName(verb, true)
			if got := responseSchemaRef(t, path, op); got != wantOut {
				t.Errorf("%s: 200 response schema %q, want %q", path, got, wantOut)
			}
			responses := asMap(t, op["responses"], path+".responses")
			if _, ok := responses["default"]; !ok {
				t.Errorf("%s: missing the default teaching-error response", path)
			}
			if verb == "init" {
				// init is the one unauthenticated surface: it must explicitly
				// override the global security with an empty list.
				sec, has := op["security"]
				if !has {
					t.Errorf("/v0/init must explicitly override with security: [] (bootstrap command, Article X)")
				} else if list, isList := sec.([]any); !isList || len(list) != 0 {
					t.Errorf("/v0/init: security must be an empty list (explicit no-auth), got %v", sec)
				}
				return
			}
			if _, ok := verbInOutTypes[verb]; !ok {
				t.Fatalf("no In/Out types pinned for verb %q — extend verbInOutTypes", verb)
			}
		})
	}

	// The registry's live surface must be exactly the eight verbs.
	names := action.Names()
	if len(names) != 8 {
		t.Fatalf("action.Names() = %v; the openapi contract freezes exactly the eight verbs of Article X", names)
	}

	// Shape parity: every In/Out schema must mirror the Go struct's json contract.
	for verb, types := range verbInOutTypes {
		verb := verb
		t.Run("shape/"+verb, func(t *testing.T) {
			schemaMatchesStruct(t, schemas, openAPISchemaName(verb, false), types[0])
			schemaMatchesStruct(t, schemas, openAPISchemaName(verb, true), types[1])
		})
	}

	// Auth: a bearer scheme whose description freezes the token contract reference.
	sec := asMap(t, asMap(t, components["securitySchemes"], "securitySchemes")["bearerAuth"], "bearerAuth")
	if sec["type"] != "http" || sec["scheme"] != "bearer" {
		t.Errorf("bearerAuth = %v, want an http bearer scheme", sec)
	}
	if doc["security"] == nil {
		t.Errorf("openapi must declare global bearerAuth security")
	}

	// Closed enums the wire depends on (D-07, D-20, FR-204 coverage).
	expectEnum(t, schemas, "AdmitOut", "decision", "admit", "deny", "route")
	expectEnum(t, schemas, "AdmitOut", "state", "admitted", "denied", "routed")
	expectEnum(t, schemas, "AdmitOut", "mode", "forge", "local", "hosted")
	expectEnum(t, schemas, "AdmitIn", "mode", "forge", "local", "hosted")
	expectEnum(t, schemas, "AdoptOut", "coverage", "events", "partial", "tree-only")
	expectEnum(t, schemas, "ClaimOut", "coverage", "events", "partial", "tree-only")
	expectEnum(t, schemas, "ClaimSummary", "coverage", "events", "partial", "tree-only")
	expectEnum(t, schemas, "Digest", "kind",
		"git-tree-sha1", "git-tree-sha256", "git-commit-sha1", "git-commit-sha256", "sha256", "blake3")
}

func postOperation(t *testing.T, paths map[string]any, path string) map[string]any {
	t.Helper()
	ops := asMap(t, paths[path], path)
	if len(ops) != 1 {
		t.Fatalf("%s: expected exactly one operation (post), got %v", path, ops)
	}
	op, ok := ops["post"].(map[string]any)
	if !ok {
		t.Fatalf("%s: expected a post operation", path)
	}
	return op
}

func requestSchemaRef(t *testing.T, path string, op map[string]any) string {
	t.Helper()
	body := asMap(t, op["requestBody"], path+".requestBody")
	content := asMap(t, body["content"], path+".requestBody.content")
	jsonContent := asMap(t, content["application/json"], path+" request body")
	schema := asMap(t, jsonContent["schema"], path+" request schema")
	ref, _ := schema["$ref"].(string)
	return ref
}

func responseSchemaRef(t *testing.T, path string, op map[string]any) string {
	t.Helper()
	responses := asMap(t, op["responses"], path+".responses")
	ok200 := asMap(t, responses["200"], path+" 200 response")
	content := asMap(t, ok200["content"], path+" 200 content")
	jsonContent := asMap(t, content["application/json"], path+" 200 body")
	schema := asMap(t, jsonContent["schema"], path+" 200 schema")
	ref, _ := schema["$ref"].(string)
	return ref
}

// openapiKind reduces a schema node to the structural kind the reflection side computes.
func openapiKind(t *testing.T, node map[string]any) string {
	t.Helper()
	if _, ok := node["$ref"]; ok {
		return "object" // named struct types
	}
	typ, _ := node["type"].(string)
	return typ
}

func jsonKind(t reflect.Type) string {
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
		return "array"
	case reflect.Map, reflect.Struct:
		return "object"
	case reflect.Interface:
		return "any"
	default:
		return t.Kind().String() // surfaces unexpected kinds as a loud mismatch
	}
}

// schemaMatchesStruct asserts the openapi component schema carries exactly the struct's
// json fields (no more, no fewer), with matching structural kinds and omitempty driving
// the required list — the falsifiable shape check behind Article VI parity.
func schemaMatchesStruct(t *testing.T, schemas map[string]any, name string, typ reflect.Type) {
	t.Helper()
	raw, ok := schemas[name]
	if !ok {
		t.Fatalf("openapi components.schemas is missing %s", name)
	}
	sch := asMap(t, raw, "components.schemas."+name)
	props := asMap(t, sch["properties"], name+".properties")
	required := map[string]bool{}
	if req, ok := sch["required"].([]any); ok {
		for _, r := range req {
			s, _ := r.(string)
			required[s] = true
		}
	}

	wantProps := map[string]string{}
	wantRequired := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		parts := strings.Split(tag, ",")
		if parts[0] == "" {
			t.Fatalf("%s.%s: json tag %q has no name; the openapi mirror needs explicit names", typ.Name(), f.Name, tag)
		}
		wantProps[parts[0]] = jsonKind(f.Type)
		if !slices.Contains(parts[1:], "omitempty") {
			wantRequired[parts[0]] = true
		}
	}

	for jsonName, kind := range wantProps {
		node, ok := props[jsonName]
		if !ok {
			t.Errorf("%s: openapi is missing property %q (struct %s)", name, jsonName, typ.Name())
			continue
		}
		gotKind := openapiKind(t, asMap(t, node, name+"."+jsonName))
		if gotKind != kind {
			t.Errorf("%s.%s: openapi kind %q != struct kind %q", name, jsonName, gotKind, kind)
		}
	}
	for jsonName := range props {
		if _, ok := wantProps[jsonName]; !ok {
			t.Errorf("%s: openapi has property %q that struct %s does not (unknown fields are rejected by design, G-8)", name, jsonName, typ.Name())
		}
	}
	for jsonName := range required {
		if !wantRequired[jsonName] {
			t.Errorf("%s: openapi marks %q required but the struct's json tag omits it", name, jsonName)
		}
	}
	for jsonName := range wantRequired {
		if !required[jsonName] {
			t.Errorf("%s: openapi does not mark %q required although the struct always emits it (no omitempty)", name, jsonName)
		}
	}
}

func expectEnum(t *testing.T, schemas map[string]any, schema, prop string, want ...string) {
	t.Helper()
	sch := asMap(t, schemas[schema], "components.schemas."+schema)
	props := asMap(t, sch["properties"], schema+".properties")
	node := asMap(t, props[prop], schema+"."+prop)
	gotAny, ok := node["enum"].([]any)
	if !ok {
		t.Fatalf("%s.%s: no enum constraint (want %v)", schema, prop, want)
	}
	var got []string
	for _, v := range gotAny {
		s, _ := v.(string)
		got = append(got, s)
	}
	sort.Strings(got)
	wantSorted := append([]string(nil), want...)
	sort.Strings(wantSorted)
	if strings.Join(got, ",") != strings.Join(wantSorted, ",") {
		t.Errorf("%s.%s: enum = %v, want %v", schema, prop, got, wantSorted)
	}
}

// ---- CLI table <-> verbFlags <-> registry parity ----

type contractFlag struct {
	Field          string `yaml:"field"`
	Kind           string `yaml:"kind"`
	Positional     bool   `yaml:"positional"`
	ListPositional bool   `yaml:"list_positional"`
	Help           string `yaml:"help"`
}

type cliCommandYAML struct {
	Name      string         `yaml:"name"`
	Summary   string         `yaml:"summary"`
	Example   string         `yaml:"example"`
	IO        string         `yaml:"io"`
	Bootstrap bool           `yaml:"bootstrap"`
	Flags     []contractFlag `yaml:"flags"`
}

type cliTableYAML struct {
	Version     string `yaml:"version"`
	GlobalFlags []struct {
		Name string `yaml:"name"`
		Help string `yaml:"help"`
	} `yaml:"global_flags"`
	Commands []cliCommandYAML `yaml:"commands"`
}

func parseMainGoAST(t *testing.T) *ast.File {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "cmd/jiv/main.go", mustRead(t, "cmd/jiv/main.go"), 0)
	if err != nil {
		t.Fatalf("parse cmd/jiv/main.go: %v", err)
	}
	return file
}

func unquoteLit(t *testing.T, n ast.Expr) string {
	t.Helper()
	bl, ok := n.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		t.Fatalf("expected a string literal, got %T", n)
	}
	s, err := strconv.Unquote(bl.Value)
	if err != nil {
		t.Fatalf("unquote %s: %v", bl.Value, err)
	}
	return s
}

func boolLit(t *testing.T, n ast.Expr) bool {
	t.Helper()
	id, ok := n.(*ast.Ident)
	if !ok || (id.Name != "true" && id.Name != "false") {
		t.Fatalf("expected a bool literal, got %T", n)
	}
	return id.Name == "true"
}

// parseVerbFlags reads the unkeyed flagSpec literals from cmd/jiv/main.go positionally.
// flagSpec's field order is (field, kind, fromPos, listPos, helpText); if that struct
// changes shape, this parser fails loudly rather than silently accepting drift.
func parseVerbFlags(t *testing.T) map[string][]contractFlag {
	t.Helper()
	file := parseMainGoAST(t)
	var mapLit *ast.CompositeLit
	ast.Inspect(file, func(n ast.Node) bool {
		if vs, ok := n.(*ast.ValueSpec); ok {
			for i, name := range vs.Names {
				if name.Name == "verbFlags" && i < len(vs.Values) {
					if cl, ok := vs.Values[i].(*ast.CompositeLit); ok {
						mapLit = cl
					}
				}
			}
		}
		return true
	})
	if mapLit == nil {
		t.Fatal("verbFlags map literal not found in cmd/jiv/main.go")
	}
	out := map[string][]contractFlag{}
	for _, elt := range mapLit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			t.Fatalf("verbFlags: unexpected entry %T", elt)
		}
		verb := unquoteLit(t, kv.Key)
		arr, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			t.Fatalf("verbFlags[%s]: expected a []flagSpec literal", verb)
		}
		for _, e := range arr.Elts {
			fl, ok := e.(*ast.CompositeLit)
			if !ok || len(fl.Elts) != 5 {
				t.Fatalf("verbFlags[%s]: flagSpec literal must have exactly 5 positional values (field, kind, fromPos, listPos, helpText); got %v", verb, e)
			}
			out[verb] = append(out[verb], contractFlag{
				Field:          unquoteLit(t, fl.Elts[0]),
				Kind:           unquoteLit(t, fl.Elts[1]),
				Positional:     boolLit(t, fl.Elts[2]),
				ListPositional: boolLit(t, fl.Elts[3]),
				Help:           unquoteLit(t, fl.Elts[4]),
			})
		}
	}
	return out
}

// switchCaseFlagNames collects --flag names from the switch case expressions of one
// function in cmd/jiv/main.go (run() uses expressionless boolean cases, runInit() a
// switch over the flag string; both end up as "--name" string literals in case lists).
func switchCaseFlagNames(t *testing.T, funcName string) []string {
	t.Helper()
	file := parseMainGoAST(t)
	var fn *ast.FuncDecl
	ast.Inspect(file, func(n ast.Node) bool {
		if d, ok := n.(*ast.FuncDecl); ok && d.Name.Name == funcName {
			fn = d
		}
		return true
	})
	if fn == nil || fn.Body == nil {
		t.Fatalf("func %s not found in cmd/jiv/main.go", funcName)
	}
	seen := map[string]bool{}
	var names []string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		for _, stmt := range sw.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			for _, expr := range cc.List {
				ast.Inspect(expr, func(m ast.Node) bool {
					if bl, ok := m.(*ast.BasicLit); ok && bl.Kind == token.STRING {
						s, err := strconv.Unquote(bl.Value)
						if err == nil && strings.HasPrefix(s, "--") {
							s = strings.TrimSuffix(s, "=") // --json= forms
							if !seen[s] {
								seen[s] = true
								names = append(names, strings.TrimPrefix(s, "--"))
							}
						}
					}
					return true
				})
			}
		}
		return true
	})
	return names
}

func TestCLIContractParity(t *testing.T) {
	var table cliTableYAML
	if err := yaml.Unmarshal([]byte(mustRead(t, cliTablePath)), &table); err != nil {
		t.Fatalf("%s: parse YAML: %v", cliTablePath, err)
	}
	byName := map[string]cliCommandYAML{}
	for _, c := range table.Commands {
		if _, dup := byName[c.Name]; dup {
			t.Errorf("commands table lists %q twice", c.Name)
		}
		byName[c.Name] = c
	}
	if len(table.Commands) != len(action.Names())+2 {
		t.Errorf("commands table has %d commands, want %d (eight verbs + init + admin bootstrap families)", len(table.Commands), len(action.Names())+2)
	}

	astFlags := parseVerbFlags(t)
	for _, verb := range action.Names() {
		verb := verb
		t.Run("verb/"+verb, func(t *testing.T) {
			cmd, ok := byName[verb]
			if !ok {
				t.Fatalf("commands table is missing verb %q", verb)
			}
			if cmd.Bootstrap {
				t.Errorf("%s is a verb, not a bootstrap command", verb)
			}
			summary, example, ok := verbs.Registry().Describe(verb)
			if !ok {
				t.Fatalf("registry does not describe verb %q", verb)
			}
			if cmd.Summary != summary {
				t.Errorf("summary drifted from the registry Describe output:\n  table:    %q\n  registry: %q", cmd.Summary, summary)
			}
			if cmd.Example != example {
				t.Errorf("example drifted from the registry Describe output:\n  table:    %q\n  registry: %q", cmd.Example, example)
			}
			want := astFlags[verb]
			if len(cmd.Flags) != len(want) {
				t.Fatalf("flags = %d entries, verbFlags has %d", len(cmd.Flags), len(want))
			}
			for i := range want {
				if cmd.Flags[i] != want[i] {
					t.Errorf("flags[%d] = %+v, verbFlags has %+v", i, cmd.Flags[i], want[i])
				}
			}
		})
	}

	t.Run("init", func(t *testing.T) {
		cmd, ok := byName["init"]
		if !ok {
			t.Fatal("commands table is missing init")
		}
		if !cmd.Bootstrap {
			t.Error("init must be marked bootstrap: true (Article X: not one of the eight verbs)")
		}
		want := switchCaseFlagNames(t, "runInit")
		var got []string
		for _, f := range cmd.Flags {
			got = append(got, f.Field)
		}
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("init flags = %v, runInit parses %v", got, want)
		}
	})

	t.Run("global flags", func(t *testing.T) {
		want := switchCaseFlagNames(t, "run")
		var got []string
		for _, f := range table.GlobalFlags {
			got = append(got, strings.TrimPrefix(f.Name, "--"))
		}
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("global flags = %v, run() parses %v", got, want)
		}
	})
}
