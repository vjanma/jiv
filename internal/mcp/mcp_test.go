// WS5.3 — MCP server tests (T-60, FR-804; Article VI parity, PEARLS Legibility).
//
// What is pinned, and against what oracle:
//   - the tool set is the registry-derived set exactly (AC 1, 3): every
//     registered verb is a tool, nothing else is, and the set equals the
//     frozen CLI contract's command list minus init (the contract is the
//     oracle, read but never modified — contracts are frozen);
//   - every description states purpose, inputs, outputs and one example
//     (AC 2), each section cross-checked field-for-field against the
//     registry's Describe output and the reflected In/Out structs, so a
//     dropped or invented field fails here, not in production;
//   - the input schema mirrors the verb's In struct by the same rule the
//     OpenAPI contract test uses (json tag names, structural kinds,
//     omitempty driving required);
//   - errors over MCP carry FR-802's five-field shape (AC 4): unknown tool
//     as protocol error -32602 with the teaching error in data, verb
//     failures as tool results with isError and the error object as the
//     text content — the same JSON the CLI prints;
//   - the wire shapes follow the MCP 2025-06-18 specification (stdio:
//     newline-delimited JSON-RPC 2.0; initialize negotiation; tools/list;
//     tools/call results).
//
// Golden discipline (AC 5, Article IX — generated, never hand-copied): the
// tools/list result is pinned byte for byte under testdata/, produced by
//
//	go test ./internal/mcp -run TestGoldenToolsList -update
//
// never typed by hand. TestGoldenToolsList additionally re-derives the tool
// count from the live registry so a stale golden cannot hide a drifted set.
package mcp

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/repo"
	"jiv.dev/jiv/internal/verbs"
)

var updateGolden = flag.Bool("update", false, "regenerate the WS5.3 golden tools list under internal/mcp/testdata")

// latestProtocolVersion and supportedProtocolVersions live in server.go —
// the implementation's constants are canonical; the tests pin their behavior.

// ---- oracles ----

// repoRoot locates the repository root from this test file's location,
// the same way contracts/contract_test.go does.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate mcp_test.go on disk")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
}

