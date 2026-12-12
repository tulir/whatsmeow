// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package types

// DeviceAgent is a WhatsApp Business agent. DeviceID is -1 when unknown.
type DeviceAgent struct {
	ID       string
	Name     string
	DeviceID int32
	Deleted  bool
	IsMe     bool
}
