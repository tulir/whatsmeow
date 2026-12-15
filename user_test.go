// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"errors"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

func TestParseBusinessProfile(t *testing.T) {
	jid := types.NewJID("1234567890", types.DefaultUserServer)
	profile := func(attrs waBinary.Attrs, content ...waBinary.Node) *waBinary.Node {
		return &waBinary.Node{
			Tag:     "business_profile",
			Content: []waBinary.Node{{Tag: "profile", Attrs: attrs, Content: content}},
		}
	}
	email := waBinary.Node{Tag: "email", Content: []byte("user@example.com")}

	cli := &Client{}

	_, err := cli.parseBusinessProfile(&waBinary.Node{Tag: "business_profile"})
	if !errors.Is(err, ErrBusinessProfileNotFound) {
		t.Errorf("response without profile: got %v, want ErrBusinessProfileNotFound", err)
	}

	malformed := map[string]*waBinary.Node{
		"profile without jid":     profile(waBinary.Attrs{}, email),
		"profile with string jid": profile(waBinary.Attrs{"jid": "1234567890@s.whatsapp.net"}, email),
	}
	for name, node := range malformed {
		_, err = cli.parseBusinessProfile(node)
		if err == nil || errors.Is(err, ErrBusinessProfileNotFound) {
			t.Errorf("%s: got %v, want a parse error other than ErrBusinessProfileNotFound", name, err)
		}
	}

	parsed, err := cli.parseBusinessProfile(profile(waBinary.Attrs{"jid": jid}, email))
	if err != nil {
		t.Fatalf("valid profile: unexpected error %v", err)
	}
	if parsed.JID != jid || parsed.Email != "user@example.com" {
		t.Errorf("valid profile: got JID %s and email %q", parsed.JID, parsed.Email)
	}
}
