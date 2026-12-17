// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

func TestGetTypeAndMediaTypeFromMessage(t *testing.T) {
	tests := []struct {
		name      string
		msg       *waE2E.Message
		wantType  string
		wantMedia string
	}{
		{
			name:      "sticker pack",
			msg:       &waE2E.Message{StickerPackMessage: &waE2E.StickerPackMessage{}},
			wantType:  "media",
			wantMedia: "sticker_pack",
		},
		{
			name:      "sticker",
			msg:       &waE2E.Message{StickerMessage: &waE2E.StickerMessage{}},
			wantType:  "media",
			wantMedia: "sticker",
		},
		{
			name:      "text",
			msg:       &waE2E.Message{Conversation: new(string)},
			wantType:  "text",
			wantMedia: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := getTypeFromMessage(tt.msg); got != tt.wantType {
				t.Errorf("getTypeFromMessage() = %q, want %q", got, tt.wantType)
			}
			if got := getMediaTypeFromMessage(tt.msg); got != tt.wantMedia {
				t.Errorf("getMediaTypeFromMessage() = %q, want %q", got, tt.wantMedia)
			}
		})
	}
}
