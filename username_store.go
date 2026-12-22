// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

func (cli *Client) storeContactUsernames(ctx context.Context, entries []store.ContactUsernameEntry) {
	if len(entries) == 0 {
		return
	}
	err := cli.Store.Contacts.PutManyContactUsernames(ctx, entries)
	if err != nil {
		cli.Log.Warnf("Failed to store usernames: %v", err)
	}
}

// appendUsernameForLID adds the username for the first LID in jids. Usernames are only stored for LIDs.
func appendUsernameForLID(entries []store.ContactUsernameEntry, username string, jids ...types.JID) []store.ContactUsernameEntry {
	if username == "" {
		return entries
	}
	for _, jid := range jids {
		if jid.Server == types.HiddenUserServer {
			return append(entries, store.ContactUsernameEntry{JID: jid.ToNonAD(), Username: username})
		}
	}
	return entries
}

// appendContactActionUsername adds the username from a contact app state action.
// The contact may be indexed by phone number, in which case the LID is in the action.
func appendContactActionUsername(entries []store.ContactUsernameEntry, jid types.JID, act *waSyncAction.ContactAction) []store.ContactUsernameEntry {
	if act.GetUsername() == "" {
		return entries
	}
	lid, _ := types.ParseJID(act.GetLidJID())
	return appendUsernameForLID(entries, act.GetUsername(), jid, lid)
}

// getContactUsernames collects the usernames from the contact mutations of an app state snapshot.
func getContactUsernames(mutations []appstate.Mutation) []store.ContactUsernameEntry {
	var entries []store.ContactUsernameEntry
	for _, mutation := range mutations {
		if mutation.Index[0] == appstate.IndexContact && len(mutation.Index) > 1 {
			jid, _ := types.ParseJID(mutation.Index[1])
			entries = appendContactActionUsername(entries, jid, mutation.Action.GetContactAction())
		}
	}
	return entries
}
