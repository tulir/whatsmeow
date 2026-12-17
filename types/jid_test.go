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

func TestParseJID_Valid(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		want  types.JID
	}{
		{"Regular", "123456@s.whatsapp.net", types.JID{User: "123456", Server: "s.whatsapp.net"}},
		{"Group", "123-456@g.us", types.JID{User: "123-456", Server: "g.us"}},
		{"ServerOnly", "s.whatsapp.net", types.JID{Server: "s.whatsapp.net"}},
		{"Empty", "", types.JID{}},
		{"AgentAndDevice", "123.2:5@s.whatsapp.net", types.JID{User: "123", RawAgent: 2, Device: 5, Server: "s.whatsapp.net"}},
		{"AgentOnly", "123.2@s.whatsapp.net", types.JID{User: "123", RawAgent: 2, Server: "s.whatsapp.net"}},
		{"DeviceOnly", "123:5@s.whatsapp.net", types.JID{User: "123", Device: 5, Server: "s.whatsapp.net"}},
		{"MinAgentAndDevice", "123.0:0@s.whatsapp.net", types.JID{User: "123", Server: "s.whatsapp.net"}},
		{"MaxAgent", "123.255@s.whatsapp.net", types.JID{User: "123", RawAgent: 255, Server: "s.whatsapp.net"}},
		{"MaxDevice", "123:65535@s.whatsapp.net", types.JID{User: "123", Device: 65535, Server: "s.whatsapp.net"}},
		{"MaxAgentAndDevice", "123.255:65535@s.whatsapp.net", types.JID{User: "123", RawAgent: 255, Device: 65535, Server: "s.whatsapp.net"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := types.ParseJID(tc.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestParseJID_RoundTrip(t *testing.T) {
	for _, input := range []string{
		"123456@s.whatsapp.net",
		"123-456@g.us",
		"s.whatsapp.net",
		"123.2:5@s.whatsapp.net",
		"123.255:65535@s.whatsapp.net",
		"123:5@s.whatsapp.net",
		"123:65535@s.whatsapp.net",
	} {
		t.Run(input, func(t *testing.T) {
			jid, err := types.ParseJID(input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if jid.String() != input {
				t.Errorf("String() = %q, want %q", jid.String(), input)
			}
			reparsed, err := types.ParseJID(jid.String())
			if err != nil {
				t.Fatalf("unexpected reparse error: %v", err)
			}
			if reparsed != jid {
				t.Errorf("reparsed %#v, want %#v", reparsed, jid)
			}
		})
	}
	t.Run("AgentOnlyNormalizesDevice", func(t *testing.T) {
		jid, err := types.ParseJID("123.2@s.whatsapp.net")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		reparsed, err := types.ParseJID(jid.String())
		if err != nil {
			t.Fatalf("unexpected reparse error: %v", err)
		}
		if reparsed != jid {
			t.Errorf("reparsed %#v, want %#v", reparsed, jid)
		}
	})
}

func TestParseJID_Invalid(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
	}{
		{"MultipleAt", "123@s.whatsapp.net@g.us"},
		{"MultipleAtEmptyParts", "@@"},
		{"MultipleDots", "1.2.3@s.whatsapp.net"},
		{"MultipleColons", "123:1:2@s.whatsapp.net"},
		{"MultipleColonsWithAgent", "123.1:2:3@s.whatsapp.net"},
		{"NegativeAgent", "123.-1@s.whatsapp.net"},
		{"NegativeAgentWithDevice", "123.-1:5@s.whatsapp.net"},
		{"OverflowAgent", "123.256@s.whatsapp.net"},
		{"HugeAgent", "123.99999999999999999999@s.whatsapp.net"},
		{"NonNumericAgent", "123.abc@s.whatsapp.net"},
		{"EmptyAgent", "123.@s.whatsapp.net"},
		{"NegativeDevice", "123:-1@s.whatsapp.net"},
		{"NegativeDeviceWithAgent", "123.1:-1@s.whatsapp.net"},
		{"OverflowDevice", "123:65536@s.whatsapp.net"},
		{"OverflowDeviceWithAgent", "123.1:65536@s.whatsapp.net"},
		{"HugeDevice", "123:99999999999999999999@s.whatsapp.net"},
		{"NonNumericDevice", "123:abc@s.whatsapp.net"},
		{"NonNumericDeviceWithAgent", "123.1:abc@s.whatsapp.net"},
		{"EmptyDevice", "123:@s.whatsapp.net"},
		{"PlusAgent", "123.+2@s.whatsapp.net"},
		{"PlusAgentWithDevice", "123.+2:5@s.whatsapp.net"},
		{"PlusDeviceWithAgent", "123.2:+5@s.whatsapp.net"},
		{"PlusDevice", "123:+5@s.whatsapp.net"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := types.ParseJID(tc.input)
			if err == nil {
				t.Error("expected error, got nil")
			}
			if got != types.EmptyJID {
				t.Errorf("got %#v, want EmptyJID", got)
			}
		})
	}
}
