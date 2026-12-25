// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package sqlstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"sync"
	"testing"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

type stubDriver struct{}

func (stubDriver) Open(string) (driver.Conn, error) { return stubConn{}, nil }

type stubConn struct{}

func (stubConn) Prepare(string) (driver.Stmt, error) { return stubStmt{}, nil }
func (stubConn) Close() error                        { return nil }
func (stubConn) Begin() (driver.Tx, error)            { return stubTx{}, nil }

func (stubConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(1), nil
}

type stubStmt struct{}

func (stubStmt) Close() error                               { return nil }
func (stubStmt) NumInput() int                              { return -1 }
func (stubStmt) Exec([]driver.Value) (driver.Result, error) { return driver.RowsAffected(1), nil }
func (stubStmt) Query([]driver.Value) (driver.Rows, error)  { return stubRows{}, nil }

type stubTx struct{}

func (stubTx) Commit() error   { return nil }
func (stubTx) Rollback() error { return nil }

type stubRows struct{}

func (stubRows) Columns() []string         { return nil }
func (stubRows) Close() error              { return nil }
func (stubRows) Next([]driver.Value) error { return io.EOF }

var registerStubOnce sync.Once

func newStubStore(t *testing.T) *SQLStore {
	t.Helper()
	registerStubOnce.Do(func() {
		sql.Register("whatsmeow-stub", stubDriver{})
	})
	db, err := sql.Open("whatsmeow-stub", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewSQLStore(NewWithDB(db, "sqlite3", nil), types.NewJID("12345", types.DefaultUserServer))
}

func TestPutAllContactNamesDoesNotMutateInput(t *testing.T) {
	s := newStubStore(t)
	jidA := types.NewJID("111", types.DefaultUserServer)
	jidB := types.NewJID("222", types.DefaultUserServer)
	contacts := []store.ContactEntry{
		{JID: jidA, FirstName: "old", FullName: "Old Name"},
		{JID: jidB, FirstName: "bee", FullName: "Bee"},
		{JID: jidA, FirstName: "new", FullName: "New Name"},
	}
	original := append([]store.ContactEntry(nil), contacts...)

	if err := s.PutAllContactNames(context.Background(), contacts); err != nil {
		t.Fatalf("PutAllContactNames failed: %v", err)
	}
	if len(contacts) != len(original) {
		t.Fatalf("input slice length changed from %d to %d", len(original), len(contacts))
	}
	for i := range original {
		if contacts[i] != original[i] {
			t.Fatalf("input slice was mutated at index %d: got %+v, want %+v", i, contacts[i], original[i])
		}
	}
}
