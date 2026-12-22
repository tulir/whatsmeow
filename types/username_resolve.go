// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package types

// UsernameResolution is the result of Client.ResolveUsername.
type UsernameResolution struct {
	LID      JID
	Username string
	// KeyRequired is true if the user has a username key and the given key was empty or wrong.
	KeyRequired bool
}
