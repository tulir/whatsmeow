// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/keys"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type stubEventBuffer struct {
	store.NoopStore
	mu              sync.Mutex
	addCount        int
	deleteOldCount  int
	outgoingFormat  string
	outgoingPayload []byte
	outgoingErr     error
}

func (s *stubEventBuffer) AddOutgoingEvent(_ context.Context, _ types.JID, _ types.MessageID, _ string, _ []byte) error {
	s.mu.Lock()
	s.addCount++
	s.mu.Unlock()
	return nil
}

func (s *stubEventBuffer) DeleteOldOutgoingEvents(_ context.Context) error {
	s.mu.Lock()
	s.deleteOldCount++
	s.mu.Unlock()
	return nil
}

func (s *stubEventBuffer) GetOutgoingEvent(_ context.Context, _, _ types.JID, _ types.MessageID) (string, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outgoingFormat, s.outgoingPayload, s.outgoingErr
}

type memorySenderKeyStore struct {
	store.NoopStore
	mu   sync.Mutex
	keys map[string][]byte
}

func (m *memorySenderKeyStore) PutSenderKey(_ context.Context, group, user string, session []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys == nil {
		m.keys = make(map[string][]byte)
	}
	cp := append([]byte(nil), session...)
	m.keys[group+"|"+user] = cp
	return nil
}

func (m *memorySenderKeyStore) GetSenderKey(_ context.Context, group, user string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys == nil {
		return nil, nil
	}
	val, ok := m.keys[group+"|"+user]
	if !ok {
		return nil, nil
	}
	return append([]byte(nil), val...), nil
}

type captureLogger struct {
	mu       sync.Mutex
	messages []string
}

func (l *captureLogger) record(level, msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.messages = append(l.messages, fmt.Sprintf("%s: %s", level, fmt.Sprintf(msg, args...)))
}

func (l *captureLogger) Errorf(msg string, args ...any) { l.record("ERROR", msg, args...) }
func (l *captureLogger) Warnf(msg string, args ...any)  { l.record("WARN", msg, args...) }
func (l *captureLogger) Infof(msg string, args ...any)  { l.record("INFO", msg, args...) }
func (l *captureLogger) Debugf(msg string, args ...any) { l.record("DEBUG", msg, args...) }
func (l *captureLogger) Sub(_ string) waLog.Logger      { return l }

func newTestRetryClient(buf *stubEventBuffer, logger waLog.Logger) *Client {
	ownPN := types.NewJID("15550001111", types.DefaultUserServer)
	ownLID := types.NewJID("100000000000001", types.HiddenUserServer)
	dev := &store.Device{
		ID:          &ownPN,
		LID:         ownLID,
		IdentityKey: keys.NewKeyPair(),
		NoiseKey:    keys.NewKeyPair(),
		EventBuffer: buf,
		LIDs:        &store.NoopStore{},
		SenderKeys:  &memorySenderKeyStore{},
	}
	return NewClient(dev, logger)
}

func TestAddRecentMessageUpdatesLastRetryStoreClear(t *testing.T) {
	buf := &stubEventBuffer{}
	cli := newTestRetryClient(buf, nil)
	cli.UseRetryMessageStore = true

	chat := types.NewJID("120363000000000001", types.GroupServer)
	msg := &waE2E.Message{Conversation: proto.String("hello")}

	if err := cli.addRecentMessage(context.Background(), chat, "MSG1", msg, nil); err != nil {
		t.Fatalf("first addRecentMessage() error = %v", err)
	}
	if err := cli.addRecentMessage(context.Background(), chat, "MSG2", msg, nil); err != nil {
		t.Fatalf("second addRecentMessage() error = %v", err)
	}
	if buf.deleteOldCount != 1 {
		t.Fatalf("DeleteOldOutgoingEvents() called %d times, want 1", buf.deleteOldCount)
	}
}

func TestGetMessageForRetryFallsBackWhenMissingFromRetryStore(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "empty-result", err: nil},
		{name: "sql-no-rows", err: sql.ErrNoRows},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf := &stubEventBuffer{outgoingErr: tc.err}
			cli := newTestRetryClient(buf, nil)
			cli.UseRetryMessageStore = true

			fallbackMsg := &waE2E.Message{Conversation: proto.String("from-callback")}
			fallbackCalled := false
			cli.GetMessageForRetry = func(requester, to types.JID, id types.MessageID) *waE2E.Message {
				fallbackCalled = true
				return fallbackMsg
			}

			receipt := &events.Receipt{
				MessageSource: types.MessageSource{
					Chat:   types.NewJID("120363000000000001", types.GroupServer),
					Sender: types.NewJID("15550002222", types.DefaultUserServer),
				},
			}
			got, err := cli.getMessageForRetry(context.Background(), receipt, "MSG-MISSING")
			if err != nil {
				t.Fatalf("getMessageForRetry() error = %v, want nil", err)
			}
			if !fallbackCalled {
				t.Fatal("expected GetMessageForRetry fallback to be called")
			}
			if got == nil || got.wa != fallbackMsg {
				t.Fatalf("getMessageForRetry() = %#v, want fallback message", got)
			}
		})
	}
}

