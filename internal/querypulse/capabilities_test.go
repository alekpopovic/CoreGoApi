package querypulse

import (
	"context"
	"database/sql/driver"
	"io"
	"testing"
	"time"
)

type directConn struct{ legacyConn }

func (directConn) Exec(q string, args []driver.Value) (driver.Result, error) {
	return legacyStmt{fail: q == "fail"}.Exec(args)
}
func (directConn) Query(q string, args []driver.Value) (driver.Rows, error) {
	return legacyStmt{fail: q == "fail"}.Query(args)
}

func TestDirectCallsReportOnce(t *testing.T) {
	var good, bad int
	c := WrapConn(directConn{}, Options{
		OnSuccess: func(_ context.Context, q string, args []any, _ time.Duration) {
			if q != "ok" || len(args) != 1 {
				t.Error("incorrect success details")
			}
			good++
		},
		OnError: func(_ context.Context, q string, args []any, _ time.Duration, err error) {
			if q != "fail" || len(args) != 1 || err != io.ErrUnexpectedEOF {
				t.Error("incorrect error details")
			}
			bad++
		},
	}).(conn)
	for _, q := range []string{"ok", "fail"} {
		values := []driver.Value{int64(1)}
		result, e := c.Exec(q, values)
		rows, err := c.Query(q, values)
		if q == "ok" {
			if e != nil || err != nil || result != driver.RowsAffected(1) || rows == nil {
				t.Fatal("lost direct result")
			}
			_ = rows.Close()
		} else if e != io.ErrUnexpectedEOF || err != io.ErrUnexpectedEOF {
			t.Fatal("lost direct error")
		}
	}
	if good != 2 || bad != 2 {
		t.Fatal(good, bad)
	}
}

type contextDriver struct{ legacyDriver }

func (contextDriver) OpenConnector(name string) (driver.Connector, error) {
	if name == "" {
		return nil, io.ErrUnexpectedEOF
	}
	return contextConnector{}, nil
}

type contextConnector struct{}

func (contextConnector) Driver() driver.Driver { return contextDriver{} }
func (contextConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	return struct {
		checkedConn
		driver.SessionResetter
	}{checkedConn{}, resetConn{}}, nil
}

func TestDriverContextPreserved(t *testing.T) {
	d := Wrap(contextDriver{}, Options{}).(driver.DriverContext)
	if _, err := d.OpenConnector(""); err != io.ErrUnexpectedEOF {
		t.Fatal("invalid configuration accepted")
	}
	connector, err := d.OpenConnector("test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = connector.Connect(ctx); err != context.Canceled {
		t.Fatal("cancellation ignored")
	}
	c, err := connector.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if c.(driver.NamedValueChecker).CheckNamedValue(&driver.NamedValue{}) != nil || c.(driver.SessionResetter).ResetSession(t.Context()) != nil {
		t.Fatal("connection hooks lost")
	}
}

type convertedStmt struct{ legacyStmt }

func (convertedStmt) ColumnConverter(int) driver.ValueConverter { return driver.Bool }

func TestStatementCapabilities(t *testing.T) {
	// database/sql chooses its argument validation and execution paths by type assertion.
	type (
		stmt    = legacyStmt
		exec    = driver.StmtExecContext
		query   = driver.StmtQueryContext
		convert = convertedStmt
		check   = driver.NamedValueChecker
	)
	flags := func(s driver.Stmt) [4]bool {
		_, e := s.(exec)
		_, q := s.(query)
		_, c := s.(driver.ColumnConverter)
		_, n := s.(check)
		return [4]bool{e, q, c, n}
	}
	for _, s := range []driver.Stmt{
		struct{ stmt }{},
		struct {
			stmt
			exec
		}{},
		struct {
			stmt
			query
		}{},
		struct {
			stmt
			exec
			query
		}{},
		struct{ convert }{},
		struct {
			convert
			exec
		}{},
		struct {
			convert
			query
		}{},
		struct {
			convert
			exec
			query
		}{},
		struct {
			stmt
			check
		}{},
		struct {
			stmt
			exec
			check
		}{},
		struct {
			stmt
			query
			check
		}{},
		struct {
			stmt
			exec
			query
			check
		}{},
		struct {
			convert
			check
		}{},
		struct {
			convert
			exec
			check
		}{},
		struct {
			convert
			query
			check
		}{},
		struct {
			convert
			exec
			query
			check
		}{},
	} {
		w := wrapStmt(s, "test", Options{})
		if converter, ok := w.(driver.ColumnConverter); ok && converter.ColumnConverter(0) != driver.Bool {
			t.Error("column conversion not delegated")
		}
		if flags(s) != flags(w) || w.NumInput() != 1 {
			t.Errorf("capabilities for %T changed from %v to %v", s, flags(s), flags(w))
		}
	}
}