// contractCommands returns the command names in the frozen CLI contract
// (contracts/cli/commands.yaml), in declaration order. The contract is
// read as the oracle for the agent-facing surface; it is never modified.
func contractCommands(t *testing.T) []string {
	t.Helper()
	raw := mustRead(t, filepath.Join(repoRoot(t), "contracts", "cli", "commands.yaml"))
	var doc struct {
		Commands []struct {
			Name string `yaml:"name"`
		} `yaml:"commands"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("parse contracts/cli/commands.yaml: %v", err)
	}
	names := make([]string, 0, len(doc.Commands))
	for _, c := range doc.Commands {
		names = append(names, c.Name)
	}
	return names
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// toolingFamilies are the CLI's bootstrap and tooling command families.
// None of them is an agent-facing verb (Article X), so none may leak
// into the MCP tool set (FR-804: no other tools).
var toolingFamilies = []string{"init", "admin", "auth", "forge", "version", "help", "mcp"}

// ---- AC 1 + AC 3: the tool set is the registry-derived set, exactly ----

func TestToolSetEqualsRegistryExactly(t *testing.T) {
	reg := verbs.Registry()
	tools := Tools(reg)

	got := toolNames(tools)
	want := action.Names() // the canonical eight in canonical order
	if !slices.Equal(got, want) {
		t.Errorf("tools = %v, want the registry's canonical eight %v (FR-804: one tool per verb, in registry order)", got, want)
	}
	if len(tools) != len(action.Names()) {
		t.Errorf("tool count = %d, want %d (Article X: exactly eight verbs)", len(tools), len(action.Names()))
	}
	// Registry-derived, not literal: every registered verb must be a tool,
	// so a later registry change surfaces here as a missing tool rather
	// than a silently stale list.
	for _, name := range reg.Registered() {
		if !slices.Contains(got, name) {
			t.Errorf("registered verb %q has no MCP tool (Article VI parity)", name)
		}
	}
	for _, forbidden := range toolingFamilies {
		if slices.Contains(got, forbidden) {
			t.Errorf("tool %q is a bootstrap/tooling family, not a verb; FR-804 exposes no other tools", forbidden)
		}
	}
}

func TestToolSetMatchesFrozenContractCommandSet(t *testing.T) {
	// The frozen CLI contract is the surface of record for the agent-facing
	// verbs. MCP is the same projection over a different transport
	// (Article VI), so the contract's command list minus its two tooling
	// families (init: bootstrap, admin: operator tooling — Article X)
	// must equal the tools exactly.
	commands := contractCommands(t)
	want := make([]string, 0, len(commands))
	for _, c := range commands {
		if c == "init" || c == "admin" {
			continue
		}
		want = append(want, c)
	}
	got := toolNames(Tools(verbs.Registry()))
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("MCP tools %v != contract verbs %v (contracts/cli/commands.yaml minus init/admin is the surface of record)", got, want)
	}
}

func toolNames(tools []Tool) []string {
	out := make([]string, 0, len(tools))
	for _, tl := range tools {
		out = append(out, tl.Name)
	}
	return out
}

// ---- AC 2: descriptions state purpose, inputs, outputs, one example ----

func TestDescriptionsStatePurposeInputsOutputsExample(t *testing.T) {
	reg := verbs.Registry()
	for _, tl := range Tools(reg) {
		tl := tl
		t.Run(tl.Name, func(t *testing.T) {
			summary, example, ok := reg.Describe(tl.Name)
			if !ok {
				t.Fatalf("verb %q is not registered; the projection must derive from the live registry", tl.Name)
			}
			inT, outT, ok := reg.Types(tl.Name)
			if !ok {
				t.Fatalf("verb %q has no registered In/Out types", tl.Name)
			}
			if !strings.Contains(tl.Description, summary) {
				t.Errorf("description does not state the registry's purpose verbatim:\nwant substring: %s\nhave: %s", summary, tl.Description)
			}
			if !strings.Contains(tl.Description, example) {
				t.Errorf("description does not carry the registry's example verbatim:\nwant substring: %s\nhave: %s", example, tl.Description)
			}
			// Every declared input field must be named in the Inputs section.
			for _, f := range jsonFieldNames(inT) {
				if !fieldListed(tl.Description, "Inputs:", f) {
					t.Errorf("description's Inputs section does not name input field %q (PEARLS Legibility: a partial input list is a defective description)\nhave: %s", f, tl.Description)
				}
			}
			// Every declared output field must be named in the Outputs section.
			for _, f := range jsonFieldNames(outT) {
				if !fieldListed(tl.Description, "Outputs:", f) {
					t.Errorf("description's Outputs section does not name output field %q\nhave: %s", f, tl.Description)
				}
			}
			if strings.Contains(tl.Description, "TODO") || strings.Contains(tl.Description, "TBD") {
				t.Errorf("description contains a placeholder: %s", tl.Description)
			}
		})
	}
}

// fieldListed reports whether the section that starts with header names the
// field (word-bounded, so "claim" does not match "claims").
func fieldListed(desc, header, field string) bool {
	idx := strings.Index(desc, header)
	if idx < 0 {
		return false
	}
	rest := desc[idx+len(header):]
	if end := strings.Index(rest, "\n"); end >= 0 {
		rest = rest[:end]
	}
	for _, token := range strings.FieldsFunc(rest, func(r rune) bool { return r == ',' || r == '(' || r == ')' }) {
		if strings.TrimSpace(token) == field {
			return true
		}
	}
	return false
}

// jsonFieldNames lives in tools.go — the implementation is the canonical
// copy; the tests cross-check against it.

// ---- input schema mirrors the In struct (the OpenAPI test's rule) ----

func TestInputSchemaMirrorsInStruct(t *testing.T) {
	reg := verbs.Registry()
	for _, tl := range Tools(reg) {
		tl := tl
		t.Run(tl.Name, func(t *testing.T) {
			inT, _, ok := reg.Types(tl.Name)
			if !ok {
				t.Fatalf("verb %q has no registered In type", tl.Name)
			}
			schema := tl.InputSchema
			if schema["type"] != "object" {
				t.Fatalf("inputSchema.type = %v, want object", schema["type"])
			}
			props, ok := schema["properties"].(map[string]any)
			if !ok {
				t.Fatalf("inputSchema.properties missing or not an object: %T", schema["properties"])
			}
			wantProps := map[string]string{}
			wantRequired := []string{}
			for i := 0; i < inT.NumField(); i++ {
				f := inT.Field(i)
				tag := f.Tag.Get("json")
				if tag == "-" {
					continue
				}
				parts := strings.Split(tag, ",")
				if parts[0] == "" {
					t.Fatalf("%s.%s: json tag %q has no name; the MCP mirror needs explicit names", inT.Name(), f.Name, tag)
				}
				wantProps[parts[0]] = wantKind(f.Type)
				if !slices.Contains(parts[1:], "omitempty") {
					wantRequired = append(wantRequired, parts[0])
				}
			}
			gotProps := map[string]bool{}
			for name := range props {
				gotProps[name] = true
			}
			for name, kind := range wantProps {
				if !gotProps[name] {
					t.Errorf("inputSchema is missing property %q (struct %s); unknown-field rejection (G-8) makes a hidden input uncallsable", name, inT.Name())
					continue
				}
				node, _ := props[name].(map[string]any)
				if got := node["type"]; got != kind {
					t.Errorf("inputSchema.%s.type = %v, want %q (struct %s)", name, got, kind, inT.Name())
				}
			}
			for name := range gotProps {
				if _, ok := wantProps[name]; !ok {
					t.Errorf("inputSchema has property %q that struct %s does not (closed field sets, Article VII)", name, inT.Name())
				}
			}
			var gotRequired []string
			if r, ok := schema["required"].([]string); ok {
				gotRequired = r
			} else if r, ok := schema["required"].([]any); ok {
				for _, v := range r {
					if s, ok := v.(string); ok {
						gotRequired = append(gotRequired, s)
					}
				}
			} else if schema["required"] != nil {
				t.Fatalf("inputSchema.required has unexpected type %T", schema["required"])
			}
			slices.Sort(gotRequired)
			slices.Sort(wantRequired)
			if !slices.Equal(gotRequired, wantRequired) {
				t.Errorf("inputSchema.required = %v, want %v (omitempty drives required, the same rule the OpenAPI contract test enforces)", gotRequired, wantRequired)
			}
		})
	}
}

// wantKind is the JSON-Schema type the mirror must emit for a Go type.
func wantKind(t reflect.Type) string {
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
	default:
		return t.Kind().String() // surfaces unexpected kinds as a loud mismatch
	}
}

// ---- FR-802 over MCP (AC 4) ----

// TestUnknownToolIsProtocolErrorWithTeachingData asserts both halves of the
// mapping: the MCP spec's protocol error for an unknown tool (-32602), and
// FR-802's five-field teaching error carried in the error's data.
func TestUnknownToolIsProtocolErrorWithTeachingData(t *testing.T) {
	h := NewHandler(verbs.Registry(), t.TempDir())
	resp := h.Handle([]byte(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"deploy","arguments":{}}}`))
	if resp == nil {
		t.Fatal("tools/call of an unknown tool produced no response")
	}
	var m struct {
		ID    json.RawMessage `json:"id"`
		Error *struct {
			Code    int         `json:"code"`
			Message string      `json:"message"`
			Data    *errs.Error `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(resp, &m); err != nil {
		t.Fatalf("response is not JSON: %s", resp)
	}
	if m.Error == nil {
		t.Fatalf("unknown tool must be a protocol error, got result: %s", resp)
	}
	if m.Error.Code != -32602 {
		t.Errorf("error code = %d, want -32602 (MCP spec: unknown tools are invalid params)", m.Error.Code)
	}
	if !strings.Contains(m.Error.Message, "deploy") {
		t.Errorf("error message %q does not name the unknown tool", m.Error.Message)
	}
	if m.Error.Data == nil {
		t.Fatalf("protocol error carries no FR-802 teaching error in data: %s", resp)
	}
	assertFiveFieldError(t, m.Error.Data, "E_UNKNOWN_VERB", false)
	if string(m.ID) != "7" {
		t.Errorf("response id = %s, want the request's id 7", m.ID)
	}
}

// TestToolCallErrorsCarryFiveFieldShape runs the registry's named teaching
// errors through tools/call and asserts the result text is exactly the JSON
// error object the CLI prints (FR-802; Article VI parity).
func TestToolCallErrorsCarryFiveFieldShape(t *testing.T) {
	t.Setenv("JIV_PRINCIPAL", "user:vj@example.com")
	h := NewHandler(verbs.Registry(), sampleRepo(t))

	t.Run("revoke/E_NOT_IMPLEMENTED", func(t *testing.T) {
		result := callTool(t, h, "revoke", map[string]any{"claim": "sha256:beef", "reason": "regression"})
		if !result.IsError {
			t.Fatalf("expected isError for a stub verb, got %s", result.Raw)
		}
		var e errs.Error
		if err := json.Unmarshal([]byte(result.Text), &e); err != nil {
			t.Fatalf("error text is not a JSON error object: %s", result.Text)
		}
		// The stub error carries exactly the five FR-802 fields — no more,
		// so agents can parse the shape contractually.
		var raw map[string]any
		_ = json.Unmarshal([]byte(result.Text), &raw)
		if len(raw) != 5 {
			t.Errorf("error object has %d fields (%v), want exactly the five FR-802 fields", len(raw), keysOf(raw))
		}
		assertFiveFieldError(t, &e, "E_NOT_IMPLEMENTED", true)
	})

	t.Run("why/E_SCHEMA on an unknown field", func(t *testing.T) {
		result := callTool(t, h, "why", map[string]any{"bogus": 1})
		if !result.IsError {
			t.Fatalf("expected isError for a closed-set violation, got %s", result.Raw)
		}
		var e errs.Error
		if err := json.Unmarshal([]byte(result.Text), &e); err != nil {
			t.Fatalf("error text is not a JSON error object: %s", result.Text)
		}
		assertFiveFieldError(t, &e, "E_SCHEMA", true)
	})
}

func assertFiveFieldError(t *testing.T, e *errs.Error, wantCode string, requireNonEmptyWhatFailed bool) {
	t.Helper()
	if e.Code != wantCode {
		t.Errorf("code = %q, want %q", e.Code, wantCode)
	}
	if e.Message == "" {
		t.Errorf("message is empty (FR-802)")
	}
	if requireNonEmptyWhatFailed && e.WhatFailed == "" {
		t.Errorf("what_failed is empty (FR-802)")
	}
	if e.Why == "" {
		t.Errorf("why is empty (FR-802: every error teaches)")
	}
	if e.Example == "" {
		t.Errorf("example is empty (FR-802: a corrected invocation)")
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ---- success path and Article VI byte parity ----

func TestToolCallSuccessAndParityWithCLI(t *testing.T) {
	dir := sampleRepo(t)
	t.Setenv("JIV_PRINCIPAL", "user:vj@example.com")
	h := NewHandler(verbs.Registry(), dir)

	t.Run("why matches the registry's JSON field for field", func(t *testing.T) {
		// why appends a fresh AuditEntry node on every query, so two separate
		// invocations can never be byte-identical (the audit digest differs
		// by construction — that is the ledger proving the query happened).
		// Parity is asserted field for field instead: both surfaces must
		// carry an audit entry, and every other key must be value-identical,
		// because the MCP surface adds and reshapes nothing (Article VI).
		r, err := repo.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		want, err := verbs.Registry().Invoke(&action.Call{Ctx: t.Context(), Env: &verbs.Env{Repo: r}}, "why", []byte(`{"target":"src/parser/reader.py:1"}`))
		if err != nil {
			t.Fatalf("direct invoke: %v", err)
		}
		result := callTool(t, h, "why", map[string]any{"target": "src/parser/reader.py:1"})
		if result.IsError {
			t.Fatalf("why over MCP failed: %s", result.Text)
		}
		var wantMap, gotMap map[string]any
		if err := json.Unmarshal(want, &wantMap); err != nil {
			t.Fatalf("registry output is not JSON: %s", want)
		}
		if err := json.Unmarshal([]byte(result.Text), &gotMap); err != nil {
			t.Fatalf("MCP text is not JSON: %s", result.Text)
		}
		wantAudit, wantHas := wantMap["audit"]
		gotAudit, gotHas := gotMap["audit"]
		if !wantHas || !gotHas {
			t.Fatalf("both surfaces must record an audit entry: registry has %v, MCP has %v", wantHas, gotHas)
		}
		for _, a := range []any{wantAudit, gotAudit} {
			s, _ := a.(string)
			if !strings.HasPrefix(s, "sha256:") {
				t.Errorf("audit entry id %v is not a content digest", a)
			}
		}
		delete(wantMap, "audit")
		delete(gotMap, "audit")
		wj, _ := json.Marshal(wantMap) // canonical re-marshal compares keys and values, not ordering accidents
		gj, _ := json.Marshal(gotMap)
		if string(wj) != string(gj) {
			t.Errorf("MCP result differs from the registry's JSON beyond the audit digest.\nMCP:      %s\nregistry: %s", gj, wj)
		}
	})

	t.Run("intend writes through the same registry", func(t *testing.T) {
		result := callTool(t, h, "intend", map[string]any{"goal": "make CSV parser streaming", "footprint": []string{"src/parser/**"}})
		if result.IsError {
			t.Fatalf("intend over MCP failed: %s", result.Text)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(result.Text), &out); err != nil {
			t.Fatalf("intend output is not JSON: %s", result.Text)
		}
		if _, ok := out["intent"]; !ok {
			t.Errorf("intend output has no intent id: %s", result.Text)
		}
	})
}

// ---- protocol shapes (MCP 2025-06-18) ----

func TestInitializeNegotiatesProtocolVersion(t *testing.T) {
	h := NewHandler(verbs.Registry(), t.TempDir())

	t.Run("supported version is echoed", func(t *testing.T) {
		resp := h.Handle([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}`))
		res := resultOf(t, resp, "1")
		if res["protocolVersion"] != "2025-06-18" {
			t.Errorf("protocolVersion = %v, want the requested version echoed", res["protocolVersion"])
		}
		caps, ok := res["capabilities"].(map[string]any)
		if !ok || caps["tools"] == nil {
			t.Errorf("capabilities must declare the tools capability, got %v", res["capabilities"])
		}
		info, ok := res["serverInfo"].(map[string]any)
		if !ok || info["name"] != "jiv" {
			t.Errorf("serverInfo.name = %v, want jiv", res["serverInfo"])
		}
	})

	t.Run("unsupported version falls back to the latest", func(t *testing.T) {
		resp := h.Handle([]byte(`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1999-01-01","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}`))
		res := resultOf(t, resp, "2")
		if res["protocolVersion"] != latestProtocolVersion {
			t.Errorf("protocolVersion = %v, want fallback %q", res["protocolVersion"], latestProtocolVersion)
		}
	})

	t.Run("every advertised version is actually supported", func(t *testing.T) {
		for _, v := range supportedProtocolVersions {
			resp := h.Handle([]byte(`{"jsonrpc":"2.0","id":9,"method":"initialize","params":{"protocolVersion":"` + v + `","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`))
			res := resultOf(t, resp, "9")
			if res["protocolVersion"] != v {
				t.Errorf("advertised version %q not honored (got %v) — advertise only what the server implements", v, res["protocolVersion"])
			}
		}
	})
}

