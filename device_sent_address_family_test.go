// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestIsOwnAccountDeviceAddressFamily(t *testing.T) {
	ownPN := types.NewJID("15550001111", types.DefaultUserServer)
	ownLID := types.NewJID("777000111222333", types.HiddenUserServer)

	cases := []struct {
		name   string
		jid    types.JID
		ownLID types.JID
		want   bool
	}{
		{
			name:   "own phone number",
			jid:    types.NewADJID("15550001111", 0, 3),
			ownLID: ownLID,
			want:   true,
		},
		{
			name:   "own hosted phone number",
			jid:    types.JID{User: "15550001111", Device: 2, Server: types.HostedServer},
			ownLID: ownLID,
			want:   true,
		},
		{
			name:   "own LID",
			jid:    types.NewADJID("777000111222333", types.LIDDomain, 4),
			ownLID: ownLID,
			want:   true,
		},
		{
			name:   "own hosted LID",
			jid:    types.JID{User: "777000111222333", Device: 1, Server: types.HostedLIDServer},
			ownLID: ownLID,
			want:   true,
		},
		{
			name:   "recipient phone number sharing digits with our LID",
			jid:    types.NewJID("777000111222333", types.DefaultUserServer),
			ownLID: ownLID,
			want:   false,
		},
		{
			name:   "recipient LID sharing digits with our phone number",
			jid:    types.NewJID("15550001111", types.HiddenUserServer),
			ownLID: ownLID,
			want:   false,
		},
		{
			name:   "recipient hosted LID sharing digits with our phone number",
			jid:    types.JID{User: "15550001111", Server: types.HostedLIDServer},
			ownLID: ownLID,
			want:   false,
		},
		{
			name: "LID while our LID is unknown",
			jid:  types.NewJID("777000111222333", types.HiddenUserServer),
			want: false,
		},
		{
			name:   "empty user",
			jid:    types.JID{Server: types.DefaultUserServer},
			ownLID: ownLID,
			want:   false,
		},
		{
			name:   "unrelated recipient",
			jid:    types.NewJID("15550002222", types.DefaultUserServer),
			ownLID: ownLID,
			want:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isOwnAccountDevice(tc.jid, ownPN, tc.ownLID); got != tc.want {
				t.Errorf("isOwnAccountDevice(%s) = %v, want %v", tc.jid, got, tc.want)
			}
		})
	}
}
