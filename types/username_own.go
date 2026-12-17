// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package types

// UsernameState is the state of the current user's username.
type UsernameState string

const (
	UsernameStateActive   UsernameState = "ACTIVE"
	UsernameStateReserved UsernameState = "RESERVED"
)

// OwnUsernameInfo contains the username settings of the current user.
type OwnUsernameInfo struct {
	Username string        `json:"username"`
	State    UsernameState `json:"state"`
	PIN      string        `json:"pin"` // The username key that others need to find the user by username.
}

// UsernameAvailability is the result of checking whether the current user can claim a username.
type UsernameAvailability struct {
	Available   bool
	Suggestions []string
}
