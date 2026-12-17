// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package appstate_test

import (
	"reflect"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
)

func TestBuildDeleteForMe(t *testing.T) {
	ts := time.Unix(1700000000, 0)
	user := types.NewJID("1234567890", types.DefaultUserServer)
	group := types.NewJID("120363000000000000", types.GroupServer)
	groupSender := types.NewJID("9876543210", types.DefaultUserServer)
	groupSenderDevice := types.NewADJID("9876543210", 0, 5)
	me := types.NewJID("5550001111", types.DefaultUserServer)

	tests := []struct {
		name        string
		target      types.JID
		sender      types.JID
		fromMe      bool
		deleteMedia bool
		wantIndex   []string
	}{
		{
			name:        "incoming 1:1 message",
			target:      user,
			sender:      user,
			fromMe:      false,
			deleteMedia: true,
			wantIndex:   []string{appstate.IndexDeleteMessageForMe, user.String(), "MSGID", "0", "0"},
		},
		{
			name:        "outgoing 1:1 message",
			target:      user,
			sender:      me,
			fromMe:      true,
			deleteMedia: false,
			wantIndex:   []string{appstate.IndexDeleteMessageForMe, user.String(), "MSGID", "1", "0"},
		},
		{
			name:        "incoming group message",
			target:      group,
			sender:      groupSenderDevice,
			fromMe:      false,
			deleteMedia: false,
			wantIndex:   []string{appstate.IndexDeleteMessageForMe, group.String(), "MSGID", "0", groupSender.String()},
		},
		{
			name:        "incoming group message without sender",
			target:      group,
			sender:      types.EmptyJID,
			fromMe:      false,
			deleteMedia: false,
			wantIndex:   []string{appstate.IndexDeleteMessageForMe, group.String(), "MSGID", "0", "0"},
		},
		{
			name:        "outgoing group message",
			target:      group,
			sender:      me,
			fromMe:      true,
			deleteMedia: true,
			wantIndex:   []string{appstate.IndexDeleteMessageForMe, group.String(), "MSGID", "1", "0"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			patch := appstate.BuildDeleteForMe(tc.target, tc.sender, "MSGID", tc.fromMe, ts, tc.deleteMedia)
			if patch.Type != appstate.WAPatchRegularHigh {
				t.Errorf("unexpected patch type %q", patch.Type)
			}
			if len(patch.Mutations) != 1 {
				t.Fatalf("expected 1 mutation, got %d", len(patch.Mutations))
			}
			mut := patch.Mutations[0]
			if !reflect.DeepEqual(mut.Index, tc.wantIndex) {
				t.Errorf("unexpected index %v, want %v", mut.Index, tc.wantIndex)
			}
			if mut.Version != 3 {
				t.Errorf("unexpected version %d", mut.Version)
			}
			action := mut.Value.GetDeleteMessageForMeAction()
			if action == nil {
				t.Fatal("delete message for me action is nil")
			}
			if action.DeleteMedia == nil {
				t.Fatal("deleteMedia is not set")
			}
			if action.GetDeleteMedia() != tc.deleteMedia {
				t.Errorf("unexpected deleteMedia %v", action.GetDeleteMedia())
			}
			if action.GetMessageTimestamp() != ts.Unix() {
				t.Errorf("unexpected message timestamp %d, want %d", action.GetMessageTimestamp(), ts.Unix())
			}
		})
	}
}
