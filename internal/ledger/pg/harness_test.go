// Test harness for the Postgres ledger battery (T-40). One embedded
// Postgres cluster serves the whole test binary; tests isolate per case
// with tenant schemas, dropped on cleanup.
//
// Set JIV_PG_DSN to run against a real server instead (a URL-form owner
// DSN); the harness then derives the restricted app-role DSN from it.
package pg_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/ledger/pg"
)

const (
	appRole      = "jiv_app"
	appPassword  = "jiv_app"
	testDatabase = "jivtest"
)

var (
	adminDSN string // owner: provisions schemas, tampers for corruption tests
	appDSN   string // restricted runtime role the store connects as
)

func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) (code int) {
	if dsn := os.Getenv("JIV_PG_DSN"); dsn != "" {
		adminDSN = dsn
		d, err := appRoleDSN(dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "JIV_PG_DSN: %v\n", err)
			return 1
		}
		appDSN = d
		if err := ensureAppRole(context.Background()); err != nil {
			fmt.Fprintf(os.Stderr, "app role: %v\n", err)
			return 1
		}
		return m.Run()
	}

	port := freePort()
	dir, err := os.MkdirTemp("", "jiv-pg-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	db := embeddedpostgres.NewDatabase(
		embeddedpostgres.DefaultConfig().
			Version(embeddedpostgres.V17).
			Port(uint32(port)).
			Username("postgres").
			Password("postgres").
			Database(testDatabase).
			DataPath(filepath.Join(dir, "data")).
			RuntimePath(filepath.Join(dir, "runtime")).
			Logger(os.Stderr),
	)
	if err := db.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "embedded postgres: %v\n", err)
		return 1
	}
	defer db.Stop()
	adminDSN = fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/%s?sslmode=disable", port, testDatabase)
	appDSN = fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", appRole, appPassword, port, testDatabase)
	if err := ensureAppRole(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "app role: %v\n", err)
		return 1
	}
	return m.Run()
}

// ensureAppRole creates the restricted runtime role once per cluster
// (roles are cluster-wide; tenant scoping happens per schema in Provision).
func ensureAppRole(ctx context.Context) error {
	db := adminConn()
	defer db.Close()
	_, err := db.ExecContext(ctx, `DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '`+appRole+`') THEN
    CREATE ROLE `+appRole+` LOGIN PASSWORD '`+appPassword+`';
  END IF;
END $$`)
	return err
}

// appRoleDSN swaps the URL credentials for the app role. Requires a
// postgres:// URL so the restricted role is unambiguous.
func appRoleDSN(owner string) (string, error) {
	u, err := url.Parse(owner)
	if err != nil {
		return "", err
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return "", fmt.Errorf("JIV_PG_DSN must be a postgres:// URL, got scheme %q", u.Scheme)
	}
	u.User = url.UserPassword(appRole, appPassword)
	return u.String(), nil
}

func freePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// adminConn is the owner connection, used for provisioning and tampering.
func adminConn() *sql.DB {
	cfg, err := pgx.ParseConfig(adminDSN)
	if err != nil {
		panic(err)
	}
	return sql.OpenDB(stdlib.GetConnector(*cfg))
}

// randSchema names a fresh tenant schema per test.
func randSchema(t *testing.T) string {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "t_" + hex.EncodeToString(b)
}

func dropSchema(schema string) {
	db := adminConn()
	defer db.Close()
	_, _ = db.Exec(`DROP SCHEMA IF EXISTS ` + schema + ` CASCADE`)
}

func provisionSchema(t *testing.T, schema string) {
	t.Helper()
	if err := pg.Provision(context.Background(), adminDSN, schema, appRole); err != nil {
		t.Fatalf("provision %s: %v", schema, err)
	}
	t.Cleanup(func() { dropSchema(schema) })
}

func openStore(t *testing.T, schema string) ledger.Store {
	t.Helper()
	s, err := pg.Open(context.Background(), appDSN, schema)
	if err != nil {
		t.Fatalf("open %s: %v", schema, err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// tamper alters ledger rows as the table owner, bypassing the append-only
// triggers the way a process with raw database access would (the threat
// NFR-02's corruption refusal exists for).
func tamper(t *testing.T, schema, query string) {
	t.Helper()
	ctx := context.Background()
	db := adminConn()
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, query); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}
