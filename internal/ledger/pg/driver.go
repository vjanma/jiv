// The database/sql connector that bridges jiv's dialect-neutral SQL
// ('?' placeholders, unqualified table names in the tenant schema) to the
// Postgres wire protocol (D-31).
package pg

import (
	"context"
	"database/sql/driver"
	"strconv"
	"strings"

	"jiv.dev/jiv/internal/errs"
)

// rewrite converts the dialect-neutral '?' placeholders to the '$n' form
// Postgres requires. It passes over single-quoted string literals (with
// ” escapes); jiv's SQL never puts '?' in a literal, an operator, or a
// dollar-quoted body.
func rewrite(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 8)
	inString := false
	next := 1
	for _, r := range query {
		switch {
		case r == '\'':
			inString = !inString
			b.WriteRune(r)
		case r == '?' && !inString:
			b.WriteString("$")
			b.WriteString(strconv.Itoa(next))
			next++
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

type rewriteConnector struct {
	inner  driver.Connector
	schema string
}

func (c rewriteConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if c.schema != "" {
		if err := setSearchPath(ctx, conn, c.schema); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return rewriteConn{Conn: conn}, nil
}

func (c rewriteConnector) Driver() driver.Driver { return c.inner.Driver() }

func setSearchPath(ctx context.Context, conn driver.Conn, schema string) error {
	q := `SET search_path TO ` + schema
	if ex, ok := conn.(driver.ExecerContext); ok {
		_, err := ex.ExecContext(ctx, q, nil)
		if err != nil {
			return errs.Internal(err)
		}
		return nil
	}
	st, err := conn.Prepare(q)
	if err != nil {
		return errs.Internal(err)
	}
	defer st.Close()
	if _, err := st.Exec(nil); err != nil {
		return errs.Internal(err)
	}
	return nil
}

// rewriteConn rewrites every statement handed to Postgres. Optional
// interfaces that matter (context prepare/exec/query, begin-tx) are
// forwarded; the returned statements and transactions carry no SQL, so
// they need no wrapping.
type rewriteConn struct {
	driver.Conn
}

func (c rewriteConn) Prepare(query string) (driver.Stmt, error) {
	return c.Conn.Prepare(rewrite(query))
}

func (c rewriteConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if pc, ok := c.Conn.(driver.ConnPrepareContext); ok {
		return pc.PrepareContext(ctx, rewrite(query))
	}
	return c.Prepare(query)
}

func (c rewriteConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if ex, ok := c.Conn.(driver.ExecerContext); ok {
		return ex.ExecContext(ctx, rewrite(query), args)
	}
	st, err := c.Prepare(query)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	return st.Exec(namedValues(args))
}

func (c rewriteConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if qx, ok := c.Conn.(driver.QueryerContext); ok {
		return qx.QueryContext(ctx, rewrite(query), args)
	}
	st, err := c.Prepare(query)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	return st.Query(namedValues(args))
}

// namedValues converts context-driver arguments to the plain form the
// legacy prepared-statement paths take.
func namedValues(args []driver.NamedValue) []driver.Value {
	vals := make([]driver.Value, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	return vals
}

func (c rewriteConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if bt, ok := c.Conn.(driver.ConnBeginTx); ok {
		return bt.BeginTx(ctx, opts)
	}
	return c.Conn.Begin()
}
