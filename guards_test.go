// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/keys"
	waLog "go.mau.fi/whatsmeow/util/log"
)

type guardTestLogger struct {
	mu       sync.Mutex
	messages []string
}

func (l *guardTestLogger) record(level, msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.messages = append(l.messages, fmt.Sprintf("%s: %s", level, fmt.Sprintf(msg, args...)))
}

func (l *guardTestLogger) Errorf(msg string, args ...any) { l.record("ERROR", msg, args...) }
func (l *guardTestLogger) Warnf(msg string, args ...any)  { l.record("WARN", msg, args...) }
func (l *guardTestLogger) Infof(msg string, args ...any)  { l.record("INFO", msg, args...) }
func (l *guardTestLogger) Debugf(msg string, args ...any) { l.record("DEBUG", msg, args...) }
func (l *guardTestLogger) Sub(_ string) waLog.Logger      { return l }

type stubMsgSecretStore struct {
	store.NoopStore
	secret []byte
}

func (s *stubMsgSecretStore) GetMessageSecret(_ context.Context, _, _ types.JID, _ types.MessageID) ([]byte, types.JID, error) {
	return s.secret, types.EmptyJID, nil
}

type emptyPreKeyStore struct {
	store.NoopStore
}

func (s *emptyPreKeyStore) GetOrGenPreKeys(_ context.Context, _ uint32) ([]*keys.PreKey, error) {
	return nil, nil
}

func TestDecryptMessagesMSMsgNonByteContentDoesNotPanic(t *testing.T) {
	logger := &guardTestLogger{}
	ownID := types.NewJID("15550001111", types.DefaultUserServer)
	ownLID := types.NewJID("100000000000001", types.HiddenUserServer)
	dev := &store.Device{
		ID:         &ownID,
		LID:        ownLID,
		MsgSecrets: &stubMsgSecretStore{secret: make([]byte, 32)},
	}
	cli := NewClient(dev, logger)
	cli.SynchronousAck = true

	var undecryptable *events.UndecryptableMessage
	cli.AddEventHandler(func(evt any) {
		if e, ok := evt.(*events.UndecryptableMessage); ok {
			undecryptable = e
		}
	})

	botJID := types.NewJID("13135550002", types.BotServer)
	info := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:   botJID,
			Sender: botJID,
		},
		ID: "MSMSG-BAD-1",
		MsgMetaInfo: types.MsgMetaInfo{
			TargetID: "TARGET-1",
		},
	}
	node := &waBinary.Node{
		Tag: "message",
		Content: []waBinary.Node{{
			Tag:     "enc",
			Attrs:   waBinary.Attrs{"type": "msmsg", "v": "2"},
			Content: "not-a-byte-slice",
		}},
	}
	cli.decryptMessages(context.Background(), info, node)

	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, line := range logger.messages {
		if strings.Contains(line, "panicked") {
			t.Fatalf("decryptMessages panicked on non-byte msmsg content: %s", line)
		}
	}
	if undecryptable == nil {
		t.Fatal("expected UndecryptableMessage event to be dispatched for non-byte msmsg content")
	}
}

func TestUploadPreKeysSkipsEmptyStoreResult(t *testing.T) {
	logger := &guardTestLogger{}
	dev := &store.Device{
		PreKeys: &emptyPreKeyStore{},
	}
	cli := NewClient(dev, logger)

	cli.uploadPreKeys(context.Background(), false)

	logger.mu.Lock()
	defer logger.mu.Unlock()
	for _, line := range logger.messages {
		if strings.Contains(line, "Uploading 0 new prekeys") {
			t.Fatalf("uploadPreKeys attempted to upload 0 prekeys: %s", line)
		}
	}
}

func TestHandleOwnDevicesNotificationSkipsEmptyAltJID(t *testing.T) {
	ownID := types.NewJID("15550001111", types.DefaultUserServer)
	dev := &store.Device{
		ID:  &ownID,
		LID: types.EmptyJID,
	}
	cli := NewClient(dev, nil)

	dev0 := ownID.ToNonAD()
	dev2 := ownID.ToNonAD()
	dev2.Device = 2
	devices := []types.JID{dev0, dev2}
	dhash := participantListHashV2(devices)

	node := &waBinary.Node{
		Tag:   "devices",
		Attrs: waBinary.Attrs{"dhash": dhash},
		Content: []waBinary.Node{
			{Tag: "device", Attrs: waBinary.Attrs{"jid": dev0}},
			{Tag: "device", Attrs: waBinary.Attrs{"jid": dev2}},
		},
	}
	cli.handleOwnDevicesNotification(context.Background(), node, ownID)

	if _, ok := cli.userDevicesCache[ownID.ToNonAD()]; !ok {
		t.Fatal("expected ownID device cache to be populated")
	}
	if _, ok := cli.userDevicesCache[types.EmptyJID]; ok {
		t.Fatal("handleOwnDevicesNotification polluted userDevicesCache with EmptyJID")
	}
}
