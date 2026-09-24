// The migration set's own invariants (WS6.3): both dialect directories
// carry an identical set of version numbers, Current is the maximum of
// them, and the baseline migration is byte-level idempotent DDL — it must
// be applicable to a pre-migration ledger without altering a single row
// (Article V: no update or delete on ledger rows).
package migrations

import (
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// dirVersionNumbers parses the version number out of every SQL migration
// file in the named dialect directory of the embedded FS.
func dirVersionNumbers(t *testing.T, dir string) []int64 {
	t.Helper()
	entries, err := fs.ReadDir(embedded, dir)
	if err != nil {
		t.Fatalf("read %s migrations: %v", dir, err)
	}
	var out []int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		v, err := goose.NumericComponent(e.Name())
		if err != nil {
			t.Fatalf("%s/%s: %v", dir, e.Name(), err)
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

func TestDialectsInLockstep(t *testing.T) {
	sqliteVersions := dirVersionNumbers(t, "sqlite")
	pgVersions := dirVersionNumbers(t, "postgres")
	if len(sqliteVersions) == 0 {
		t.Fatal("no sqlite migrations found")
	}
	if !slices.Equal(sqliteVersions, pgVersions) {
		t.Fatalf("sqlite and postgres migration versions diverge: sqlite %v, postgres %v", sqliteVersions, pgVersions)
	}
	if Current != sqliteVersions[len(sqliteVersions)-1] {
		t.Fatalf("Current is %d, want the maximum migration version %d", Current, sqliteVersions[len(sqliteVersions)-1])
	}
}

// TestBaselineIsIdempotentDDL rejects a baseline that drops or mutates
// existing rows: every statement in the 001 baseline must be a no-op on a
// ledger that already carries the pre-migration schema with data (the
// without-data-loss guarantee is proven end to end by the backend tests,
// which apply the baseline to seeded legacy ledgers).
func TestBaselineIsIdempotentDDL(t *testing.T) {
	for _, dir := range []string{"sqlite", "postgres"} {
		b, err := fs.ReadFile(embedded, dir+"/001_baseline.sql")
		if err != nil {
			t.Fatalf("read %s baseline: %v", dir, err)
		}
		sqlText := string(b)
		if !strings.Contains(sqlText, "CREATE TABLE IF NOT EXISTS nodes") ||
			!strings.Contains(sqlText, "CREATE TABLE IF NOT EXISTS head") {
			t.Errorf("%s baseline: tables are not created with IF NOT EXISTS — re-running the baseline on a pre-migration ledger would fail or alter it", dir)
		}
		// Scan only executable, non-guard statements: the append-only
		// guards (StatementBegin/End trigger blocks) legitimately mention
		// UPDATE and DELETE — they are what forbids them — and comment
		// lines are prose, not DDL (Article V scan).
		var kept []string
		inGuard := false
		for _, line := range strings.Split(sqlText, "\n") {
			trimmed := strings.TrimSpace(line)
			switch trimmed {
			case "-- +goose StatementBegin":
				inGuard = true
				continue
			case "-- +goose StatementEnd":
				inGuard = false
				continue
			}
			if inGuard || strings.HasPrefix(trimmed, "--") || trimmed == "" {
				continue
			}
			kept = append(kept, line)
		}
		for _, forbidden := range []string{"DROP ", "DELETE ", "TRUNCATE ", "UPDATE "} {
			if strings.Contains(strings.Join(kept, "\n"), forbidden) {
				t.Errorf("%s baseline: a baseline migration must never %s (Article V: no update or delete on ledger rows)", dir, forbidden)
			}
		}
	}
}
