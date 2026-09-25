package httpserver_test

// The container's boot path (T-40): the server runs over the Postgres
// store, and a write made through the HTTP boundary is visible to an
// independent connection — the WS6.2/WS6.4 integration at one seam.

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"jiv.dev/jiv/internal/httpserver"
	"jiv.dev/jiv/internal/ledger/pg"
	"jiv.dev/jiv/internal/repo"
)

func TestPostgresBackedServer(t *testing.T) {
	if testing.Short() {
		t.Skip("embedded postgres")
	}
	ctx := context.Background()
	port := freePort(t)
	dir, err := os.MkdirTemp("", "jiv-http-pg-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir) //nolint:errcheck // test cleanup
	db := embeddedpostgres.NewDatabase(
		embeddedpostgres.DefaultConfig().
			Version(embeddedpostgres.V17).
			Port(uint32(port)).
			Username("postgres").
			Password("postgres").
			Database("jivtest").
			DataPath(filepath.Join(dir, "data")).
			RuntimePath(filepath.Join(dir, "runtime")).
			Logger(os.Stderr),
	)
	if err := db.Start(); err != nil {
		t.Fatalf("embedded postgres: %v", err)
	}
	defer db.Stop() //nolint:errcheck // test cleanup
	dsn := fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/jivtest?sslmode=disable", port)

	// Mirror the pg harness: the app role exists once per cluster (operator
	// step), provisioning runs as the owner, the server connects as the
	// restricted role.
	const appRole = "jiv_app"
	if err := ensureAppRole(dsn, appRole); err != nil {
		t.Fatalf("app role: %v", err)
	}
	const schema = "tenant_http"
	if err := pg.Provision(ctx, dsn, schema, appRole); err != nil {
		t.Fatalf("provision: %v", err)
	}
	appDSN := fmt.Sprintf("postgres://%s:jiv_app@127.0.0.1:%d/jivtest?sslmode=disable", appRole, port)
	store, err := pg.Open(ctx, appDSN, schema)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close() //nolint:errcheck // test cleanup

	f := newFixture(t, httpserver.Options{Store: store, RequireAuth: true})
	code, out := f.post("/v0/intend", map[string]any{"goal": "pg-backed serve", "footprint": []string{"src/parser/**"}})
	if code != http.StatusOK {
		t.Fatalf("intend over postgres: %d %v", code, out)
	}

	// Readiness probes the live store.
	resp, err := http.Get(f.url + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // read path
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("readyz over postgres: %d", resp.StatusCode)
	}

	// An independent connection sees the write that arrived over HTTP.
	store2, pgErr := pg.Open(ctx, appDSN, schema)
	if pgErr != nil {
		t.Fatal(pgErr)
	}
	defer store2.Close() //nolint:errcheck // test cleanup
	r, err := repo.OpenWithStore(f.dir, store2)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close() //nolint:errcheck // test cleanup
	head, err := r.Graph.Head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if head == "" {
		t.Fatal("postgres ledger is empty after a served write")
	}
}

// ensureAppRole mirrors the pg harness's one-time role creation (roles
// are cluster-wide; tenant scoping happens per schema in Provision).
func ensureAppRole(adminDSN, role string) error {
	cfg, err := pgx.ParseConfig(adminDSN)
	if err != nil {
		return err
	}
	db := sql.OpenDB(stdlib.GetConnector(*cfg))
	defer db.Close() //nolint:errcheck // test helper
	var exists bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)`, role).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = db.Exec(fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s'`, role, role))
	return err
}

// freePort mirrors the pg harness's port pick.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close() //nolint:errcheck // test cleanup
	return l.Addr().(*net.TCPAddr).Port
}
