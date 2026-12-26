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
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"

	"go.mau.fi/util/dbutil"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

type lidMapTestState struct {
	mu          sync.Mutex
	execCount   int
	failOnExec  int
	execErr     error
	commitErr   error
	commitCount int
	rollbacks   int
}

type lidMapTestDriver struct {
	mu     sync.Mutex
	states map[string]*lidMapTestState
}

func (d *lidMapTestDriver) Open(name string) (driver.Conn, error) {
	d.mu.Lock()
	state := d.states[name]
	d.mu.Unlock()
	return &lidMapTestConn{state: state}, nil
}

type lidMapTestConn struct {
	state *lidMapTestState
}

func (c *lidMapTestConn) Prepare(string) (driver.Stmt, error) {
	return lidMapTestStmt{state: c.state}, nil
}
func (c *lidMapTestConn) Close() error              { return nil }
func (c *lidMapTestConn) Begin() (driver.Tx, error) { return &lidMapTestTx{state: c.state}, nil }

func (c *lidMapTestConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return c.state.recordExec()
}

func (s *lidMapTestState) recordExec() (driver.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execCount++
	if s.failOnExec > 0 && s.execCount == s.failOnExec {
		return nil, s.execErr
	}
	return driver.RowsAffected(1), nil
}

type lidMapTestStmt struct {
	state *lidMapTestState
}

func (s lidMapTestStmt) Close() error  { return nil }
func (s lidMapTestStmt) NumInput() int { return -1 }
func (s lidMapTestStmt) Exec([]driver.Value) (driver.Result, error) {
	return s.state.recordExec()
}
func (s lidMapTestStmt) Query([]driver.Value) (driver.Rows, error) { return lidMapTestRows{}, nil }

type lidMapTestTx struct {
	state *lidMapTestState
}

func (tx *lidMapTestTx) Commit() error {
	tx.state.mu.Lock()
	defer tx.state.mu.Unlock()
	tx.state.commitCount++
	return tx.state.commitErr
}

func (tx *lidMapTestTx) Rollback() error {
	tx.state.mu.Lock()
	defer tx.state.mu.Unlock()
	tx.state.rollbacks++
	return nil
}

type lidMapTestRows struct{}

func (lidMapTestRows) Columns() []string         { return nil }
func (lidMapTestRows) Close() error              { return nil }
func (lidMapTestRows) Next([]driver.Value) error { return io.EOF }

var (
	lidMapDriverOnce sync.Once
	lidMapDriver     = &lidMapTestDriver{states: make(map[string]*lidMapTestState)}
	lidMapDSNSeq     atomic.Int64
)

func newTestCachedLIDMap(t *testing.T) (*CachedLIDMap, *lidMapTestState) {
	t.Helper()
	lidMapDriverOnce.Do(func() {
		sql.Register("whatsmeow-lidmap-test", lidMapDriver)
	})
	dsn := fmt.Sprintf("%s-%d", t.Name(), lidMapDSNSeq.Add(1))
	state := &lidMapTestState{}
	lidMapDriver.mu.Lock()
	lidMapDriver.states[dsn] = state
	lidMapDriver.mu.Unlock()
	t.Cleanup(func() {
		lidMapDriver.mu.Lock()
		delete(lidMapDriver.states, dsn)
		lidMapDriver.mu.Unlock()
	})

	rawDB, err := sql.Open("whatsmeow-lidmap-test", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rawDB.Close() })

	db, err := dbutil.NewWithDB(rawDB, "sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	return NewCachedLIDMap(db), state
}

func TestPutLIDMappingDoesNotPolluteCacheOnCommitFailure(t *testing.T) {
	m, state := newTestCachedLIDMap(t)
	ctx := context.Background()

	pn := types.NewJID("15550001111", types.DefaultUserServer)
	oldLID := types.NewJID("10000000001", types.HiddenUserServer)
	newLID := types.NewJID("10000000002", types.HiddenUserServer)

	if err := m.PutLIDMapping(ctx, oldLID, pn); err != nil {
		t.Fatalf("initial PutLIDMapping failed: %v", err)
	}

	commitErr := errors.New("commit failed")
	state.commitErr = commitErr
	err := m.PutLIDMapping(ctx, newLID, pn)
	if !errors.Is(err, commitErr) {
		t.Fatalf("expected commit error, got %v", err)
	}

	if got := m.pnToLIDCache[pn.User]; got != oldLID.User {
		t.Fatalf("pnToLIDCache was modified on failed commit: got %q, want %q", got, oldLID.User)
	}
	if got := m.lidToPNCache[oldLID.User]; got != pn.User {
		t.Fatalf("old lidToPNCache entry was removed on failed commit: got %q, want %q", got, pn.User)
	}
	if _, exists := m.lidToPNCache[newLID.User]; exists {
		t.Fatalf("new LID was cached despite failed commit")
	}

	// Retry after clearing the commit error must actually execute SQL and update cache.
	state.commitErr = nil
	prevExecs := state.execCount
	if err := m.PutLIDMapping(ctx, newLID, pn); err != nil {
		t.Fatalf("retry PutLIDMapping failed: %v", err)
	}
	if state.execCount == prevExecs {
		t.Fatalf("retry PutLIDMapping was skipped as a cache hit")
	}
	if got := m.pnToLIDCache[pn.User]; got != newLID.User {
		t.Fatalf("pnToLIDCache after retry: got %q, want %q", got, newLID.User)
	}
	if got := m.lidToPNCache[newLID.User]; got != pn.User {
		t.Fatalf("lidToPNCache after retry: got %q, want %q", got, pn.User)
	}
	if _, exists := m.lidToPNCache[oldLID.User]; exists {
		t.Fatalf("stale old LID mapping was not evicted after commit")
	}
}

