// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package sqlstore

import (
	"context"
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

func TestPutDeviceRejectsIncompleteDevice(t *testing.T) {
	ctx := context.Background()
	c := &Container{}
	jid := types.NewADJID("1234567890", 0, 1)

	beforePairing := c.NewDevice()
	beforePairing.ID = &jid

	missingNoiseKey := c.NewDevice()
	missingNoiseKey.ID = &jid
	missingNoiseKey.Account = &waAdv.ADVSignedDeviceIdentity{}
	missingNoiseKey.NoiseKey = nil

	missingSignature := c.NewDevice()
	missingSignature.ID = &jid
	missingSignature.Account = &waAdv.ADVSignedDeviceIdentity{}
	missingSignature.SignedPreKey.Signature = nil

	cases := []struct {
		name    string
		device  *store.Device
		wantErr error
	}{
		{name: "nil device", device: nil, wantErr: ErrDeviceNotReady},
		{name: "missing jid", device: &store.Device{}, wantErr: ErrDeviceIDMustBeSet},
		{name: "jid without account or keys", device: &store.Device{ID: &jid}, wantErr: ErrDeviceNotReady},
		{name: "new device before pairing", device: beforePairing, wantErr: ErrDeviceNotReady},
		{name: "missing noise key", device: missingNoiseKey, wantErr: ErrDeviceNotReady},
		{name: "missing signed prekey signature", device: missingSignature, wantErr: ErrDeviceNotReady},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("PutDevice panicked: %v", r)
				}
			}()
			err := c.PutDevice(ctx, tc.device)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("PutDevice() = %v, want %v", err, tc.wantErr)
			}
			if tc.device != nil && tc.device.Initialized {
				t.Fatal("incomplete device was initialized")
			}
		})
	}
}
