// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestCreateGroupRejectsHiddenSubGroupWithoutParent(t *testing.T) {
	hidden := types.GroupIsHiddenSub{IsHiddenSubGroup: true}
	for name, req := range map[string]ReqCreateGroup{
		"no linked parent": {Name: "test", GroupIsHiddenSub: hidden},
		"community": {
			Name:             "test",
			GroupParent:      types.GroupParent{IsParent: true},
			GroupIsHiddenSub: hidden,
		},
	} {
		t.Run(name, func(t *testing.T) {
			// The request must be rejected before anything is sent, so a zero client is enough.
			_, err := (&Client{}).CreateGroup(context.Background(), req)
			if !errors.Is(err, ErrHiddenSubGroupWithoutParent) {
				t.Fatalf("expected ErrHiddenSubGroupWithoutParent, got %v", err)
			}
		})
	}
}
