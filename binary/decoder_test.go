// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package binary

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"testing"

	"go.mau.fi/whatsmeow/binary/token"
	"go.mau.fi/whatsmeow/types"
)

// Prefix for a node with tag "ab" and a single attribute whose key is "k".
// The bytes appended after it form the attribute value.
var nodePrefix = []byte{token.List8, 3, token.Binary8, 2, 'a', 'b', token.Binary8, 1, 'k'}

func withPrefix(value ...byte) []byte {
	return append(append([]byte{}, nodePrefix...), value...)
}

func TestUnmarshalMalformed(t *testing.T) {
	str := func(s string) []byte {
		return append([]byte{token.Binary8, byte(len(s))}, s...)
	}
	cat := func(parts ...[]byte) []byte {
		return withPrefix(bytes.Join(parts, nil)...)
	}
	b := func(v ...byte) []byte { return v }

	tests := []struct {
		name    string
		input   []byte
		wantErr error
	}{
		{"packed8 odd flag with zero pairs", withPrefix(token.Nibble8, 0x80), ErrInvalidPackedLength},
		{"hex8 odd flag with zero pairs", withPrefix(token.Hex8, 0x80), ErrInvalidPackedLength},
		{"JID pair with nil server", cat(b(token.JIDPair), str("u"), b(token.ListEmpty)), ErrInvalidJIDType},
		{"JID pair with nil user and server", cat(b(token.JIDPair, token.ListEmpty, token.ListEmpty)), ErrInvalidJIDType},
		{"JID pair with list user", cat(b(token.JIDPair, token.List8, 0), str("s")), ErrInvalidJIDType},
		{"JID pair with list server", cat(b(token.JIDPair), str("u"), b(token.List8, 0)), ErrInvalidJIDType},
		{"interop JID with nil user", cat(b(token.InteropJID, token.ListEmpty, 0, 1, 0, 2), str(types.InteropServer)), ErrInvalidJIDType},
		{"interop JID with list user", cat(b(token.InteropJID, token.List8, 0, 0, 1, 0, 2), str(types.InteropServer)), ErrInvalidJIDType},
		{"FB JID with nil user", cat(b(token.FBJID, token.ListEmpty, 0, 1), str(types.MessengerServer)), ErrInvalidJIDType},
		{"FB JID with list user", cat(b(token.FBJID, token.List8, 0, 0, 1), str(types.MessengerServer)), ErrInvalidJIDType},
		{"AD JID with nil user", cat(b(token.ADJID, 0, 1, token.ListEmpty)), ErrInvalidJIDType},
		{"AD JID with list user", cat(b(token.ADJID, 0, 1, token.List8, 0)), ErrInvalidJIDType},
		{"empty input", []byte{}, io.EOF},
		{"truncated node", nodePrefix[:5], io.EOF},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("Unmarshal panicked: %v", r)
				}
			}()
			_, err := Unmarshal(tc.input)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected error %v, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestUnpackEmpty(t *testing.T) {
	for _, input := range [][]byte{nil, {}} {
		if _, err := Unpack(input); !errors.Is(err, ErrEmptyData) {
			t.Errorf("Unpack(%v): expected ErrEmptyData, got %v", input, err)
		}
	}
	out, err := Unpack([]byte{0, 1, 2})
	if err != nil || !reflect.DeepEqual(out, []byte{1, 2}) {
		t.Errorf("Unpack of uncompressed data = %v, %v", out, err)
	}
}

func TestJIDRoundTrip(t *testing.T) {
	jids := map[string]types.JID{
		"user":        types.NewJID("1234567890", types.DefaultUserServer),
		"server only": types.NewJID("", types.DefaultUserServer),
		"group":       types.NewJID("123456-789", types.GroupServer),
		"ad":          types.NewADJID("1234567890", 0, 5),
		"lid":         types.NewJID("123456789012", types.HiddenUserServer),
		"lid device":  {User: "123456789012", Device: 3, Server: types.HiddenUserServer},
		"interop":     {User: "abc", Device: 2, Integrator: 7, Server: types.InteropServer},
		"messenger":   {User: "abc", Device: 4, Server: types.MessengerServer},
	}
	for name, jid := range jids {
		t.Run(name, func(t *testing.T) {
			node := Node{
				Tag:   "iq",
				Attrs: Attrs{"to": jid},
			}
			data, err := Marshal(node)
			if err != nil {
				t.Fatalf("Marshal failed: %v", err)
			}
			got, err := Unmarshal(data[1:])
			if err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if !reflect.DeepEqual(got.Attrs["to"], jid) {
				t.Errorf("round trip mismatch: got %#v, want %#v", got.Attrs["to"], jid)
			}
		})
	}
}
