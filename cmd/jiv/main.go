// Command jiv is the thin CLI over the action registry (Article VI,
// FR-801..803). JSON in (flags, --json, or stdin) and JSON out by default;
// --human renders for people. init is the bootstrap command, not a verb.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/admin"
	"jiv.dev/jiv/internal/errs"
	_ "jiv.dev/jiv/internal/host/codexcloud" // register the codex-cloud adapter
	"jiv.dev/jiv/internal/mcp"
	"jiv.dev/jiv/internal/repo"
	"jiv.dev/jiv/internal/sign"
	"jiv.dev/jiv/internal/verbs"
	"jiv.dev/jiv/internal/verifychain"
)

// verbFlags maps CLI flags to JSON input fields per verb. Positional
// arguments fill `positional` in order; repeatable fields collect lists.
type flagSpec struct {
	field    string
	kind     string // string | list | bool
	fromPos  bool   // may be filled positionally
	listPos  bool   // every remaining positional goes here
	helpText string
}

var verbFlags = map[string][]flagSpec{
	"intend": {
		{"goal", "string", true, false, "the goal text"},
		{"footprint", "list", false, false, "path glob (repeatable)"},
		{"external", "list", false, false, "external system id such as db:orders (repeatable)"},
		{"parent", "string", false, false, "parent intent id"},
		{"lease", "list", false, false, "lease-protected path to lease for this intent (repeatable)"},
		{"renew", "string", false, false, "renew every lease held by this intent id"},
		{"release", "string", false, false, "release every lease held by this intent id"},
		{"break", "string", false, false, "break this lease id (needs --reason and the breakable_by role)"},
		{"reason", "string", false, false, "reason for --break"},
	},
	"adopt": {
		{"host", "string", false, false, "host kind (git-worktree)"},
		{"locator", "string", true, false, "where the attempt lives (worktree path)"},
		{"intent", "string", false, false, "intent id"},
		{"producer", "string", false, false, "producer identity, default agent:<host>/<locator basename>"},
		{"parent", "string", false, false, "parent attempt id (second producer, FR-206)"},
		{"from_claim", "string", false, false, "resume a lost claim's tree (T-53, not in this build)"},
	},
	"claim": {
		{"attempt", "string", true, false, "attempt id"},
		{"rationale", "string", false, false, "producer-supplied rationale text (recorded as an assertion)"},
		{"rationale_file", "string", false, false, "file holding the rationale"},
		{"fulfills", "bool", false, false, "this claim fulfills the intent when admitted"},
		{"stamp", "bool", false, false, "create a commit in the worktree carrying the Jiv-Claim trailer"},
	},
	"verify": {
		{"claims", "list", true, true, "claim ids"},
		{"checks", "list", false, false, "limit to these check ids (repeatable)"},
		{"wait", "bool", false, false, "wait for checks to finish (always true for the shell verifier)"},
		{"timeout", "string", false, false, "per-check timeout such as 10m"},
	},
	"compare": {
		{"claims", "list", true, true, "claim ids"},
		{"entity", "bool", false, false, "entity-level diff where a language adapter exists"},
	},
	"admit": {
		{"claim", "string", true, false, "claim id"},
		{"mode", "string", false, false, "local (forge is a later task)"},
		{"commit", "string", false, false, "stamped commit to admit (default: the attempt worktree's HEAD)"},
	},
	"revoke": {
		{"claim", "string", true, false, "admitted claim id"},
		{"reason", "string", false, false, "why"},
	},
	"why": {
		{"target", "string", true, false, "path:line, commit, or claim id"},
	},
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		usage(stdout)
		return 0
	}
	name := args[0]
	rest := args[1:]
	human := false
	budget := 0
	var jsonIn []byte
	var filtered []string
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "--human":
			human = true
		case a == "--json" && i+1 < len(rest):
			jsonIn = []byte(rest[i+1])
			i++
		case strings.HasPrefix(a, "--json="):
			jsonIn = []byte(strings.TrimPrefix(a, "--json="))
		case a == "--budget" && i+1 < len(rest):
			n, err := strconv.Atoi(rest[i+1])
			if err != nil {
				return fail(stdout, human, errs.New("E_SCHEMA", "--budget takes an integer token count", rest[i+1], "FR-803", "jiv why src/x.py:1 --budget 400"))
			}
			budget = n
			i++
		case strings.HasPrefix(a, "--budget="):
			n, err := strconv.Atoi(strings.TrimPrefix(a, "--budget="))
			if err != nil {
				return fail(stdout, human, errs.New("E_SCHEMA", "--budget takes an integer token count", a, "FR-803", "jiv why src/x.py:1 --budget 400"))
			}
			budget = n
		default:
			filtered = append(filtered, a)
		}
	}
	if name == "init" {
		return runInit(filtered, stdout, human)
	}
	if name == "version" {
		fmt.Fprintln(stdout, `{"jiv":"v0","spec":"draft 0.2","build":"overnight"}`)
		return 0
	}
	if name == "admin" {
		return runAdmin(filtered, stdin, stdout, human)
	}
	if name == "auth" {
		return runAuth(filtered, stdout, stderr, human)
	}
	if name == "forge" {
		return runForge(filtered, stdout, human)
	}
	if name == "verify-chain" {
		return runVerifyChain(filtered, stdout, human)
	}
	if name == "key-export" {
		return runKeyExport(filtered, stdout, human)
	}
	if name == "mcp" {
		return runMCP(filtered, stdin, stdout, stderr, human)
	}
	if !action.IsVerb(name) {
		return fail(stdout, human, errs.New("E_UNKNOWN_VERB", "not a jiv verb", name,
			"jiv has exactly eight verbs: "+strings.Join(action.Names(), ", ")+"; init is the bootstrap command (Article X)", "jiv help"))
	}
	input := map[string]any{}
	if len(jsonIn) == 0 && len(filtered) == 1 && filtered[0] == "-" {
		b, err := io.ReadAll(stdin)
		if err != nil {
			return fail(stdout, human, errs.Internal(err))
		}
		jsonIn, filtered = b, nil
	}
	if len(jsonIn) > 0 {
		dec := json.NewDecoder(bytes.NewReader(jsonIn))
		dec.UseNumber()
		if err := dec.Decode(&input); err != nil {
			return fail(stdout, human, errs.New("E_SCHEMA", "--json is not a JSON object", err.Error(), "verbs take one JSON object (FR-801)", `jiv `+name+` --json '{"...": "..."}'`))
		}
	}
	if err := parseFlags(name, filtered, input); err != nil {
		return fail(stdout, human, err)
	}
	r, err := repo.Open(".")
	if err != nil {
		return fail(stdout, human, err)
	}
	defer r.Close()
	inBytes, _ := json.Marshal(input)
	out, err := verbs.Registry().Invoke(&action.Call{Ctx: context.Background(), Budget: budget, Env: &verbs.Env{Repo: r}}, name, inBytes)
	if err != nil {
		return fail(stdout, human, err)
	}
	emit(stdout, human, out)
	// Exit codes: 0 admit/ok, 3 deny, 4 route, so scripts and CI can branch.
	if name == "admit" {
		var d struct {
			Decision string `json:"decision"`
		}
		_ = json.Unmarshal(out, &d)
		switch d.Decision {
		case "deny":
			return 3
		case "route":
			return 4
		}
	}
	return 0
}

