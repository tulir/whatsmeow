// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

func wrapEphemeral(msg *waE2E.Message) *waE2E.Message {
	return &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{Message: msg}}
}

func metaAttr(t *testing.T, content []waBinary.Node, key string) string {
	t.Helper()
	for _, node := range content {
		if node.Tag == "meta" {
			val, _ := node.Attrs[key].(string)
			return val
		}
	}
	t.Fatalf("no <meta> node in %v", content)
	return ""
}

func TestGetMessageContentWrappedPollVote(t *testing.T) {
	cli := &Client{}
	vote := &waE2E.Message{PollUpdateMessage: &waE2E.PollUpdateMessage{}}
	creation := &waE2E.Message{PollCreationMessage: &waE2E.PollCreationMessage{}}
	cases := []struct {
		name string
		msg  *waE2E.Message
		want string
	}{
		{"plain vote", vote, "vote"},
		{"ephemeral vote", wrapEphemeral(vote), "vote"},
		{"plain creation", creation, "creation"},
		{"ephemeral creation", wrapEphemeral(creation), "creation"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attrs := waBinary.Attrs{"type": getTypeFromMessage(tc.msg)}
			if attrs["type"] != "poll" {
				t.Fatalf("expected type poll, got %v", attrs["type"])
			}
			content := cli.getMessageContent(waBinary.Node{Tag: "enc"}, tc.msg, attrs, false, nodeExtraParams{})
			if got := metaAttr(t, content, "polltype"); got != tc.want {
				t.Fatalf("polltype = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGetMessageContentWrappedEventEdit(t *testing.T) {
	cli := &Client{}
	edit := &waE2E.Message{SecretEncryptedMessage: &waE2E.SecretEncryptedMessage{
		SecretEncType: waE2E.SecretEncryptedMessage_EVENT_EDIT.Enum(),
	}}
	creation := &waE2E.Message{EventMessage: &waE2E.EventMessage{}}
	cases := []struct {
		name string
		msg  *waE2E.Message
		want string
	}{
		{"plain edit", edit, "edit"},
		{"ephemeral edit", wrapEphemeral(edit), "edit"},
		{"plain creation", creation, "creation"},
		{"ephemeral creation", wrapEphemeral(creation), "creation"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attrs := waBinary.Attrs{"type": getTypeFromMessage(tc.msg)}
			if attrs["type"] != "event" {
				t.Fatalf("expected type event, got %v", attrs["type"])
			}
			content := cli.getMessageContent(waBinary.Node{Tag: "enc"}, tc.msg, attrs, false, nodeExtraParams{})
			if got := metaAttr(t, content, "event_type"); got != tc.want {
				t.Fatalf("event_type = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGetEditAttributeWrappedMessages(t *testing.T) {
	key := &waCommon.MessageKey{FromMe: new(true), ID: new("ABC")}
	edit := &waE2E.Message{EditedMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{
		ProtocolMessage: &waE2E.ProtocolMessage{
			Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
			Key:           key,
			EditedMessage: &waE2E.Message{Conversation: new("edited")},
		},
	}}}
	revoke := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_REVOKE.Enum(),
		Key:  key,
	}}
	adminRevoke := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_REVOKE.Enum(),
		Key:  &waCommon.MessageKey{FromMe: new(false), ID: new("ABC")},
	}}
	reactionRemoval := &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: new("")}}
	cases := []struct {
		name string
		msg  *waE2E.Message
		want types.EditAttribute
	}{
		{"edit", edit, types.EditAttributeMessageEdit},
		{"ephemeral edit", wrapEphemeral(edit), types.EditAttributeMessageEdit},
		{"revoke", revoke, types.EditAttributeSenderRevoke},
		{"ephemeral revoke", wrapEphemeral(revoke), types.EditAttributeSenderRevoke},
		{"admin revoke", adminRevoke, types.EditAttributeAdminRevoke},
		{"ephemeral admin revoke", wrapEphemeral(adminRevoke), types.EditAttributeAdminRevoke},
		{"reaction removal", reactionRemoval, types.EditAttributeSenderRevoke},
		{"ephemeral reaction removal", wrapEphemeral(reactionRemoval), types.EditAttributeSenderRevoke},
		{"plain text", &waE2E.Message{Conversation: new("hi")}, types.EditAttributeEmpty},
		{"ephemeral plain text", wrapEphemeral(&waE2E.Message{Conversation: new("hi")}), types.EditAttributeEmpty},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := getEditAttribute(tc.msg); got != tc.want {
				t.Fatalf("getEditAttribute() = %q, want %q", got, tc.want)
			}
		})
	}
}
