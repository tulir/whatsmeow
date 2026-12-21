// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

func TestBuildMessageReceiptAttrs(t *testing.T) {
	fromJID := types.NewJID("123456", types.HiddenUserServer)
	node := &waBinary.Node{
		Tag: "message",
		Attrs: waBinary.Attrs{
			"from":     fromJID,
			"category": "peer",
			"type":     "text",
		},
	}

	tests := []struct {
		name       string
		info       types.MessageInfo
		active     bool
		wantType   any
		hasTypeKey bool
	}{
		{
			name: "peer category with text type",
			info: types.MessageInfo{
				MessageSource: types.MessageSource{IsFromMe: true},
				ID:            "msg-peer-cat",
				Type:          "text",
				Category:      "peer",
			},
			active:     true,
			wantType:   string(types.ReceiptTypePeerMsg),
			hasTypeKey: true,
		},
		{
			name: "legacy peer_msg type",
			info: types.MessageInfo{
				MessageSource: types.MessageSource{IsFromMe: true},
				ID:            "msg-peer-type",
				Type:          "peer_msg",
			},
			active:     true,
			wantType:   string(types.ReceiptTypePeerMsg),
			hasTypeKey: true,
		},
		{
			name: "regular from-me message",
			info: types.MessageInfo{
				MessageSource: types.MessageSource{IsFromMe: true},
				ID:            "msg-sender",
				Type:          "text",
			},
			active:     true,
			wantType:   string(types.ReceiptTypeSender),
			hasTypeKey: true,
		},
		{
			name: "incoming active receipt",
			info: types.MessageInfo{
				ID:   "msg-in-active",
				Type: "text",
			},
			active:     true,
			hasTypeKey: false,
		},
		{
			name: "incoming inactive receipt",
			info: types.MessageInfo{
				ID:   "msg-in-inactive",
				Type: "text",
			},
			active:     false,
			wantType:   string(types.ReceiptTypeInactive),
			hasTypeKey: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attrs := buildMessageReceiptAttrs(&tt.info, node, tt.active)
			gotType, ok := attrs["type"]
			if ok != tt.hasTypeKey {
				t.Fatalf("type presence = %v, want %v (attrs=%v)", ok, tt.hasTypeKey, attrs)
			}
			if tt.hasTypeKey && gotType != tt.wantType {
				t.Fatalf("type = %v, want %v", gotType, tt.wantType)
			}
			if attrs["id"] != tt.info.ID {
				t.Fatalf("id = %v, want %v", attrs["id"], tt.info.ID)
			}
			if attrs["to"] != fromJID {
				t.Fatalf("to = %v, want %v", attrs["to"], fromJID)
			}
		})
	}
}

func TestBuildRetryReceiptAttrs(t *testing.T) {
	fromJID := types.NewJID("123456", types.HiddenUserServer)
	node := &waBinary.Node{
		Tag: "message",
		Attrs: waBinary.Attrs{
			"from": fromJID,
		},
	}

	tests := []struct {
		name         string
		info         types.MessageInfo
		wantCategory bool
	}{
		{
			name: "peer category from me",
			info: types.MessageInfo{
				MessageSource: types.MessageSource{IsFromMe: true},
				ID:            "retry-peer-cat",
				Type:          "text",
				Category:      "peer",
			},
			wantCategory: true,
		},
		{
			name: "legacy peer_msg type from me",
			info: types.MessageInfo{
				MessageSource: types.MessageSource{IsFromMe: true},
				ID:            "retry-peer-type",
				Type:          "peer_msg",
			},
			wantCategory: true,
		},
		{
			name: "regular from me",
			info: types.MessageInfo{
				MessageSource: types.MessageSource{IsFromMe: true},
				ID:            "retry-sender",
				Type:          "text",
			},
			wantCategory: false,
		},
		{
			name: "peer category not from me",
			info: types.MessageInfo{
				ID:       "retry-not-me",
				Type:     "text",
				Category: "peer",
			},
			wantCategory: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attrs := buildRetryReceiptAttrs(&tt.info, node)
			if attrs["type"] != "retry" {
				t.Fatalf("type = %v, want retry", attrs["type"])
			}
			cat, ok := attrs["category"]
			if ok != tt.wantCategory {
				t.Fatalf("category presence = %v, want %v (attrs=%v)", ok, tt.wantCategory, attrs)
			}
			if tt.wantCategory && cat != "peer" {
				t.Fatalf("category = %v, want peer", cat)
			}
		})
	}
}