func parseFlags(verb string, args []string, input map[string]any) error {
	specs := verbFlags[verb]
	byName := map[string]flagSpec{}
	for _, s := range specs {
		byName[s.field] = s
		byName[strings.ReplaceAll(s.field, "_", "-")] = s
	}
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			positional = append(positional, a)
			continue
		}
		key, val, hasVal := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		s, ok := byName[key]
		if !ok {
			return errs.New("E_SCHEMA", "unknown flag for "+verb, "--"+key,
				"flags are a closed set per verb (Article VII); run jiv help "+verb, exampleFor(verb))
		}
		switch s.kind {
		case "bool":
			if hasVal {
				input[s.field] = val == "true" || val == "1"
			} else {
				input[s.field] = true
			}
		case "list":
			if !hasVal {
				if i+1 >= len(args) {
					return errs.New("E_SCHEMA", "--"+key+" needs a value", a, "", exampleFor(verb))
				}
				val = args[i+1]
				i++
			}
			cur, _ := input[s.field].([]any)
			input[s.field] = append(cur, val)
		default:
			if !hasVal {
				if i+1 >= len(args) {
					return errs.New("E_SCHEMA", "--"+key+" needs a value", a, "", exampleFor(verb))
				}
				val = args[i+1]
				i++
			}
			input[s.field] = val
		}
	}
	for _, s := range specs {
		if len(positional) == 0 {
			break
		}
		if s.listPos {
			cur, _ := input[s.field].([]any)
			for _, p := range positional {
				cur = append(cur, p)
			}
			input[s.field] = cur
			positional = nil
		} else if s.fromPos {
			if _, set := input[s.field]; !set {
				input[s.field] = positional[0]
				positional = positional[1:]
			}
		}
	}
	if len(positional) > 0 {
		return errs.New("E_SCHEMA", "unexpected positional argument", positional[0], "see jiv help "+verb, exampleFor(verb))
	}
	return nil
}

