package sqlstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"sync"
	"testing"

	"go.mau.fi/whatsmeow/types"
)

// migrateTestDriver is a minimal database/sql driver that records executed
// statements and can be told to fail the first statement of a migration.
type migrateTestDriver struct {
	mu       sync.Mutex
	execs    int
	failNext bool
}

func (d *migrateTestDriver) Open(string) (driver.Conn, error) {
	return &migrateTestConn{d: d}, nil
}

type migrateTestConn struct {
	d *migrateTestDriver
}

func (c *migrateTestConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not supported")
}
func (c *migrateTestConn) Close() error { return nil }
func (c *migrateTestConn) Begin() (driver.Tx, error) {
	return migrateTestTx{}, nil
}

func (c *migrateTestConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	c.d.execs++
	if c.d.failNext {
		c.d.failNext = false
		return nil, errors.New("simulated database failure")
	}
	return driver.RowsAffected(0), nil
}

func (c *migrateTestConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return migrateTestRows{}, nil
}

type migrateTestTx struct{}

func (migrateTestTx) Commit() error   { return nil }
func (migrateTestTx) Rollback() error { return nil }

type migrateTestRows struct{}

func (migrateTestRows) Columns() []string         { return nil }
func (migrateTestRows) Close() error              { return nil }
func (migrateTestRows) Next([]driver.Value) error { return io.EOF }

func TestMigratePNToLIDRetriesAfterFailure(t *testing.T) {
	drv := &migrateTestDriver{failNext: true}
	sql.Register("whatsmeow-migrate-test", drv)
	db, err := sql.Open("whatsmeow-migrate-test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	container := NewWithDB(db, "sqlite3", nil)
	s := NewSQLStore(container, types.NewJID("12345", types.DefaultUserServer))

	ctx := context.Background()
	pn := types.NewJID("15551234567", types.DefaultUserServer)
	lid := types.NewJID("99887766", types.HiddenUserServer)

	if err = s.MigratePNToLID(ctx, pn, lid); err == nil {
		t.Fatal("expected first migration to fail")
	}
	drv.mu.Lock()
	afterFailure := drv.execs
	drv.mu.Unlock()

	if err = s.MigratePNToLID(ctx, pn, lid); err != nil {
		t.Fatalf("second migration failed: %v", err)
	}
	drv.mu.Lock()
	afterRetry := drv.execs
	drv.mu.Unlock()
	if afterRetry <= afterFailure {
		t.Fatalf("migration was not retried after failure (execs before retry: %d, after: %d)", afterFailure, afterRetry)
	}

	// A successful migration should still be cached and not run again.
	if err = s.MigratePNToLID(ctx, pn, lid); err != nil {
		t.Fatalf("third migration failed: %v", err)
	}
	drv.mu.Lock()
	afterCached := drv.execs
	drv.mu.Unlock()
	if afterCached != afterRetry {
		t.Fatalf("successful migration was not cached (execs before: %d, after: %d)", afterRetry, afterCached)
	}
}
