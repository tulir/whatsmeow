// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waServerSync"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestFilterContacts(t *testing.T) {
	cli := &Client{}
	contactJID := types.NewJID("1234567890", types.DefaultUserServer)

	mutations := []appstate.Mutation{
		{Index: nil},
		{Index: []string{}},
		{Index: []string{appstate.IndexContact}},
		{
			Index: []string{appstate.IndexContact, contactJID.String()},
			Action: &waSyncAction.SyncActionValue{
				ContactAction: &waSyncAction.ContactAction{
					FirstName: proto.String("Alice"),
					FullName:  proto.String("Alice Smith"),
				},
			},
		},
		{Index: []string{appstate.IndexMute, contactJID.String()}},
	}

	filtered, contacts := cli.filterContacts(mutations)
	if len(contacts) != 1 {
		t.Fatalf("expected 1 contact, got %d", len(contacts))
	}
	if contacts[0].JID != contactJID || contacts[0].FirstName != "Alice" || contacts[0].FullName != "Alice Smith" {
		t.Fatalf("unexpected contact entry: %+v", contacts[0])
	}
	if len(filtered) != 4 {
		t.Fatalf("expected 4 remaining mutations, got %d", len(filtered))
	}
}

func TestDispatchAppStateShortIndex(t *testing.T) {
	cli := &Client{
		Log:   waLog.Noop,
		Store: &store.Device{},
	}
	ctx := context.Background()

	cases := []struct {
		name     string
		mutation appstate.Mutation
	}{
		{
			name: "empty index SET",
			mutation: appstate.Mutation{
				Operation: waServerSync.SyncdMutation_SET,
				Index:     nil,
			},
		},
		{
			name: "empty index REMOVE",
			mutation: appstate.Mutation{
				Operation: waServerSync.SyncdMutation_REMOVE,
				Index:     []string{},
			},
		},
		{
			name: "label_edit missing label ID",
			mutation: appstate.Mutation{
				Operation: waServerSync.SyncdMutation_SET,
				Index:     []string{appstate.IndexLabelEdit},
				Action: &waSyncAction.SyncActionValue{
					LabelEditAction: &waSyncAction.LabelEditAction{
						Name: proto.String("VIP"),
					},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evt := cli.dispatchAppState(ctx, appstate.WAPatchRegular, tc.mutation, false)
			if evt != nil {
				t.Fatalf("expected nil event for %s, got %#v", tc.name, evt)
			}
		})
	}
}

func TestDispatchAppStateLabelEdit(t *testing.T) {
	cli := &Client{
		Log:   waLog.Noop,
		Store: &store.Device{},
	}
	tsMillis := int64(1700000000000)
	act := &waSyncAction.LabelEditAction{
		Name: proto.String("Customers"),
	}
	evt := cli.dispatchAppState(context.Background(), appstate.WAPatchRegular, appstate.Mutation{
		Operation: waServerSync.SyncdMutation_SET,
		Index:     []string{appstate.IndexLabelEdit, "42"},
		Action: &waSyncAction.SyncActionValue{
			Timestamp:       proto.Int64(tsMillis),
			LabelEditAction: act,
		},
	}, true)

	labelEvt, ok := evt.(*events.LabelEdit)
	if !ok {
		t.Fatalf("expected *events.LabelEdit, got %T", evt)
	}
	if labelEvt.LabelID != "42" {
		t.Fatalf("expected LabelID %q, got %q", "42", labelEvt.LabelID)
	}
	if labelEvt.Action != act {
		t.Fatalf("unexpected LabelEditAction: %v", labelEvt.Action)
	}
	if !labelEvt.Timestamp.Equal(time.UnixMilli(tsMillis)) {
		t.Fatalf("unexpected timestamp: %v", labelEvt.Timestamp)
	}
	if !labelEvt.FromFullSync {
		t.Fatalf("expected FromFullSync=true")
	}
}
