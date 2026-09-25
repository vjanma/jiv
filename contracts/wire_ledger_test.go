// Wire-ledger contract parity (WS1.4, contracts-v0.5): contracts/wire/ledger.md
// is a projection of live code — internal/graph/invariants.go, graph.go's single
// append path, and the ledger backends. This test is the freeze gate for that
// file and fails on drift in either direction: prose that names something the
// code no longer does, and code that changes the wire without a contract
// revision. Philosophy per contracts/README.md ("parity is checked against live
// code, not snapshots").
//
// Assertions, in the order the file states them:
//
//   - header: version contracts-v0.5, owner WS1, the named consumers, change log;
//   - the wire set: node kinds and the closed edge-relation set, extracted from
//     checkInvariants (the single write path) and compared with the prose block;
//   - D-19: the settled decision (serialize-writers) names mechanisms that are
//     still in the code — the pg advisory lock, SQLite's write lock, the
//     invariant reads outside the append transaction, the in-transaction
//     prev==head arbitration, and the -race proof test;
//   - G-1..G-8: every prose row quotes requirements.yaml verbatim and anchors to
//     source files that contain the named enforcement points and error codes;
//   - tenant scoping (NFR-05): schema-per-tenant mechanisms exist in the pg backend;
//   - local→shared push: spec-anchored rules whose guards exist, with a
//     bidirectional drift trap on the NOT IMPLEMENTED status (WS6.6).
package contracts

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const wireLedgerPath = "contracts/wire/ledger.md"

// wireSection returns the body of a "## heading" section (up to the next "## ").
func wireSection(t *testing.T, prose, heading string) string {
	t.Helper()
	marker := "## " + heading
	idx := strings.Index(prose, marker)
	if idx < 0 {
		t.Fatalf("contracts/wire/ledger.md: no section %q", heading)
	}
	rest := prose[idx+len(marker):]
	if next := strings.Index(rest, "\n## "); next >= 0 {
		rest = rest[:next]
	}
	return rest
}

// wireKV parses "- key: value" bullet lines from a section.
func wireKV(t *testing.T, section string) map[string]string {
	t.Helper()
	out := map[string]string{}
	re := regexp.MustCompile(`(?m)^\s*- ([a-z0-9-]+): (.*)$`)
	for _, m := range re.FindAllStringSubmatch(section, -1) {
		out[m[1]] = strings.TrimSpace(m[2])
	}
	return out
}

// wirePlain collapses whitespace for comparisons.
func wirePlain(s string) string { return strings.Join(strings.Fields(s), " ") }

// wireCode strips markdown code markup so prose needles can be matched against
// Go source text.
func wireCode(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), "`", "") }

// wireFencedYAML returns the first ```yaml fenced block of a section.
func wireFencedYAML(t *testing.T, section string) string {
	t.Helper()
	open := strings.Index(section, "```yaml")
	if open < 0 {
		t.Fatalf("no ```yaml fenced block in section")
	}
	rest := section[open+len("```yaml"):]
	close_ := strings.Index(rest, "```")
	if close_ < 0 {
		t.Fatalf("unterminated ```yaml fenced block")
	}
	return rest[:close_]
}

func wireCompareSets(t *testing.T, what string, prose, code map[string]bool) {
	t.Helper()
	var missing, extra []string
	for k := range code {
		if !prose[k] {
			missing = append(missing, k)
		}
	}
	for k := range prose {
		if !code[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Errorf("wire set %s drifted: in code but not prose %v; in prose but not code %v", what, missing, extra)
	}
}

// wireRequirementQuotes walks requirements.yaml and returns the verbatim spec
// quote for every G-1..G-8 id.
func wireRequirementQuotes(t *testing.T) map[string]string {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(mustRead(t, "requirements.yaml")), &doc); err != nil {
		t.Fatalf("requirements.yaml: %v", err)
	}
	quotes := map[string]string{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			if id, _ := x["id"].(string); len(id) == 3 && strings.HasPrefix(id, "G-") {
				if q, _ := x["quote"].(string); q != "" {
					quotes[id] = wirePlain(q)
				}
			}
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(doc)
	return quotes
}

// wireGoSources concatenates non-test Go files under dir (drift trap for the
// push section's NOT IMPLEMENTED status).
func wireGoSources(t *testing.T, dirs ...string) string {
	t.Helper()
	root := repoRoot(t)
	var b strings.Builder
	for _, dir := range dirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			b.Write(src)
			b.WriteString("\n")
			return nil
		})
		if err != nil {
			t.Fatalf("walking %s: %v", dir, err)
		}
	}
	return b.String()
}

