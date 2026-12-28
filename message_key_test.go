// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"testing"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

func TestBuildMessageKeyAddressFamily(t *testing.T) {
	ownPN := types.NewJID("15550001111", types.DefaultUserServer)
	ownLID := types.NewJID("777000111222333", types.HiddenUserServer)
	group := types.NewJID("12345", types.GroupServer)
	peerPN := types.NewJID("15550002222", types.DefaultUserServer)

	cases := []struct {
		name        string
		ownLID      types.JID
		chat        types.JID
		sender      types.JID
		fromMe      bool
		participant string
	}{
		{
			name:        "group sender phone number sharing digits with our LID",
			ownLID:      ownLID,
			chat:        group,
			sender:      types.NewJID(ownLID.User, types.DefaultUserServer),
			participant: types.NewJID(ownLID.User, types.DefaultUserServer).String(),
		},
		{
			name:        "group sender LID sharing digits with our phone number",
			ownLID:      ownLID,
			chat:        group,
			sender:      types.NewJID(ownPN.User, types.HiddenUserServer),
			participant: types.NewJID(ownPN.User, types.HiddenUserServer).String(),
		},
		{
			name:   "direct sender phone number sharing digits with our LID",
			ownLID: ownLID,
			chat:   types.NewJID(ownLID.User, types.DefaultUserServer),
			sender: types.NewJID(ownLID.User, types.DefaultUserServer),
		},
		{
			name:   "direct sender LID sharing digits with our phone number",
			ownLID: ownLID,
			chat:   types.NewJID(ownPN.User, types.HiddenUserServer),
			sender: types.NewJID(ownPN.User, types.HiddenUserServer),
		},
		{
			name:   "empty sender means our own message",
			ownLID: ownLID,
			chat:   group,
			fromMe: true,
		},
		{
			name:   "our own phone number",
			ownLID: ownLID,
			chat:   group,
			sender: types.NewADJID(ownPN.User, 0, 3),
			fromMe: true,
		},
		{
			name:   "our own LID",
			ownLID: ownLID,
			chat:   group,
			sender: types.JID{User: ownLID.User, Server: types.HiddenUserServer, Device: 3},
			fromMe: true,
		},
		{
			name:   "our own hosted LID",
			ownLID: ownLID,
			chat:   group,
			sender: types.NewJID(ownLID.User, types.HostedLIDServer),
			fromMe: true,
		},
		{
			name:        "other group sender",
			ownLID:      ownLID,
			chat:        group,
			sender:      peerPN,
			participant: peerPN.String(),
		},
		{
			name:   "other direct sender",
			ownLID: ownLID,
			chat:   peerPN,
			sender: peerPN,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := ownPN
			cli := &Client{Store: &store.Device{ID: &id, LID: tc.ownLID}}
			key := cli.BuildMessageKey(tc.chat, tc.sender, "3EB0TEST")
			if key.GetFromMe() != tc.fromMe {
				t.Fatalf("FromMe = %v, want %v", key.GetFromMe(), tc.fromMe)
			}
			if key.GetParticipant() != tc.participant {
				t.Fatalf("Participant = %q, want %q", key.GetParticipant(), tc.participant)
			}
		})
	}
}
