// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow_test

import (
	"errors"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/gcmutil"
)

func TestDecryptMediaRetryNotification_InvalidIV(t *testing.T) {
	mediaKey := make([]byte, 32)
	for name, iv := range map[string][]byte{
		"nil":   nil,
		"short": make([]byte, 11),
	} {
		t.Run(name, func(t *testing.T) {
			evt := &events.MediaRetry{
				Ciphertext: make([]byte, 32),
				IV:         iv,
				MessageID:  "ABCDEF",
			}
			notif, err := whatsmeow.DecryptMediaRetryNotification(evt, mediaKey)
			if !errors.Is(err, gcmutil.ErrInvalidIVLength) {
				t.Errorf("expected ErrInvalidIVLength, got %v", err)
			}
			if notif != nil {
				t.Errorf("expected nil notification, got %v", notif)
			}
		})
	}
}