func TestWireLedgerContractParity(t *testing.T) {
	prose := mustRead(t, wireLedgerPath)

	// 1. Header: the freeze procedure's identity block (version, owner,
	// consumers, change log) — mirrors identity/tokens.md's format.
	for _, want := range []string{
		"**Version:** `contracts-v0.5`",
		"**Owner:** WS1",
		"**Consumers:** WS6, WS7, WS9, WS10",
		"- `contracts-v0.5` —",
	} {
		if !strings.Contains(prose, want) {
			t.Errorf("header: contracts/wire/ledger.md must carry %q", want)
		}
	}

	// 2. The wire set: node kinds and edge relations extracted from the single
	// write path (checkInvariants in internal/graph/invariants.go).
	invSrc := mustRead(t, "internal/graph/invariants.go")
	codeKinds, codeRels := map[string]bool{}, map[string]bool{}
	for _, m := range regexp.MustCompile(`case "([a-z-]+)":`).FindAllStringSubmatch(invSrc, -1) {
		codeKinds[m[1]] = true
	}
	for _, re := range []*regexp.Regexp{
		regexp.MustCompile(`add\("([a-z_]+)"`),                      // direct edge adds
		regexp.MustCompile(`\[\]string\{"([a-z_]+)", "([a-z_]+)"\}`), // rel loops (supersedes/reverts): two groups
		regexp.MustCompile(`edge\{[^,]+, "([a-z_]+)"`),              // symmetric inserts
	} {
		for _, m := range re.FindAllStringSubmatch(invSrc, -1) {
			for _, g := range m[1:] {
				if g != "" {
					codeRels[g] = true
				}
			}
		}
	}
	var ws struct {
		NodeKinds     []string `yaml:"node-kinds"`
		EdgeRelations []string `yaml:"edge-relations"`
	}
	if err := yaml.Unmarshal([]byte(wireFencedYAML(t, wireSection(t, prose, "The wire set"))), &ws); err != nil {
		t.Fatalf("wire set block: %v", err)
	}
	proseKinds, proseRels := map[string]bool{}, map[string]bool{}
	for _, k := range ws.NodeKinds {
		proseKinds[k] = true
	}
	for _, r := range ws.EdgeRelations {
		proseRels[r] = true
	}
	wireCompareSets(t, "node kinds", proseKinds, codeKinds)
	wireCompareSets(t, "edge relations", proseRels, codeRels)

	// 3. D-19 — the settled decision must name what merged code does, and the
	// code must still do it.
	d19 := wireKV(t, wireSection(t, prose, "D-19 — invariants and the append transaction (settled)"))
	if d19["decision"] != "serialize-writers" {
		t.Errorf("D-19 decision = %q, want serialize-writers", d19["decision"])
	}
	if !strings.Contains(d19["evaluation-point"], "outside the append transaction") {
		t.Errorf("D-19 evaluation-point must state invariant reads run outside the append transaction, got %q", d19["evaluation-point"])
	}
	graphSrc := mustRead(t, "internal/graph/graph.go")
	checkIdx := strings.Index(graphSrc, "g.checkInvariants(ctx, n)")
	appendIdx := strings.Index(graphSrc, "g.store.Append(ctx")
	if checkIdx < 0 || appendIdx < 0 {
		t.Fatalf("graph.go: append-path needles missing (checkInvariants %d, store.Append %d)", checkIdx, appendIdx)
	}
	if checkIdx > appendIdx {
		t.Errorf("D-19 evaluation-point drift: checkInvariants no longer runs before store.Append in graph.Append")
	}
	pgSrc := mustRead(t, "internal/ledger/pg/pg.go") + mustRead(t, "internal/ledger/pg/driver.go")
	if !strings.Contains(pgSrc, "pg_advisory_xact_lock") || !strings.Contains(d19["mechanism-pg"], "pg_advisory_xact_lock") {
		t.Errorf("D-19 mechanism-pg: prose and internal/ledger/pg must both name pg_advisory_xact_lock")
	}
	lockIdx, prevIdx := strings.Index(pgSrc, "pg_advisory_xact_lock"), strings.Index(pgSrc, "ErrPrevNotHead")
	if lockIdx < 0 || prevIdx < 0 || lockIdx > prevIdx {
		t.Errorf("D-19 arbitration: the prev==head re-check (ErrPrevNotHead) must hold inside the advisory-locked transaction in the pg backend")
	}
	if !strings.Contains(d19["arbitration"], "E_CHAIN_BROKEN") {
		t.Errorf("D-19 arbitration must name E_CHAIN_BROKEN, got %q", d19["arbitration"])
	}
	sqlSrc := mustRead(t, "internal/ledger/sqlite.go")
	if !strings.Contains(sqlSrc, "serializes concurrent appends") || !strings.Contains(d19["mechanism-sqlite"], "SQLite") {
		t.Errorf("D-19 mechanism-sqlite: prose and internal/ledger/sqlite.go must both state the write-lock serialization")
	}
	pgTestSrc := mustRead(t, "internal/ledger/pg/pg_test.go")
	if !strings.Contains(d19["proof"], "TestConcurrentWritersChainIntegrity") || !strings.Contains(pgTestSrc, "func TestConcurrentWritersChainIntegrity") {
		t.Errorf("D-19 proof: prose and internal/ledger/pg/pg_test.go must both name TestConcurrentWritersChainIntegrity")
	}

	// 4. G-1..G-8 — every prose row quotes requirements.yaml verbatim and
	// anchors to source that contains the enforcement points it names.
	reqQuotes := wireRequirementQuotes(t)
	gSection := wireSection(t, prose, "Graph invariants (G-1..G-8)")
	rowRe := regexp.MustCompile(`^\| (G-[1-8]) \|`)
	rows := 0
	for _, line := range strings.Split(gSection, "\n") {
		line = strings.TrimSpace(line)
		if !rowRe.MatchString(line) {
			continue
		}
		rows++
		id := rowRe.FindStringSubmatch(line)[1]
		cells := strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "| "), " |"), "|")
		if len(cells) < 4 {
			t.Fatalf("%s row: want 4+ cells (quote, enforced-in, must-contain, notes), got %d", id, len(cells))
		}
		quote, enforced, needles := wireCode(cells[1]), wireCode(cells[2]), wireCode(cells[3])
		if want := reqQuotes[id]; want == "" {
			t.Fatalf("requirements.yaml has no quote for %s", id)
		} else if wirePlain(quote) != want {
			t.Errorf("%s quote drift: prose %q != requirements.yaml %q", id, wirePlain(quote), want)
		}
		src, err := os.ReadFile(filepath.Join(repoRoot(t), enforced))
		if err != nil {
			t.Errorf("%s anchor: %v", id, err)
			continue
		}
		for _, needle := range strings.Fields(needles) {
			if !strings.Contains(string(src), needle) {
				t.Errorf("%s anchor: %s does not contain enforcement point %q", id, enforced, needle)
			}
		}
	}
	if rows != 8 {
		t.Fatalf("G-table: want 8 rows (G-1..G-8), got %d", rows)
	}

	// 5. Tenant scoping (NFR-05) — the schema-per-tenant mechanisms must exist
	// in the pg backend and be named by the prose.
	ten := wireKV(t, wireSection(t, prose, "Tenant scoping (NFR-05)"))
	if !strings.Contains(ten["ledger-scope"], "one schema per tenant") {
		t.Errorf("tenant ledger-scope must state one schema per tenant, got %q", ten["ledger-scope"])
	}
	if !strings.Contains(pgSrc, "func Provision(") {
		t.Errorf("tenant scoping: internal/ledger/pg must expose Provision (tenant schema + role creation)")
	}
	if !strings.Contains(ten["runtime-isolation"], "search_path") || !strings.Contains(pgSrc, "search_path") {
		t.Errorf("tenant runtime-isolation: prose and internal/ledger/pg must both name search_path pinning")
	}
	if !strings.Contains(ten["schema-identifier"], "validIdent") || !strings.Contains(pgSrc, "validIdent") {
		t.Errorf("tenant schema-identifier: prose and internal/ledger/pg must both name validIdent (fail-closed identifier validation)")
	}
	if !strings.Contains(ten["evidence-addressing"], "T-35") {
		t.Errorf("tenant evidence-addressing must mark NFR-05's encrypted-evidence half as T-35 (not implemented), got %q", ten["evidence-addressing"])
	}
	if !strings.Contains(pgTestSrc, "TestSchemaPerTenantIsolation") {
		t.Errorf("tenant scoping proof: internal/ledger/pg/pg_test.go must carry TestSchemaPerTenantIsolation")
	}

	// 6. Local → shared push — spec-anchored rules whose guards exist, with a
	// bidirectional drift trap on the NOT IMPLEMENTED status.
	push := wireKV(t, wireSection(t, prose, "Local → shared push (Storage section)"))
	if !strings.Contains(push["status"], "NOT IMPLEMENTED") || !strings.Contains(push["status"], "WS6.6") {
		t.Errorf("push status must read NOT IMPLEMENTED (WS6.6) while no push exists, got %q", push["status"])
	}
	if !strings.Contains(push["conflicting-prev"], "E_CHAIN_BROKEN") {
		t.Errorf("push conflicting-prev must name E_CHAIN_BROKEN, got %q", push["conflicting-prev"])
	}
	ledgerSrc := mustRead(t, "internal/ledger/ledger.go")
	if !strings.Contains(push["idempotent-retry"], "E_DUPLICATE_NODE") || !strings.Contains(ledgerSrc, "E_DUPLICATE_NODE") {
		t.Errorf("push idempotent-retry: prose and internal/ledger/ledger.go must both name E_DUPLICATE_NODE")
	}
	if m := regexp.MustCompile(`func Push\(|\) Push\(`).FindString(wireGoSources(t, "internal/ledger", "internal/graph")); m != "" && strings.Contains(push["status"], "NOT IMPLEMENTED") {
		t.Errorf("push drift: a Push implementation now exists in internal/ledger or internal/graph but contracts/wire/ledger.md still says NOT IMPLEMENTED (WS6.6) — revise the contract per contracts/README.md")
	}
}
