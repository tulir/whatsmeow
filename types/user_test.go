// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package types_test

import (
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestBlocklistIsBlocked(t *testing.T) {
	lid := types.NewJID("12345", types.HiddenUserServer)
	pn := types.NewJID("123456789", types.DefaultUserServer)
	otherLID := types.NewJID("67890", types.HiddenUserServer)
	otherPN := types.NewJID("987654321", types.DefaultUserServer)

	bl := &types.Blocklist{Items: []types.BlocklistItem{
		{LID: lid, PN: types.EmptyJID},
		{LID: types.EmptyJID, PN: pn},
	}}

	tests := []struct {
		name string
		bl   *types.Blocklist
		jid  types.JID
		want bool
	}{
		{"EmptyJIDWithEmptyFields", bl, types.EmptyJID, false},
		{"EmptyServerJID", bl, types.JID{User: "12345"}, false},
		{"NilBlocklist", nil, lid, false},
		{"NilBlocklistEmptyJID", nil, types.EmptyJID, false},
		{"EmptyBlocklist", &types.Blocklist{}, lid, false},
		{"MatchLID", bl, lid, true},
		{"MatchPN", bl, pn, true},
		{"UnblockedLID", bl, otherLID, false},
		{"UnblockedPN", bl, otherPN, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.bl.IsBlocked(tt.jid); got != tt.want {
				t.Errorf("IsBlocked(%v) = %v, want %v", tt.jid, got, tt.want)
			}
		})
	}
}

func TestBlocklistLIDs(t *testing.T) {
	lid1 := types.NewJID("12345", types.HiddenUserServer)
	lid2 := types.NewJID("67890", types.HiddenUserServer)
	pn := types.NewJID("123456789", types.DefaultUserServer)

	var nilBL *types.Blocklist
	if got := nilBL.LIDs(); got != nil {
		t.Errorf("nil Blocklist LIDs() = %v, want nil", got)
	}

	bl := &types.Blocklist{Items: []types.BlocklistItem{
		{LID: lid1, PN: pn},
		{LID: lid2, PN: types.EmptyJID},
	}}
	got := bl.LIDs()
	want := []types.JID{lid1, lid2}
	if len(got) != len(want) {
		t.Fatalf("LIDs() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("LIDs()[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}