func exampleFor(verb string) string {
	_, ex, _ := verbs.Registry().Describe(verb)
	return ex
}

// runAdmin is the development/test bootstrap family's CLI entry (like
// init): the conformance suite's seed surface. It is not an agent-facing
// verb — Article X governs the eight-verb action registry, and the admin
// reading is recorded in the suite spec §3 and QUESTIONS.md Q13.
func runAdmin(args []string, stdin io.Reader, stdout io.Writer, human bool) int {
	if len(args) == 0 || args[0] != "append-envelope" {
		return fail(stdout, human, errs.New("E_SCHEMA", "unknown admin command", strings.Join(args, " "),
			"admin is a development/test bootstrap family; it exposes exactly one command, append-envelope, which reads one DSSE envelope from stdin and appends it to the ledger",
			"jiv admin append-envelope < envelope.json"))
	}
	raw := false
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--raw":
			raw = true
		default:
			return fail(stdout, human, errs.New("E_SCHEMA", "unknown flag for admin append-envelope", args[i],
				"append-envelope takes --raw only; the envelope itself arrives on stdin",
				"jiv admin append-envelope [--raw] < envelope.json"))
		}
	}
	r, err := repo.Open(".")
	if err != nil {
		return fail(stdout, human, err)
	}
	defer r.Close()
	envelope, err := io.ReadAll(stdin)
	if err != nil {
		return fail(stdout, human, errs.Internal(err))
	}
	res, err := admin.AppendEnvelope(context.Background(), r, envelope, raw)
	if err != nil {
		return fail(stdout, human, err)
	}
	b, err := json.Marshal(res)
	if err != nil {
		return fail(stdout, human, errs.Internal(err))
	}
	emit(stdout, human, b)
	return 0
}

