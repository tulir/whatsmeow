// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

var (
	// ErrUsernameNotFound is returned by ResolveUsername if no user has the given username.
	ErrUsernameNotFound = errors.New("username not found")
	// ErrUsernameKeyRequestorRateLimited is returned by ResolveUsername if this account tried too many username keys.
	ErrUsernameKeyRequestorRateLimited = errors.New("too many username key attempts from this account")
	// ErrUsernameKeyRequesteeRateLimited is returned by ResolveUsername if the user's username key was tried too many times.
	ErrUsernameKeyRequesteeRateLimited = errors.New("too many username key attempts for that user")
)

// usernameKeyRegex is the default value of WhatsApp's username_key_regex config.
var usernameKeyRegex = regexp.MustCompile(`^([0-9]{4}|[A-Z0-9]{6})$`)

// usyncContactError returns the error the server put in the <result><contact> node of a usync response, if any.
// Username lookups that try too many keys fail this way with codes 42901 and 42902.
func usyncContactError(usync *waBinary.Node) error {
	errNode, ok := usync.GetOptionalChildByTag("result", "contact", "error")
	if !ok {
		return nil
	}
	ag := errNode.AttrGetter()
	iqErr := &IQError{Code: ag.OptionalInt("code"), Text: ag.OptionalString("text")}
	switch iqErr.Code {
	case 42901:
		return fmt.Errorf("%w: %w", ErrUsernameKeyRequestorRateLimited, iqErr)
	case 42902:
		return fmt.Errorf("%w: %w", ErrUsernameKeyRequesteeRateLimited, iqErr)
	}
	return fmt.Errorf("usync contact query failed: %w", iqErr)
}

func parseUsernameResolution(list *waBinary.Node) (types.UsernameResolution, error) {
	children := list.GetChildren()
	if len(children) != 1 || children[0].Tag != "user" {
		return types.UsernameResolution{}, ErrUsernameNotFound
	}
	user := children[0]
	contact := user.GetChildByTag("contact")
	contactAttrs := contact.AttrGetter()
	if contactAttrs.OptionalString("type") == "out" {
		return types.UsernameResolution{}, ErrUsernameNotFound
	}
	lid := user.AttrGetter().OptionalJIDOrEmpty("jid").ToNonAD()
	if lid.IsEmpty() {
		return types.UsernameResolution{KeyRequired: true}, nil
	} else if lid.Server != types.HiddenUserServer {
		return types.UsernameResolution{}, fmt.Errorf("username resolved to non-LID JID %s", lid)
	}
	return types.UsernameResolution{
		LID:      lid,
		Username: contactAttrs.OptionalString("username"),
	}, nil
}

// ResolveUsername finds the LID of the user with the given username. A leading @ is ignored.
//
// If the user has a username key, it must be given. Otherwise, the result has KeyRequired set.
// Keys are 4 digits or 6 uppercase letters and digits.
func (cli *Client) ResolveUsername(ctx context.Context, username, key string) (types.UsernameResolution, error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	if len(username) < 3 || len(username) > 35 {
		return types.UsernameResolution{}, fmt.Errorf("username must contain 3 to 35 characters")
	} else if key != "" && !usernameKeyRegex.MatchString(key) {
		return types.UsernameResolution{}, fmt.Errorf("username key must be 4 digits or 6 uppercase letters and digits")
	}
	resp, err := cli.usyncResponse(ctx, []types.JID{types.EmptyJID}, "query", "interactive", []waBinary.Node{
		{Tag: "contact", Attrs: waBinary.Attrs{"addressing_mode": "lid"}},
		{Tag: "business", Content: []waBinary.Node{{Tag: "verified_name"}}},
	}, UsyncQueryExtras{Username: username, UsernameKey: key})
	if err != nil {
		return types.UsernameResolution{}, err
	} else if err = usyncContactError(resp); err != nil {
		return types.UsernameResolution{}, err
	}
	list, ok := resp.GetOptionalChildByTag("list")
	if !ok {
		return types.UsernameResolution{}, &ElementMissingError{Tag: "list", In: "response to usync query"}
	}
	result, err := parseUsernameResolution(&list)
	if err != nil || result.KeyRequired {
		return result, err
	}
	if result.Username == "" {
		result.Username = username
	}
	return result, nil
}
