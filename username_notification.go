// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"encoding/json"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func parseUsernameNotificationLID(raw string) (types.JID, error) {
	if raw == "" {
		return types.EmptyJID, fmt.Errorf("missing LID")
	} else if !strings.ContainsRune(raw, '@') {
		return types.NewJID(raw, types.HiddenUserServer), nil
	}
	jid, err := types.ParseJID(raw)
	if err != nil {
		return types.EmptyJID, err
	} else if jid.Server != types.HiddenUserServer {
		return types.EmptyJID, fmt.Errorf("unexpected non-LID JID %s", jid)
	}
	return jid.ToNonAD(), nil
}

type usernameNotificationData struct {
	Set *struct {
		LID      string `json:"lid"`
		Username string `json:"username"`
	} `json:"xwa2_notify_username_on_change"`
	Delete *struct {
		LID         string `json:"lid"`
		DisplayName string `json:"display_name"`
	} `json:"xwa2_notify_username_delete"`
	SideSub *struct {
		Hash string `json:"hash"`
	} `json:"xwa2_notify_username_on_update_side_sub"`
	AccountSync *struct {
		LID  string `json:"lid_jid"`
		Info *struct {
			Username string `json:"username"`
			State    string `json:"state"`
			PIN      string `json:"pin"`
			Context  string `json:"context"`
		} `json:"username_info"`
	} `json:"xwa2_notify_wa_user"`
}

// handleUsernameMexNotification handles username mex notifications. It returns false if the operation isn't one.
func (cli *Client) handleUsernameMexNotification(mnd events.MexNotificationData, payload []byte) bool {
	switch mnd.OpName {
	case "UsernameSetNotification", "UsernameDeleteNotification", "UsernameUpdateNotification", "AccountSyncUsernameNotification":
	default:
		return false
	}
	var wrapper struct {
		Data *usernameNotificationData `json:"data"`
	}
	if err := json.Unmarshal(payload, &wrapper); err != nil {
		cli.Log.Warnf("Failed to parse %s notification: %v", mnd.OpName, err)
		return true
	} else if wrapper.Data == nil {
		cli.Log.Warnf("%s notification has no data", mnd.OpName)
		return true
	}
	data := wrapper.Data
	switch {
	case mnd.OpName == "UsernameSetNotification" && data.Set != nil:
		lid, err := parseUsernameNotificationLID(data.Set.LID)
		if err != nil {
			cli.Log.Warnf("Invalid LID in username set notification: %v", err)
			return true
		}
		cli.dispatchEvent(&events.UsernameSet{Mex: mnd, LID: lid, Username: data.Set.Username})
	case mnd.OpName == "UsernameDeleteNotification" && data.Delete != nil:
		lid, err := parseUsernameNotificationLID(data.Delete.LID)
		if err != nil {
			cli.Log.Warnf("Invalid LID in username delete notification: %v", err)
			return true
		}
		cli.dispatchEvent(&events.UsernameDelete{Mex: mnd, LID: lid, DisplayName: data.Delete.DisplayName})
	case mnd.OpName == "UsernameUpdateNotification" && data.SideSub != nil:
		// This only has a hash of the contact, which can't be mapped back to a user here.
		cli.Log.Debugf("Received username update notification for contact hash %s", data.SideSub.Hash)
	case mnd.OpName == "AccountSyncUsernameNotification" && data.AccountSync != nil:
		cli.handleOwnUsernameNotification(mnd, data)
	default:
		cli.Log.Warnf("%s notification is missing its payload", mnd.OpName)
	}
	return true
}

func (cli *Client) handleOwnUsernameNotification(mnd events.MexNotificationData, data *usernameNotificationData) {
	sync := data.AccountSync
	lid, err := parseUsernameNotificationLID(sync.LID)
	if err != nil {
		cli.Log.Warnf("Invalid LID in own username notification: %v", err)
		return
	} else if ownLID := cli.getOwnLID(); ownLID.IsEmpty() || lid != ownLID.ToNonAD() {
		cli.Log.Warnf("Ignoring own username notification for %s, which isn't our LID", lid)
		return
	}
	evt := &events.OwnUsernameUpdate{Mex: mnd, LID: lid}
	if sync.Info != nil {
		evt.Info = &events.UsernameInfo{
			Username: sync.Info.Username,
			State:    sync.Info.State,
			PIN:      sync.Info.PIN,
		}
		evt.Revoked = sync.Info.Context == "REVOKED"
	}
	cli.dispatchEvent(evt)
}
