// Copyright (c) 2021 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func (cli *Client) handleCallEvent(ctx context.Context, node *waBinary.Node) {
	defer cli.maybeDeferredAck(ctx, node)()

	if len(node.GetChildren()) != 1 {
		cli.dispatchEvent(&events.UnknownCallEvent{Node: node})
		return
	}
	ag := node.AttrGetter()
	child := node.GetChildren()[0]
	cag := child.AttrGetter()
	basicMeta := types.BasicCallMeta{
		From:        ag.JID("from"),
		Timestamp:   ag.UnixTime("t"),
		CallCreator: cag.JID("call-creator"),
		CallID:      cag.String("call-id"),
		GroupJID:    cag.OptionalJIDOrEmpty("group-jid"),
	}
	callerPN := cag.OptionalJIDOrEmpty("caller_pn")
	callerLID := cag.OptionalJIDOrEmpty("caller_lid")
	var lidMappings []store.LIDMapping
	if cag.OptionalString("username") == "" {
		if basicMeta.From.Server == types.HiddenUserServer && callerPN.Server == types.DefaultUserServer {
			lidMappings = append(lidMappings, store.LIDMapping{LID: basicMeta.From.ToNonAD(), PN: callerPN.ToNonAD()})
		} else if basicMeta.From.Server == types.DefaultUserServer && callerLID.Server == types.HiddenUserServer {
			lidMappings = append(lidMappings, store.LIDMapping{LID: callerLID.ToNonAD(), PN: basicMeta.From.ToNonAD()})
		}
	}
	for _, infoTag := range []string{"group_info", "call_summary"} {
		if infoNode, ok := child.GetOptionalChildByTag(infoTag); ok {
			for _, userNode := range infoNode.GetChildrenByTag("user") {
				uag := userNode.AttrGetter()
				userJID := uag.OptionalJIDOrEmpty("jid")
				userPN := uag.OptionalJIDOrEmpty("user_pn")
				if userJID.Server == types.HiddenUserServer && userPN.Server == types.DefaultUserServer && uag.OptionalString("username") == "" {
					lidMappings = append(lidMappings, store.LIDMapping{LID: userJID.ToNonAD(), PN: userPN.ToNonAD()})
				}
			}
		}
	}
	if basicMeta.From.ToNonAD() == basicMeta.CallCreator.ToNonAD() {
		if basicMeta.CallCreator.Server == types.HiddenUserServer {
			basicMeta.CallCreatorAlt = callerPN
		} else {
			basicMeta.CallCreatorAlt = callerLID
		}
	} else if basicMeta.CallCreator.Server == types.HiddenUserServer {
		creatorNonAD := basicMeta.CallCreator.ToNonAD()
		for _, m := range lidMappings {
			if m.LID == creatorNonAD {
				basicMeta.CallCreatorAlt = m.PN
				break
			}
		}
	}
	if len(lidMappings) > 0 {
		err := cli.Store.LIDs.PutManyLIDMappings(ctx, lidMappings)
		if err != nil {
			cli.Log.Errorf("Failed to store LID mappings from call event: %v", err)
		}
	}
	switch child.Tag {
	case "offer":
		cli.dispatchEvent(&events.CallOffer{
			BasicCallMeta: basicMeta,
			CallRemoteMeta: types.CallRemoteMeta{
				RemotePlatform: ag.String("platform"),
				RemoteVersion:  ag.String("version"),
			},
			Data: &child,
		})
	case "offer_notice":
		cli.dispatchEvent(&events.CallOfferNotice{
			BasicCallMeta: basicMeta,
			Media:         cag.String("media"),
			Type:          cag.String("type"),
			Data:          &child,
		})
	case "relaylatency":
		cli.dispatchEvent(&events.CallRelayLatency{
			BasicCallMeta: basicMeta,
			Data:          &child,
		})
	case "accept":
		cli.dispatchEvent(&events.CallAccept{
			BasicCallMeta: basicMeta,
			CallRemoteMeta: types.CallRemoteMeta{
				RemotePlatform: ag.String("platform"),
				RemoteVersion:  ag.String("version"),
			},
			Data: &child,
		})
	case "preaccept":
		cli.dispatchEvent(&events.CallPreAccept{
			BasicCallMeta: basicMeta,
			CallRemoteMeta: types.CallRemoteMeta{
				RemotePlatform: ag.String("platform"),
				RemoteVersion:  ag.String("version"),
			},
			Data: &child,
		})
	case "transport":
		cli.dispatchEvent(&events.CallTransport{
			BasicCallMeta: basicMeta,
			CallRemoteMeta: types.CallRemoteMeta{
				RemotePlatform: ag.String("platform"),
				RemoteVersion:  ag.String("version"),
			},
			Data: &child,
		})
	case "terminate":
		cli.dispatchEvent(&events.CallTerminate{
			BasicCallMeta: basicMeta,
			Reason:        cag.String("reason"),
			Data:          &child,
		})
	case "reject":
		cli.dispatchEvent(&events.CallReject{
			BasicCallMeta: basicMeta,
			Data:          &child,
		})
	default:
		cli.dispatchEvent(&events.UnknownCallEvent{Node: node})
	}
}

// RejectCall reject an incoming call.
func (cli *Client) RejectCall(ctx context.Context, callFrom types.JID, callID string) error {
	ownID := cli.getOwnID()
	if ownID.IsEmpty() {
		return ErrNotLoggedIn
	}
	ownID, callFrom = ownID.ToNonAD(), callFrom.ToNonAD()
	rejectNode := waBinary.Node{
		Tag:     "reject",
		Attrs:   waBinary.Attrs{"call-id": callID, "call-creator": callFrom, "count": "0"},
		Content: nil,
	}
	return cli.sendNode(ctx, waBinary.Node{
		Tag:     "call",
		Attrs:   waBinary.Attrs{"id": cli.GenerateMessageID(), "from": ownID, "to": callFrom},
		Content: []waBinary.Node{rejectNode},
	})
}
