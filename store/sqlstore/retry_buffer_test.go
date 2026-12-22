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

	"go.mau.fi/whatsmeow/types"
)

type emptyRowsDriver struct{}

func (emptyRowsDriver) Open(string) (driver.Conn, error) { return emptyRowsConn{}, nil }

type emptyRowsConn struct{}

func (emptyRowsConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (emptyRowsConn) Close() error                        { return nil }
func (emptyRowsConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (emptyRowsConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	return emptyDriverRows{}, nil
}

type emptyDriverRows struct{}

func (emptyDriverRows) Columns() []string           { return []string{"format", "plaintext"} }
func (emptyDriverRows) Close() error                { return nil }
func (emptyDriverRows) Next(_ []driver.Value) error { return io.EOF }

var registerEmptyRowsDriverOnce sync.Once

func TestGetOutgoingEventReturnsEmptyOnNoRows(t *testing.T) {
	registerEmptyRowsDriverOnce.Do(func() {
		sql.Register("whatsmeow_test_empty_rows", emptyRowsDriver{})
	})
	rawDB, err := sql.Open("whatsmeow_test_empty_rows", "")
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer rawDB.Close()

	container := NewWithDB(rawDB, "sqlite3", nil)
	s := NewSQLStore(container, types.NewJID("15550001111", types.DefaultUserServer))

	format, data, err := s.GetOutgoingEvent(
		context.Background(),
		types.NewJID("120363000000000001", types.GroupServer),
		types.EmptyJID,
		"MISSING-ID",
	)
	if err != nil {
		t.Fatalf("GetOutgoingEvent() error = %v, want nil on sql.ErrNoRows", err)
	}
	if format != "" || data != nil {
		t.Fatalf("GetOutgoingEvent() = (%q, %v), want empty", format, data)
	}
}