// runVerifyChain is the offline verifier's CLI entry (WS1.2, NFR-03):
// chain integrity and DSSE signature checks from the ledger file and a
// public key bundle alone. Tooling like init/admin, not a verb — it opens
// no repo, consults no private keystore, and answers outside any repo.
func runVerifyChain(args []string, stdout io.Writer, human bool) int {
	ledgerPath, keysPath := filepath.Join(".jiv", "ledger.db"), ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--ledger":
			if i+1 >= len(args) {
				return fail(stdout, human, errs.New("E_SCHEMA", "--ledger needs a file path", "--ledger",
					"verify-chain takes --ledger <file> and --keys <bundle.json>",
					"jiv verify-chain --ledger .jiv/ledger.db --keys keys.public.json"))
			}
			ledgerPath, i = args[i+1], i+1
		case "--keys":
			if i+1 >= len(args) {
				return fail(stdout, human, errs.New("E_SCHEMA", "--keys needs a bundle path", "--keys",
					"verify-chain takes --ledger <file> and --keys <bundle.json>",
					"jiv verify-chain --ledger .jiv/ledger.db --keys keys.public.json"))
			}
			keysPath, i = args[i+1], i+1
		default:
			return fail(stdout, human, errs.New("E_SCHEMA", "unknown flag for verify-chain", args[i],
				"verify-chain takes --ledger <file> and --keys <bundle.json>; with no --keys it checks the chain only and reports signatures unchecked",
				"jiv verify-chain --ledger .jiv/ledger.db --keys keys.public.json"))
		}
	}
	opts := verifychain.Options{}
	if keysPath != "" {
		keys, err := verifychain.LoadBundle(keysPath)
		if err != nil {
			return fail(stdout, human, err)
		}
		opts.Keys, opts.KeysSource = keys, keysPath
	}
	rep, err := verifychain.Run(context.Background(), ledgerPath, opts)
	if err != nil {
		return fail(stdout, human, err)
	}
	if human {
		fmt.Fprintln(stdout, rep.Text)
		if rep.Error != "" {
			fmt.Fprintf(stdout, "%s: %s\n", rep.Error, rep.Detail)
		}
		for _, pn := range rep.PerNode {
			line := fmt.Sprintf("  seq %-3d %-9s chain %s sig %s", pn.Seq, pn.Kind, pn.Chain, pn.Signatures)
			if len(pn.Signers) > 0 {
				line += " (" + strings.Join(pn.Signers, ", ") + ")"
			}
			if pn.Error != "" {
				line += " — " + pn.Error
			}
			fmt.Fprintln(stdout, line)
		}
		if !rep.OK {
			return 1
		}
		return 0
	}
	b, err := json.Marshal(rep)
	if err != nil {
		return fail(stdout, human, errs.Internal(err))
	}
	emit(stdout, human, b)
	if !rep.OK {
		return 1
	}
	return 0
}

// runKeyExport writes the public half of the keystore: the bundle an
// offline verifier holds. The private halves never leave .jiv/keys.
func runKeyExport(args []string, stdout io.Writer, human bool) int {
	out := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--out":
			if i+1 >= len(args) {
				return fail(stdout, human, errs.New("E_SCHEMA", "--out needs a file path", "--out",
					"key-export takes --out <bundle.json>; without it the bundle prints to stdout",
					"jiv key-export --out keys.public.json"))
			}
			out, i = args[i+1], i+1
		default:
			return fail(stdout, human, errs.New("E_SCHEMA", "unknown flag for key-export", args[i],
				"key-export takes --out <bundle.json>",
				"jiv key-export --out keys.public.json"))
		}
	}
	ks, err := sign.OpenKeystore(filepath.Join(".jiv", "keys"))
	if err != nil {
		return fail(stdout, human, err)
	}
	bundle, err := ks.ExportPublic()
	if err != nil {
		return fail(stdout, human, err)
	}
	b, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return fail(stdout, human, errs.Internal(err))
	}
	b = append(b, '\n')
	if out == "" {
		stdout.Write(b)
		return 0
	}
	if err := os.WriteFile(out, b, 0o644); err != nil {
		return fail(stdout, human, errs.Internal(err))
	}
	summary, _ := json.Marshal(map[string]any{"wrote": out, "identities": len(bundle.Keys)})
	emit(stdout, human, summary)
	return 0
}

func runInit(args []string, stdout io.Writer, human bool) int {
	opts := repo.InitOptions{}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--principal":
			if i+1 < len(args) {
				opts.Principal = args[i+1]
				i++
			}
		case "--durable-ref":
			if i+1 < len(args) {
				opts.DurableRef = args[i+1]
				i++
			}
		case "--sign-policy":
			opts.SignPolicy = true
		case "--conformance":
			opts.Conformance = true
		default:
			return fail(stdout, human, errs.New("E_SCHEMA", "unknown flag for init", args[i], "init takes --principal, --durable-ref, --sign-policy, --conformance", "jiv init"))
		}
	}
	r, out, err := repo.Init(".", opts)
	if err != nil {
		return fail(stdout, human, err)
	}
	defer r.Close()
	b, _ := json.Marshal(out)
	emit(stdout, human, b)
	return 0
}

