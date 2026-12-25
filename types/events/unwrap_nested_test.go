// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package events

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

func futureProof(msg *waE2E.Message) *waE2E.FutureProofMessage {
	return &waE2E.FutureProofMessage{Message: msg}
}

func TestUnwrapRawNestedWrappers(t *testing.T) {
	inner := func() *waE2E.Message { return &waE2E.Message{Conversation: proto.String("hello")} }
	cases := []struct {
		name  string
		raw   *waE2E.Message
		check func(t *testing.T, evt *Message)
	}{
		{
			name: "ephemeral inside view once",
			raw:  &waE2E.Message{ViewOnceMessage: futureProof(&waE2E.Message{EphemeralMessage: futureProof(inner())})},
			check: func(t *testing.T, evt *Message) {
				if !evt.IsViewOnce || !evt.IsEphemeral {
					t.Errorf("expected IsViewOnce and IsEphemeral, got %+v", evt)
				}
			},
		},
		{
			name: "ephemeral inside view once v2",
			raw:  &waE2E.Message{ViewOnceMessageV2: futureProof(&waE2E.Message{EphemeralMessage: futureProof(inner())})},
			check: func(t *testing.T, evt *Message) {
				if !evt.IsViewOnceV2 || !evt.IsEphemeral {
					t.Errorf("expected IsViewOnceV2 and IsEphemeral, got %+v", evt)
				}
			},
		},
		{
			name: "ephemeral inside document with caption",
			raw:  &waE2E.Message{DocumentWithCaptionMessage: futureProof(&waE2E.Message{EphemeralMessage: futureProof(inner())})},
			check: func(t *testing.T, evt *Message) {
				if !evt.IsDocumentWithCaption || !evt.IsEphemeral {
					t.Errorf("expected IsDocumentWithCaption and IsEphemeral, got %+v", evt)
				}
			},
		},
		{
			name: "ephemeral inside edited message",
			raw:  &waE2E.Message{EditedMessage: futureProof(&waE2E.Message{EphemeralMessage: futureProof(inner())})},
			check: func(t *testing.T, evt *Message) {
				if !evt.IsEdit || !evt.IsEphemeral {
					t.Errorf("expected IsEdit and IsEphemeral, got %+v", evt)
				}
			},
		},
		{
			name: "device sent inside ephemeral",
			raw: &waE2E.Message{EphemeralMessage: futureProof(&waE2E.Message{
				DeviceSentMessage: &waE2E.DeviceSentMessage{DestinationJID: proto.String("12345@s.whatsapp.net"), Message: inner()},
			})},
			check: func(t *testing.T, evt *Message) {
				if !evt.IsEphemeral {
					t.Errorf("expected IsEphemeral, got %+v", evt)
				}
				if evt.Info.DeviceSentMeta == nil || evt.Info.DeviceSentMeta.DestinationJID != "12345@s.whatsapp.net" {
					t.Errorf("expected DeviceSentMeta to be filled, got %+v", evt.Info.DeviceSentMeta)
				}
			},
		},
		{
			name: "three levels",
			raw: &waE2E.Message{ViewOnceMessage: futureProof(&waE2E.Message{
				DocumentWithCaptionMessage: futureProof(&waE2E.Message{EphemeralMessage: futureProof(inner())}),
			})},
			check: func(t *testing.T, evt *Message) {
				if !evt.IsViewOnce || !evt.IsDocumentWithCaption || !evt.IsEphemeral {
					t.Errorf("expected all wrapper flags, got %+v", evt)
				}
			},
		},
		{
			name: "view once inside ephemeral still works",
			raw:  &waE2E.Message{EphemeralMessage: futureProof(&waE2E.Message{ViewOnceMessage: futureProof(inner())})},
			check: func(t *testing.T, evt *Message) {
				if !evt.IsViewOnce || !evt.IsEphemeral {
					t.Errorf("expected IsViewOnce and IsEphemeral, got %+v", evt)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evt := (&Message{RawMessage: tc.raw}).UnwrapRaw()
			if got := evt.Message.GetConversation(); got != "hello" {
				t.Fatalf("expected inner conversation %q, got %q (message: %v)", "hello", got, evt.Message)
			}
			if evt.RawMessage != tc.raw {
				t.Errorf("RawMessage was modified")
			}
			tc.check(t, evt)
		})
	}
}

func TestUnwrapRawPlainAndSingleWrapper(t *testing.T) {
	plain := &waE2E.Message{Conversation: proto.String("plain")}
	evt := (&Message{RawMessage: plain}).UnwrapRaw()
	if evt.Message != plain || evt.IsEphemeral || evt.IsViewOnce {
		t.Fatalf("plain message should be unchanged, got %v", evt.Message)
	}

	evt = (&Message{RawMessage: &waE2E.Message{EphemeralMessage: futureProof(plain)}}).UnwrapRaw()
	if evt.Message != plain || !evt.IsEphemeral {
		t.Fatalf("single ephemeral wrapper not unwrapped correctly, got %v", evt.Message)
	}

	evt = (&Message{}).UnwrapRaw()
	if evt.Message != nil {
		t.Fatalf("nil raw message should stay nil, got %v", evt.Message)
	}
}

func TestUnwrapRawNestedKeepsMessageContextInfo(t *testing.T) {
	ctxInfo := &waE2E.MessageContextInfo{}
	raw := &waE2E.Message{
		MessageContextInfo: ctxInfo,
		ViewOnceMessage: futureProof(&waE2E.Message{
			EphemeralMessage: futureProof(&waE2E.Message{Conversation: proto.String("hello")}),
		}),
	}
	evt := (&Message{RawMessage: raw}).UnwrapRaw()
	if evt.Message.GetConversation() != "hello" {
		t.Fatalf("nested wrappers not unwrapped: %v", evt.Message)
	}
	if evt.Message.MessageContextInfo != ctxInfo {
		t.Fatalf("expected MessageContextInfo from the raw message to be copied")
	}
}

func TestUnwrapRawSelfReferencingWrapper(t *testing.T) {
	cycle := &waE2E.Message{}
	cycle.EphemeralMessage = futureProof(cycle)
	done := make(chan *Message, 1)
	go func() {
		done <- (&Message{RawMessage: cycle}).UnwrapRaw()
	}()
	select {
	case evt := <-done:
		if evt.Message != cycle {
			t.Fatalf("unexpected message %v", evt.Message)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("UnwrapRaw did not terminate on a self-referencing wrapper")
	}

	a := &waE2E.Message{}
	b := &waE2E.Message{ViewOnceMessage: futureProof(a)}
	a.EphemeralMessage = futureProof(b)
	done = make(chan *Message, 1)
	go func() {
		done <- (&Message{RawMessage: a}).UnwrapRaw()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("UnwrapRaw did not terminate on mutually referencing wrappers")
	}
}