func TestPutManyLIDMappingsDoesNotPolluteCacheOnRollback(t *testing.T) {
	m, state := newTestCachedLIDMap(t)
	ctx := context.Background()

	mappings := []store.LIDMapping{
		{
			LID: types.NewJID("20000000001", types.HiddenUserServer),
			PN:  types.NewJID("15550002221", types.DefaultUserServer),
		},
		{
			LID: types.NewJID("20000000002", types.HiddenUserServer),
			PN:  types.NewJID("15550002222", types.DefaultUserServer),
		},
	}

	// First mapping runs 2 Exec calls (delete + insert); fail on the 3rd Exec (second mapping).
	execErr := errors.New("second mapping failed")
	state.failOnExec = 3
	state.execErr = execErr

	err := m.PutManyLIDMappings(ctx, mappings)
	if !errors.Is(err, execErr) {
		t.Fatalf("expected exec error, got %v", err)
	}
	if state.rollbacks == 0 {
		t.Fatalf("expected transaction rollback")
	}
	for _, entry := range mappings {
		if _, ok := m.pnToLIDCache[entry.PN.User]; ok {
			t.Fatalf("pnToLIDCache polluted for %s after rollback", entry.PN.User)
		}
		if _, ok := m.lidToPNCache[entry.LID.User]; ok {
			t.Fatalf("lidToPNCache polluted for %s after rollback", entry.LID.User)
		}
	}

	// Also verify Commit failure leaves cache untouched.
	state.failOnExec = 0
	commitErr := errors.New("batch commit failed")
	state.commitErr = commitErr

	err = m.PutManyLIDMappings(ctx, mappings)
	if !errors.Is(err, commitErr) {
		t.Fatalf("expected commit error, got %v", err)
	}
	for _, entry := range mappings {
		if _, ok := m.pnToLIDCache[entry.PN.User]; ok {
			t.Fatalf("pnToLIDCache polluted for %s after commit failure", entry.PN.User)
		}
		if _, ok := m.lidToPNCache[entry.LID.User]; ok {
			t.Fatalf("lidToPNCache polluted for %s after commit failure", entry.LID.User)
		}
	}

	// Retry after clearing errors persists and populates cache for all entries.
	state.commitErr = nil
	prevExecs := state.execCount
	if err := m.PutManyLIDMappings(ctx, mappings); err != nil {
		t.Fatalf("retry PutManyLIDMappings failed: %v", err)
	}
	if state.execCount <= prevExecs {
		t.Fatalf("expected SQL statements to run on retry")
	}
	for _, entry := range mappings {
		if got := m.pnToLIDCache[entry.PN.User]; got != entry.LID.User {
			t.Fatalf("pnToLIDCache[%s] = %q, want %q", entry.PN.User, got, entry.LID.User)
		}
		if got := m.lidToPNCache[entry.LID.User]; got != entry.PN.User {
			t.Fatalf("lidToPNCache[%s] = %q, want %q", entry.LID.User, got, entry.PN.User)
		}
	}
}

func TestPutManyLIDMappingsDoesNotMutateInput(t *testing.T) {
	m, _ := newTestCachedLIDMap(t)
	ctx := context.Background()

	cached := store.LIDMapping{
		LID: types.NewJID("30000000001", types.HiddenUserServer),
		PN:  types.NewJID("15550003331", types.DefaultUserServer),
	}
	if err := m.PutLIDMapping(ctx, cached.LID, cached.PN); err != nil {
		t.Fatalf("PutLIDMapping failed: %v", err)
	}

	validA := store.LIDMapping{
		LID: types.NewJID("30000000002", types.HiddenUserServer),
		PN:  types.NewJID("15550003332", types.DefaultUserServer),
	}
	validB := store.LIDMapping{
		LID: types.NewJID("30000000003", types.HiddenUserServer),
		PN:  types.NewJID("15550003333", types.DefaultUserServer),
	}
	invalid := store.LIDMapping{
		LID: types.NewJID("bad", types.DefaultUserServer),
		PN:  types.NewJID("15550003334", types.DefaultUserServer),
	}

	mappings := []store.LIDMapping{invalid, cached, validA, validB, validA}
	original := append([]store.LIDMapping(nil), mappings...)

	if err := m.PutManyLIDMappings(ctx, mappings); err != nil {
		t.Fatalf("PutManyLIDMappings failed: %v", err)
	}
	if len(mappings) != len(original) {
		t.Fatalf("input slice length changed from %d to %d", len(original), len(mappings))
	}
	for i := range original {
		if mappings[i] != original[i] {
			t.Fatalf("input slice was mutated at index %d: got %+v, want %+v", i, mappings[i], original[i])
		}
	}
	if got := m.pnToLIDCache[validA.PN.User]; got != validA.LID.User {
		t.Fatalf("validA not cached: got %q, want %q", got, validA.LID.User)
	}
	if got := m.pnToLIDCache[validB.PN.User]; got != validB.LID.User {
		t.Fatalf("validB not cached: got %q, want %q", got, validB.LID.User)
	}
}