func fail(w io.Writer, human bool, err error) int {
	e := errs.Wrap(err, "E_INTERNAL", "unexpected failure", "")
	if human {
		fmt.Fprintf(w, "error %s: %s\n", e.Code, e.Message)
		if e.WhatFailed != "" {
			fmt.Fprintf(w, "  what failed: %s\n", e.WhatFailed)
		}
		if e.Why != "" {
			fmt.Fprintf(w, "  why:         %s\n", e.Why)
		}
		if e.Example != "" {
			fmt.Fprintf(w, "  try:         %s\n", e.Example)
		}
	} else {
		fmt.Fprintln(w, string(e.JSON()))
	}
	return 1
}

func emit(w io.Writer, human bool, out []byte) {
	if !human {
		var buf bytes.Buffer
		if json.Indent(&buf, out, "", "  ") == nil {
			out = buf.Bytes()
		}
		fmt.Fprintln(w, string(out))
		return
	}
	var v any
	if err := json.Unmarshal(out, &v); err != nil {
		fmt.Fprintln(w, string(out))
		return
	}
	renderHuman(w, v, 0)
}

// renderHuman prints JSON as an indented key: value listing.
func renderHuman(w io.Writer, v any, depth int) {
	pad := strings.Repeat("  ", depth)
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		// Put the headline fields first.
		first := []string{"text", "decision", "record", "state", "why"}
		ordered := []string{}
		for _, f := range first {
			if _, ok := x[f]; ok {
				ordered = append(ordered, f)
			}
		}
		for _, k := range keys {
			if !contains(ordered, k) {
				ordered = append(ordered, k)
			}
		}
		for _, k := range ordered {
			switch val := x[k].(type) {
			case map[string]any, []any:
				if isEmpty(val) {
					fmt.Fprintf(w, "%s%s: (none)\n", pad, k)
					continue
				}
				fmt.Fprintf(w, "%s%s:\n", pad, k)
				renderHuman(w, val, depth+1)
			default:
				fmt.Fprintf(w, "%s%s: %s\n", pad, k, scalar(val))
			}
		}
	case []any:
		for _, e := range x {
			switch e.(type) {
			case map[string]any, []any:
				fmt.Fprintf(w, "%s-\n", pad)
				renderHuman(w, e, depth+1)
			default:
				fmt.Fprintf(w, "%s- %s\n", pad, scalar(e))
			}
		}
	default:
		fmt.Fprintf(w, "%s%s\n", pad, scalar(v))
	}
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		return len(x) == 0
	case []any:
		return len(x) == 0
	}
	return false
}

func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

