// serve starts the jiv HTTP server (WS6.4): local single-user mode by
// default, the hosted container's core when JIV_DATABASE_URL is set. It is
// a bootstrap command, not a verb (Article X) — the served surfaces are
// exactly the frozen contract's.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/httpserver"
	"jiv.dev/jiv/internal/ledger/pg"
)

const defaultServeAddr = "127.0.0.1:8080"

func runServe(args []string, stdout, stderr io.Writer, human bool) int {
	addr, dir, err := serveConfig(args)
	if err != nil {
		return fail(stdout, human, err)
	}

	opts := httpserver.Options{RequireAuth: os.Getenv("JIV_REQUIRE_AUTH") == "1"}
	ledgerKind := "sqlite (.jiv/ledger.db)"
	if dsn := os.Getenv("JIV_DATABASE_URL"); dsn != "" {
		ctx := context.Background()
		schema := os.Getenv("JIV_DATABASE_SCHEMA")
		if schema == "" {
			schema = "jiv"
		}
		if os.Getenv("JIV_SKIP_PROVISION") != "1" {
			if perr := pg.Provision(ctx, dsn, schema, "jiv_app"); perr != nil {
				return fail(stdout, human, errs.Wrap(perr, "E_LEDGER_SETUP",
					"provisioning the Postgres ledger failed",
					"grant the DSN's role ownership of the schema, or run provisioning out of band and set JIV_SKIP_PROVISION=1"))
			}
		}
		store, oerr := pg.Open(ctx, dsn, schema)
		if oerr != nil {
			return fail(stdout, human, errs.Wrap(oerr, "E_LEDGER_SETUP",
				"the Postgres ledger is unreachable", "check JIV_DATABASE_URL and that the database accepts connections"))
		}
		defer store.Close() //nolint:errcheck // shutdown path
		opts.Store = store
		ledgerKind = "postgres (schema " + schema + ")"
	}

	srv, err := httpserver.New(dir, opts)
	if err != nil {
		return fail(stdout, human, err)
	}
	defer srv.Close() //nolint:errcheck // shutdown path

	httpSrv := &http.Server{Addr: addr, Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}()
	fmt.Fprintf(stderr, "jiv serving %s over %s (auth %s)\n", addr, ledgerKind,
		map[bool]string{true: "required", false: "local"}[opts.RequireAuth])
	if lerr := httpSrv.ListenAndServe(); lerr != nil && !errors.Is(lerr, http.ErrServerClosed) {
		return fail(stdout, human, errs.Wrap(lerr, "E_INTERNAL", "the server stopped unexpectedly", "check that the address is free and not already bound"))
	}
	return 0
}

// serveConfig reads the serve command's two settings: the listen address
// (--addr or JIV_ADDR) and the repository to serve (--dir or the working
// directory).
func serveConfig(args []string) (addr, dir string, err error) {
	addr, dir = defaultServeAddr, "."
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--addr" && i+1 < len(args):
			addr, i = args[i+1], i+1
		case len(args[i]) > 7 && args[i][:7] == "--addr=":
			addr = args[i][7:]
		case args[i] == "--dir" && i+1 < len(args):
			dir, i = args[i+1], i+1
		case len(args[i]) > 6 && args[i][:6] == "--dir=":
			dir = args[i][6:]
		default:
			return "", "", errs.New("E_SCHEMA", "serve takes --addr and --dir", args[i], "",
				"jiv serve --addr 127.0.0.1:8080 --dir /path/to/repo")
		}
	}
	if env := os.Getenv("JIV_ADDR"); env != "" && addr == defaultServeAddr {
		addr = env
	}
	return addr, dir, nil
}