func TestNotificationsProduceNoResponse(t *testing.T) {
	h := NewHandler(verbs.Registry(), t.TempDir())
	for _, line := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`,
		`{"jsonrpc":"2.0","method":"notifications/some/future"}`,
	} {
		if resp := h.Handle([]byte(line)); resp != nil {
			t.Errorf("notification %q produced a response %s; notifications are silent", line, resp)
		}
	}
}

func TestUnsolicitedAndMalformedRequests(t *testing.T) {
	h := NewHandler(verbs.Registry(), t.TempDir())

	t.Run("malformed JSON is a parse error", func(t *testing.T) {
		resp := h.Handle([]byte(`{not json`))
		var m struct {
			ID    *json.RawMessage `json:"id"`
			Error *struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(resp, &m); err != nil {
			t.Fatalf("response is not JSON: %s", resp)
		}
		if m.Error == nil || m.Error.Code != -32700 {
			t.Errorf("malformed line: want parse error -32700, got %s", resp)
		}
		if m.ID != nil && string(*m.ID) != "null" {
			t.Errorf("parse error id = %s, want null", *m.ID)
		}
	})

	t.Run("unknown method is method-not-found", func(t *testing.T) {
		resp := h.Handle([]byte(`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`))
		var m struct {
			Error *struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(resp, &m); err != nil {
			t.Fatalf("response is not JSON: %s", resp)
		}
		if m.Error == nil || m.Error.Code != -32601 {
			t.Errorf("unknown method: want -32601, got %s", resp)
		}
	})

	t.Run("ping answers", func(t *testing.T) {
		resp := h.Handle([]byte(`{"jsonrpc":"2.0","id":4,"method":"ping"}`))
		res := resultOf(t, resp, "4")
		if len(res) != 0 {
			t.Errorf("ping result = %v, want an empty object", res)
		}
	})
}

// TestServeSpeaksNewlineDelimitedJSONRPC walks a whole session through the
// stdio loop: initialize, initialized (silent), tools/list, a successful
// call, an error call, then EOF.
func TestServeSpeaksNewlineDelimitedJSONRPC(t *testing.T) {
	dir := sampleRepo(t)
	t.Chdir(dir) // Serve serves the process working directory, like every jiv command
	t.Setenv("JIV_PRINCIPAL", "user:vj@example.com")

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"why","arguments":{"target":"src/parser/reader.py:1"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nonexistent","arguments":{}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	Serve(t.Context(), strings.NewReader(in), &out)

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("session wrote %d response lines, want 4 (the notification stays silent):\n%s", len(lines), out.String())
	}
	// Response 1: initialize.
	var initResp struct {
		ID     json.RawMessage `json:"id"`
		Result map[string]any  `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil || string(initResp.ID) != "1" {
		t.Fatalf("first response is not initialize's: %s", lines[0])
	}
	if initResp.Result["protocolVersion"] != "2025-06-18" {
		t.Errorf("initialize protocolVersion = %v", initResp.Result["protocolVersion"])
	}
	// Response 2: tools/list with exactly the eight tools.
	var list struct {
		Result struct {
			Tools []Tool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &list); err != nil {
		t.Fatalf("second response is not tools/list: %s", lines[1])
	}
	if got := toolNames(list.Result.Tools); !slices.Equal(got, action.Names()) {
		t.Errorf("tools/list = %v, want %v", got, action.Names())
	}
	// Response 3: a successful why.
	var call struct {
		Result struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[2]), &call); err != nil {
		t.Fatalf("third response is not tools/call result: %s", lines[2])
	}
	if call.Result.IsError || len(call.Result.Content) == 0 || call.Result.Content[0].Type != "text" {
		t.Fatalf("why result malformed: %s", lines[2])
	}
	var whyOut map[string]any
	if err := json.Unmarshal([]byte(call.Result.Content[0].Text), &whyOut); err != nil {
		t.Fatalf("why text is not JSON: %s", call.Result.Content[0].Text)
	}
	if whyOut["record"] != "none" {
		t.Errorf("why on an unclaimed file: record = %v, want none", whyOut["record"])
	}
	// Response 4: unknown tool protocol error.
	var unknown struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[3]), &unknown); err != nil || unknown.Error == nil || unknown.Error.Code != -32602 {
		t.Fatalf("fourth response is not the unknown-tool error: %s", lines[3])
	}
}