// runMCP serves the MCP stdio transport (T-60, FR-804): an MCP client
// launches `jiv mcp` in the repository and speaks JSON-RPC 2.0, one message
// per line. mcp is a transport surface like forge — not an agent-facing
// verb (Article X); it projects the action registry, adding nothing
// (Article VI parity).
func runMCP(args []string, stdin io.Reader, stdout, stderr io.Writer, human bool) int {
	if len(args) > 0 {
		return fail(stdout, human, errs.New("E_SCHEMA", "mcp takes no arguments; it serves the repository in the working directory", strings.Join(args, " "),
			"an MCP client launches `jiv mcp` with no arguments and speaks JSON-RPC 2.0 on stdin/stdout (FR-804)",
			"jiv mcp"))
	}
	if err := mcp.Serve(context.Background(), stdin, stdout); err != nil {
		return fail(stdout, human, errs.Internal(err))
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "jiv: a claim ledger and admission gate for code written by agents (spec v0 draft 0.2)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  jiv init [--principal id] [--durable-ref ref] [--sign-policy] [--conformance]   bootstrap .jiv/ (creates no ledger nodes)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Eight verbs. Each takes flags or --json '{...}' (or '-' to read stdin), emits JSON, and accepts --human and --budget <tokens>.")
	for _, name := range action.Names() {
		summary, example, _ := verbs.Registry().Describe(name)
		fmt.Fprintf(w, "\n  jiv %-8s %s\n", name, summary)
		fmt.Fprintf(w, "           e.g. %s\n", example)
		for _, s := range verbFlags[name] {
			fmt.Fprintf(w, "           --%-15s %s\n", strings.ReplaceAll(s.field, "_", "-"), s.helpText)
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Admin (a development/test bootstrap family like init — not an agent-facing verb; refuses outside a repo created with `jiv init --conformance`; see README, Conformance seeding, and QUESTIONS.md Q13):")
	fmt.Fprintln(w, "  jiv admin append-envelope [--raw]   append one DSSE envelope read from stdin and print its derived node id; --raw appends without node validation (invalid stored states)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Auth (a bootstrap family like init — not an agent-facing verb; FR-301, contracts/identity/tokens.md):")
	fmt.Fprintln(w, "  jiv auth login --issuer <url> --agent <id> --scope '<[{verb,path}]>'")
	fmt.Fprintln(w, "        exchange your OIDC session (browser loopback with PKCE, or --id-token for headless) for a scoped, signed agent token")
	fmt.Fprintln(w, "        --agent agent:claude-code/run-1  --scope '[{\"verb\":\"intend\",\"path\":\"src/**\"}]'")
	fmt.Fprintln(w, "        --id-token <jwt> for headless runs; --client-id, --scope-file, --timeout optional; the token lands at .jiv/token (git-ignored, 0600)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Forge (setup and audit tooling — not an agent-facing verb; speaks the forge's REST API, never live in tests):")
	fmt.Fprintln(w, "  jiv forge protect --repo owner/name --branch main [--context jiv/claim] [--strict] [--enforce-admins] [--forge-url URL] [--token-env NAME]")
	fmt.Fprintln(w, "                                     converge branch protection onto requiring the jiv check run (additive, tighten-only; idempotent)")
	fmt.Fprintln(w, "  jiv forge scan [--durable-ref refs/heads/main] [--since sha]")
	fmt.Fprintln(w, "                                     classify the durable line (SC-05); exits 3 when merges lack trailer'd admitted claims")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Offline verification (tooling like init/admin, not verbs — NFR-03: the chain and every signature check with public data alone, here or on any machine):")
	fmt.Fprintln(w, "  jiv key-export [--out bundle.json]  write the public half of .jiv/keys — identities, issuers, public keys, never private material; without --out the bundle prints to stdout")
	fmt.Fprintln(w, "  jiv verify-chain [--ledger f] [--keys bundle.json]  walk the ledger's hash chain offline; with --keys, check every node's DSSE signatures against the bundle's public keys; exit 1 on the first bad sequence or signature")
	fmt.Fprintln(w, "MCP (a transport surface like forge — not an agent-facing verb; an MCP client launches jiv and speaks JSON-RPC 2.0 over stdio, FR-804):")
	fmt.Fprintln(w, "  jiv mcp   serve the eight verbs as MCP tools: one tool per verb, schemas and descriptions derived from the action registry, tool results byte-identical to the CLI's JSON")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Environment (contract, honored by every verb and the admin family):")
	fmt.Fprintln(w, "  JIV_NOW=RFC3339       pins the clock, making TTL/expiry runs reproducible")
	fmt.Fprintln(w, "  JIV_PRINCIPAL=id      overrides the acting principal for this invocation")
	fmt.Fprintln(w, "  JIV_TOKEN=<envelope>  presents a token (env form of .jiv/token); every write is then authorized against it")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Exit codes: 0 ok or admitted, 1 error (JSON error object on stdout), 3 denied, 4 routed to a person.")
}
