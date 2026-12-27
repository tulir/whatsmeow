// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

func TestParseMessageSourceFromMeAddressFamily(t *testing.T) {
	ownPN := types.NewJID("15550001111", types.DefaultUserServer)
	ownLID := types.NewJID("777000111222333", types.HiddenUserServer)

	cases := []struct {
		name     string
		ownLID   types.JID
		node     waBinary.Node
		fromMe   bool
		noPartic bool
	}{
		{
			name:   "group participant phone number sharing digits with our LID",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from":        types.NewJID("12345", types.GroupServer),
				"participant": types.NewJID(ownLID.User, types.DefaultUserServer),
			}},
		},
		{
			name:   "group participant LID sharing digits with our phone number",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from":        types.NewJID("12345", types.GroupServer),
				"participant": types.NewJID(ownPN.User, types.HiddenUserServer),
			}},
		},
		{
			name:   "direct sender phone number sharing digits with our LID",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from": types.NewJID(ownLID.User, types.DefaultUserServer),
			}},
		},
		{
			name:   "direct sender LID sharing digits with our phone number",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from": types.NewJID(ownPN.User, types.HiddenUserServer),
			}},
		},
		{
			name:     "grouped receipt without participant while our LID is unknown",
			noPartic: true,
			node: waBinary.Node{Tag: "receipt", Attrs: waBinary.Attrs{
				"from": types.NewJID("12345", types.GroupServer),
			}},
		},
		{
			name:   "own group participant by phone number",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from":        types.NewJID("12345", types.GroupServer),
				"participant": types.NewADJID(ownPN.User, 0, 3),
			}},
			fromMe: true,
		},
		{
			name:   "own group participant by LID",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from":        types.NewJID("12345", types.GroupServer),
				"participant": types.JID{User: ownLID.User, Server: types.HiddenUserServer, Device: 3},
			}},
			fromMe: true,
		},
		{
			name:   "own direct message from phone number",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from":      types.NewADJID(ownPN.User, 0, 2),
				"recipient": types.NewJID("15550002222", types.DefaultUserServer),
			}},
			fromMe: true,
		},
		{
			name:   "own direct message from LID",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from":      types.JID{User: ownLID.User, Server: types.HiddenUserServer, Device: 2},
				"recipient": types.NewJID("777000444555666", types.HiddenUserServer),
			}},
			fromMe: true,
		},
		{
			name:   "own direct message from hosted phone number",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from":      types.NewJID(ownPN.User, types.HostedServer),
				"recipient": types.NewJID("15550002222", types.DefaultUserServer),
			}},
			fromMe: true,
		},
		{
			name:   "own direct message from hosted LID",
			ownLID: ownLID,
			node: waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{
				"from":      types.NewJID(ownLID.User, types.HostedLIDServer),
				"recipient": types.NewJID("777000444555666", types.HiddenUserServer),
			}},
			fromMe: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := ownPN
			cli := &Client{Store: &store.Device{ID: &id, LID: tc.ownLID}}
			source, err := cli.parseMessageSource(&tc.node, !tc.noPartic && tc.node.Tag == "message" && tc.node.Attrs["from"].(types.JID).Server == types.GroupServer)
			if err != nil {
				t.Fatalf("parseMessageSource returned error: %v", err)
			}
			if source.IsFromMe != tc.fromMe {
				t.Fatalf("IsFromMe = %v, want %v", source.IsFromMe, tc.fromMe)
			}
		})
	}
}