// ---- AC 5: the generated golden (Article IX) ----

// TestGoldenToolsList pins the full tools/list result byte for byte. The
// golden is produced by the generator (-update), never hand-copied, and the
// test re-derives the tool count from the live registry so a stale golden
// cannot mask a drifted tool set.
func TestGoldenToolsList(t *testing.T) {
	golden := filepath.Join(filepath.Dir(asThisFile(t)), "testdata", "tools.golden.json")
	result := toolsListResult(verbs.Registry())

	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, append(result, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden regenerated: %s", golden)
		return
	}

	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run `go test ./internal/mcp -run TestGoldenToolsList -update` to generate): %v", err)
	}
	if !bytes.Equal(bytes.TrimRight(want, "\n"), result) {
		t.Errorf("golden tools list is stale — regenerate with `go test ./internal/mcp -run TestGoldenToolsList -update`.\nwant:\n%s\ngot:\n%s", want, result)
	}
	var doc struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(want, &doc); err != nil {
		t.Fatalf("golden is not JSON: %v", err)
	}
	if got := toolNames(doc.Tools); !slices.Equal(got, action.Names()) {
		t.Errorf("golden tool set %v != the registry's eight %v — the golden and the registry disagree", got, action.Names())
	}
}

func asThisFile(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	return file
}

