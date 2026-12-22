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
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

type recordedExec struct {
	query string
	args  []driver.NamedValue
}

type recordingDBState struct {
	mu      sync.Mutex
	execs   []recordedExec
	begins  int
	commits int
}

type recordingDriver struct {
	mu     sync.Mutex
	states map[string]*recordingDBState
}

var (
	recDriverOnce sync.Once
	recDriver     = &recordingDriver{states: make(map[string]*recordingDBState)}
)

func (d *recordingDriver) Open(dsn string) (driver.Conn, error) {
	d.mu.Lock()
	state := d.states[dsn]
	d.mu.Unlock()
	if state == nil {
		return nil, fmt.Errorf("unknown test dsn %q", dsn)
	}
	return &recordingConn{state: state}, nil
}

type recordingConn struct {
	state *recordingDBState
}

func (c *recordingConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *recordingConn) Close() error                        { return nil }
func (c *recordingConn) Begin() (driver.Tx, error) {
	c.state.mu.Lock()
	c.state.begins++
	c.state.mu.Unlock()
	return &recordingTx{state: c.state}, nil
}

func (c *recordingConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.mu.Lock()
	copied := append([]driver.NamedValue(nil), args...)
	c.state.execs = append(c.state.execs, recordedExec{query: query, args: copied})
	c.state.mu.Unlock()
	return driver.RowsAffected(1), nil
}

type recordingTx struct {
	state *recordingDBState
}

func (tx *recordingTx) Commit() error {
	tx.state.mu.Lock()
	tx.state.commits++
	tx.state.mu.Unlock()
	return nil
}

func (tx *recordingTx) Rollback() error { return nil }

func newRecordingSQLStore(t *testing.T) (*SQLStore, *recordingDBState) {
	t.Helper()
	recDriverOnce.Do(func() {
		sql.Register("whatsmeow_test_recording", recDriver)
	})
	dsn := t.Name()
	state := &recordingDBState{}
	recDriver.mu.Lock()
	recDriver.states[dsn] = state
	recDriver.mu.Unlock()

	rawDB, err := sql.Open("whatsmeow_test_recording", dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = rawDB.Close() })

	container := NewWithDB(rawDB, "postgres", nil)
	return NewSQLStore(container, types.NewJID("15550001111", types.DefaultUserServer)), state
}

func TestPutPrivacyTokensEmptyIsNoop(t *testing.T) {
	s, state := newRecordingSQLStore(t)
	if err := s.PutPrivacyTokens(context.Background()); err != nil {
		t.Fatalf("PutPrivacyTokens() error = %v", err)
	}
	if len(state.execs) != 0 {
		t.Fatalf("expected 0 SQL execs for empty tokens, got %d (query=%q)", len(state.execs), state.execs[0].query)
	}
}

func TestPutPrivacyTokensDeduplicatesUsersPreservingLatestTimestamp(t *testing.T) {
	s, state := newRecordingSQLStore(t)
	userBase := types.NewJID("100000000000001", types.HiddenUserServer)
	userWithDevice := userBase
	userWithDevice.Device = 4
	otherUser := types.NewJID("100000000000002", types.HiddenUserServer)

	t1 := time.Unix(1700000100, 0)
	t2 := time.Unix(1700000200, 0)
	t0 := time.Unix(1700000050, 0)
	senderTS := time.Unix(1700000090, 0)

	err := s.PutPrivacyTokens(
		context.Background(),
		store.PrivacyToken{User: userBase, Token: []byte("tok-old"), Timestamp: t1, SenderTimestamp: senderTS},
		store.PrivacyToken{User: userWithDevice, Token: []byte("tok-new"), Timestamp: t2},
		store.PrivacyToken{User: userBase, Token: []byte("tok-older"), Timestamp: t0, SenderTimestamp: time.Unix(1700000010, 0)},
		store.PrivacyToken{User: otherUser, Token: []byte("tok-other"), Timestamp: t1},
	)
	if err != nil {
		t.Fatalf("PutPrivacyTokens() error = %v", err)
	}
	if len(state.execs) != 1 {
		t.Fatalf("expected 1 SQL exec, got %d", len(state.execs))
	}
	exec := state.execs[0]
	// 1 our_jid + 2 unique users * 4 columns = 9 args
	if len(exec.args) != 9 {
		t.Fatalf("expected 9 args for 2 deduplicated users, got %d: %v", len(exec.args), exec.args)
	}
	if got := exec.args[1].Value; got != userBase.String() {
		t.Fatalf("first user arg = %v, want %s", got, userBase.String())
	}
	if got := string(exec.args[2].Value.([]byte)); got != "tok-new" {
		t.Fatalf("first user token = %q, want %q", got, "tok-new")
	}
	if got := exec.args[3].Value; got != t2.Unix() {
		t.Fatalf("first user timestamp = %v, want %d", got, t2.Unix())
	}
	if got := exec.args[4].Value; got != senderTS.Unix() {
		t.Fatalf("first user sender_timestamp = %v, want preserved %d", got, senderTS.Unix())
	}
}

func TestPutPrivacyTokensBatchesLargeInputsInTransaction(t *testing.T) {
	s, state := newRecordingSQLStore(t)
	tokens := make([]store.PrivacyToken, 450)
	baseTS := time.Unix(1700000000, 0)
	for i := range tokens {
		tokens[i] = store.PrivacyToken{
			User:      types.NewJID(fmt.Sprintf("100000000%04d", i), types.HiddenUserServer),
			Token:     []byte{byte(i)},
			Timestamp: baseTS.Add(time.Duration(i) * time.Second),
		}
	}

	if err := s.PutPrivacyTokens(context.Background(), tokens...); err != nil {
		t.Fatalf("PutPrivacyTokens() error = %v", err)
	}
	if len(state.execs) != 3 {
		t.Fatalf("expected 3 batched SQL execs for 450 tokens, got %d", len(state.execs))
	}
	if state.begins != 1 || state.commits != 1 {
		t.Fatalf("expected 1 transaction begin/commit, got begins=%d commits=%d", state.begins, state.commits)
	}
	wantRows := []int{200, 200, 50}
	for i, want := range wantRows {
		gotArgs := len(state.execs[i].args)
		if gotArgs != 1+want*4 {
			t.Fatalf("batch %d args = %d, want %d", i, gotArgs, 1+want*4)
		}
		if strings.Contains(state.execs[i].query, "VALUES  ON CONFLICT") {
			t.Fatalf("batch %d produced malformed SQL: %s", i, state.execs[i].query)
		}
	}
}
