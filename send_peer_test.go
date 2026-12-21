// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"testing"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

type stubLIDStore struct {
	store.NoopStore
	lid types.JID
	err error
}

func (s *stubLIDStore) GetLIDForPN(_ context.Context, _ types.JID) (types.JID, error) {
	return s.lid, s.err
}

type recordingSessionStore struct {
	store.NoopStore
	checkedAddresses []string
}

func (s *recordingSessionStore) HasSession(_ context.Context, address string) (bool, error) {
	s.checkedAddresses = append(s.checkedAddresses, address)
	return false, nil
}

func TestPreparePeerMessageNodeFallbackWhenLIDMissing(t *testing.T) {
	pn := types.NewJID("15550001111", types.DefaultUserServer)
	lid := types.NewJID("100000000000001", types.HiddenUserServer)

	for _, tc := range []struct {
		name           string
		mappedLID      types.JID
		wantSignalAddr string
	}{
		{
			name:           "empty-lid-falls-back-to-pn",
			mappedLID:      types.EmptyJID,
			wantSignalAddr: pn.SignalAddress().String(),
		},
		{
			name:           "present-lid-uses-lid",
			mappedLID:      lid,
			wantSignalAddr: lid.SignalAddress().String(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sessStore := &recordingSessionStore{}
			dev := &store.Device{
				ID:       &pn,
				LIDs:     &stubLIDStore{lid: tc.mappedLID},
				Sessions: sessStore,
			}
			cli := NewClient(dev, nil)
			var timings MessageDebugTimings
			_, err := cli.preparePeerMessageNode(
				context.Background(),
				pn,
				"PEER-1",
				&waE2E.Message{Conversation: proto.String("ping")},
				&timings,
			)
			if err == nil {
				t.Fatal("expected ErrNoSession from recording session store")
			}
			if len(sessStore.checkedAddresses) != 1 {
				t.Fatalf("HasSession called %d times, want 1", len(sessStore.checkedAddresses))
			}
			if got := sessStore.checkedAddresses[0]; got != tc.wantSignalAddr {
				t.Fatalf("HasSession address = %q, want %q", got, tc.wantSignalAddr)
			}
		})
	}
}