// ---- helpers ----

type callResult struct {
	Raw     string
	Text    string
	IsError bool
}

func callTool(t *testing.T, h *Handler, name string, args map[string]any) callResult {
	t.Helper()
	params, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	if err != nil {
		t.Fatal(err)
	}
	line := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":` + string(params) + `}`)
	resp := h.Handle(line)
	if resp == nil {
		t.Fatalf("tools/call %s produced no response", name)
	}
	var m struct {
		Result *struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool             `json:"isError"`
			Error   *json.RawMessage `json:"error"`
		} `json:"result"`
		Error *json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(resp, &m); err != nil {
		t.Fatalf("response is not JSON: %s", resp)
	}
	if m.Error != nil {
		t.Fatalf("tools/call %s returned a protocol error; expected a tool result: %s", name, resp)
	}
	if m.Result == nil || len(m.Result.Content) == 0 {
		t.Fatalf("tools/call %s returned no content: %s", name, resp)
	}
	return callResult{Raw: string(resp), Text: m.Result.Content[0].Text, IsError: m.Result.IsError}
}

func resultOf(t *testing.T, resp []byte, wantID string) map[string]any {
	t.Helper()
	var m struct {
		ID     json.RawMessage `json:"id"`
		Result map[string]any  `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(resp, &m); err != nil {
		t.Fatalf("response is not JSON: %s", resp)
	}
	if m.Error != nil {
		t.Fatalf("unexpected protocol error %d (%s): %s", m.Error.Code, m.Error.Message, resp)
	}
	if string(m.ID) != wantID {
		t.Fatalf("response id = %s, want %s", m.ID, wantID)
	}
	return m.Result
}

// sampleRepo builds the quickstart's partner repository (the same shape the
// verbs tests use): a python-ish parser, a ci check script, one commit.
func sampleRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(filepath.Join(dir, "src/parser"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/parser/reader.py"), []byte("def read(path):\n    return open(path).read().splitlines()\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "src/parser/test_reader.py"), []byte("from reader import read\n"), 0o644)
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "initial")
	r, _, err := repo.Init(dir, repo.InitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
