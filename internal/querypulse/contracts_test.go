package querypulse

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/lib/pq"
)

type legacyDriver struct{ fail bool }
type legacyConn struct{ fail bool }
type legacyStmt struct{ fail bool }
type legacyRows struct{}
type legacyTx struct{}

func (d legacyDriver) Open(string) (driver.Conn, error) {
	if d.fail {
		return nil, io.ErrClosedPipe
	}
	return legacyConn{}, nil
}
func (c legacyConn) Prepare(q string) (driver.Stmt, error) {
	if q == "invalid" {
		return nil, io.ErrUnexpectedEOF
	}
	return legacyStmt{q == "fail"}, nil
}
func (c legacyConn) Begin() (driver.Tx, error) {
	if c.fail {
		return nil, io.ErrClosedPipe
	}
	return legacyTx{}, nil
}
func (legacyConn) Close() error              { return nil }
func (legacyTx) Commit() error               { return nil }
func (legacyTx) Rollback() error             { return nil }
func (legacyRows) Columns() []string         { return []string{"value"} }
func (legacyRows) Next([]driver.Value) error { return io.EOF }
func (legacyRows) Close() error              { return nil }
func (legacyStmt) Close() error              { return nil }
func (legacyStmt) NumInput() int             { return 1 }
func (s legacyStmt) Exec([]driver.Value) (driver.Result, error) {
	if s.fail {
		return nil, io.ErrUnexpectedEOF
	}
	return driver.RowsAffected(1), nil
}
func (s legacyStmt) Query([]driver.Value) (driver.Rows, error) {
	if s.fail {
		return nil, io.ErrUnexpectedEOF
	}
	return legacyRows{}, nil
}

type resetConn struct{ legacyConn }

func (resetConn) ResetSession(context.Context) error { return nil }

type checkedConn struct{ legacyConn }

func (checkedConn) CheckNamedValue(*driver.NamedValue) error { return nil }

type checkingConnector struct{}

func (checkingConnector) Connect(context.Context) (driver.Conn, error) { return checkedConn{}, nil }
func (checkingConnector) Driver() driver.Driver                        { return legacyDriver{} }

func TestWrappedDriverContracts(t *testing.T) {
	ctx := t.Context()
	var successes, failures int
	opts := Options{OnSuccess: func(_ context.Context, q string, args []any, d time.Duration) {
		if q != "ok" || len(args) != 1 || d < 0 {
			t.Error("unexpected successful operation")
		}
		successes++
	},
		OnError: func(_ context.Context, q string, args []any, d time.Duration, e error) {
			if q != "fail" || len(args) != 1 || d < 0 || !errors.Is(e, io.ErrUnexpectedEOF) {
				t.Error("unexpected failed operation")
			}
			failures++
		}}
	if _, e := Register("no-such-driver", opts); e == nil {
		t.Fatal("unknown driver")
	}
	if _, e := Wrap(legacyDriver{true}, opts).Open(""); e == nil {
		t.Fatal("open failure lost")
	}
	wrapped, e := Wrap(legacyDriver{}, opts).Open("")
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = wrapped.Close() }()
	c := wrapped.(*zConn)
	if c.Ping(ctx) != nil {
		t.Error("fallback ping")
	}
	if _, e := c.Exec("ok", nil); e != driver.ErrSkip {
		t.Error(e)
	}
	if _, e := c.Query("ok", nil); e != driver.ErrSkip {
		t.Error(e)
	}
	if _, e := c.ExecContext(ctx, "ok", nil); e != driver.ErrSkip {
		t.Error(e)
	}
	if _, e := c.QueryContext(ctx, "ok", nil); e != driver.ErrSkip {
		t.Error(e)
	}
	if _, e := c.Prepare("invalid"); e == nil {
		t.Error("prepare failure lost")
	}
	if _, e := c.PrepareContext(ctx, "invalid"); e == nil {
		t.Error("prepare context failure lost")
	}
	// database/sql selects the fallback methods on a legacy driver.
	db := sql.OpenDB(WrapConnector(checkingConnector{}, opts))
	defer func() { _ = db.Close() }()
	for _, q := range []string{"ok", "fail"} {
		stmt, err := db.PrepareContext(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		_, execErr := stmt.ExecContext(ctx, int64(1))
		rows, queryErr := stmt.QueryContext(ctx, int64(1))
		if rows != nil {
			_ = rows.Close()
		}
		if (execErr == nil) != (q == "ok") || (queryErr == nil) != (q == "ok") {
			t.Fatal("unexpected result")
		}
		if err = stmt.Close(); err != nil {
			t.Fatal(err)
		}
		legacy, err := c.Prepare(q)
		if err != nil || legacy.NumInput() != 1 {
			t.Fatal("direct preparation failed")
		}
		if err = legacy.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if successes != 2 || failures != 2 {
		t.Fatal(successes, failures)
	}
	if _, e = c.BeginTx(ctx, driver.TxOptions{ReadOnly: true}); e == nil {
		t.Error("unsupported read-only transaction started")
	}
	if _, e = c.BeginTx(ctx, driver.TxOptions{Isolation: 2}); e == nil {
		t.Error("unsupported isolation ignored")
	}
	tx, e := c.BeginTx(ctx, driver.TxOptions{})
	if e != nil || tx.Commit() != nil {
		t.Error("commit")
	}
	tx, e = c.Begin()
	if e != nil || tx.Rollback() != nil {
		t.Error("rollback")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = c.BeginTx(canceled, driver.TxOptions{}); e != context.Canceled {
		t.Error("canceled transaction")
	}
	if _, e = c.PrepareContext(canceled, "ok"); e != context.Canceled {
		t.Error("canceled statement")
	}
	if _, e = WrapConn(legacyConn{true}, opts).(driver.ConnBeginTx).BeginTx(ctx, driver.TxOptions{}); e == nil {
		t.Error("begin failure lost")
	}
	if _, ok := WrapConn(resetConn{}, opts).(driver.SessionResetter); !ok {
		t.Fatal("session reset lost")
	}
	connector := WrapConnector(checkingConnector{}, opts)
	if _, ok := connector.Driver().(driver.DriverContext); ok {
		t.Error("driver gained unsupported connector")
	}
	checked, e := connector.Connect(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := checked.(driver.NamedValueChecker); !ok {
		t.Error("named value checker lost")
	}
	_ = checked.Close()
}

func TestPostgresInstrumentation(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("make test-integration")
	}
	ctx := t.Context()
	var ok, failed int
	opts := Options{OnSuccess: func(context.Context, string, []any, time.Duration) { ok++ }, OnError: func(context.Context, string, []any, time.Duration, error) { failed++ }}
	connector, err := pq.NewConnector(dsn)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(WrapConnector(connector, opts))
	defer func() { _ = db.Close() }()
	stmt, err := db.PrepareContext(ctx, "SELECT $1::integer")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stmt.Close() }()
	var result int
	if err = stmt.QueryRowContext(ctx, 3).Scan(&result); err != nil || result != 3 {
		t.Fatal("prepared read")
	}
	if _, err = stmt.ExecContext(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if _, err = stmt.ExecContext(ctx, "invalid"); err == nil {
		t.Fatal("invalid write")
	}
	if err = stmt.QueryRowContext(ctx, "invalid").Scan(&result); err == nil {
		t.Fatal("invalid read")
	}
	if _, err = db.PrepareContext(ctx, "invalid syntax"); err == nil {
		t.Fatal("bad syntax")
	}
	if ok != 2 || failed != 2 {
		t.Fatal("expected four measured statements", ok, failed)
	}
}