func TestTryHandleRetryReceiptEmptyMessageIDsDoesNotPanic(t *testing.T) {
	logger := &captureLogger{}
	cli := newTestRetryClient(&stubEventBuffer{}, logger)
	cli.SynchronousAck = true

	receipt := &events.Receipt{
		MessageSource: types.MessageSource{
			Chat:   types.NewJID("120363000000000001", types.GroupServer),
			Sender: types.NewJID("15550002222", types.DefaultUserServer),
		},
		MessageIDs: nil,
	}
	node := &waBinary.Node{Tag: "receipt"}
	cli.tryHandleRetryReceipt(context.Background(), receipt, node)

	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, line := range logger.messages {
		if strings.Contains(line, "panicked") {
			t.Fatalf("tryHandleRetryReceipt panicked on empty MessageIDs: %s", line)
		}
	}
}

func TestHandleRetryReceiptDoesNotMutateCachedGroupMessage(t *testing.T) {
	cli := newTestRetryClient(&stubEventBuffer{}, nil)
	groupJID := types.NewJID("120363000000000001", types.GroupServer)
	sender1 := types.NewJID("100000000000002", types.HiddenUserServer)
	sender2 := types.NewJID("100000000000003", types.HiddenUserServer)
	origMsg := &waE2E.Message{Conversation: proto.String("group hello")}

	if err := cli.addRecentMessage(context.Background(), groupJID, "GRP-1", origMsg, nil); err != nil {
		t.Fatalf("addRecentMessage() error = %v", err)
	}

	var mu sync.Mutex
	seenSKDM := 0
	cli.PreRetryCallback = func(_ *events.Receipt, _ types.MessageID, _ int, msg *waE2E.Message) bool {
		if msg != nil && msg.GetSenderKeyDistributionMessage() != nil {
			mu.Lock()
			seenSKDM++
			mu.Unlock()
		}
		return false
	}

	node := &waBinary.Node{
		Tag: "receipt",
		Content: []waBinary.Node{{
			Tag:   "retry",
			Attrs: waBinary.Attrs{"id": "GRP-1", "t": "1700000000", "count": "1"},
		}},
	}
	r1 := &events.Receipt{MessageSource: types.MessageSource{Chat: groupJID, Sender: sender1, IsGroup: true}, MessageIDs: []types.MessageID{"GRP-1"}}
	r2 := &events.Receipt{MessageSource: types.MessageSource{Chat: groupJID, Sender: sender2, IsGroup: true}, MessageIDs: []types.MessageID{"GRP-1"}}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := cli.handleRetryReceipt(context.Background(), r1, node); err != nil {
			t.Errorf("handleRetryReceipt(r1) error = %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := cli.handleRetryReceipt(context.Background(), r2, node); err != nil {
			t.Errorf("handleRetryReceipt(r2) error = %v", err)
		}
	}()
	wg.Wait()

	if seenSKDM != 2 {
		t.Fatalf("expected PreRetryCallback to receive SKDM on both retries, got %d", seenSKDM)
	}
	if origMsg.SenderKeyDistributionMessage != nil {
		t.Fatal("handleRetryReceipt mutated the cached caller *waE2E.Message in place")
	}
	cached := cli.getRecentMessage(groupJID, "GRP-1")
	if cached.wa.SenderKeyDistributionMessage != nil {
		t.Fatal("cached recent message was mutated with SenderKeyDistributionMessage")
	}
}

func TestHandleRetryReceiptDropLogOrder(t *testing.T) {
	logger := &captureLogger{}
	cli := newTestRetryClient(&stubEventBuffer{}, logger)
	chat := types.NewJID("120363000000000001", types.GroupServer)
	sender := types.NewJID("100000000000002", types.HiddenUserServer)
	msgID := types.MessageID("MSG-DROP-1")

	if err := cli.addRecentMessage(context.Background(), chat, msgID, &waE2E.Message{Conversation: proto.String("x")}, nil); err != nil {
		t.Fatalf("addRecentMessage() error = %v", err)
	}
	cli.incomingRetryRequestCounter[incomingRetryKey{sender, msgID}] = 9

	receipt := &events.Receipt{
		MessageSource: types.MessageSource{Chat: chat, Sender: sender},
		MessageIDs:    []types.MessageID{msgID},
	}
	node := &waBinary.Node{
		Tag: "receipt",
		Content: []waBinary.Node{{
			Tag:   "retry",
			Attrs: waBinary.Attrs{"id": string(msgID), "t": "1700000000", "count": "1"},
		}},
	}
	if err := cli.handleRetryReceipt(context.Background(), receipt, node); err != nil {
		t.Fatalf("handleRetryReceipt() error = %v", err)
	}

	wantSubstr := fmt.Sprintf("Dropping retry request from %s for %s: internal retry counter is 10", sender, msgID)
	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, line := range logger.messages {
		if strings.Contains(line, wantSubstr) {
			return
		}
	}
	t.Fatalf("expected log containing %q, got %v", wantSubstr, logger.messages)
}
