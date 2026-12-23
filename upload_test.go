// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"go.mau.fi/util/random"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/util/cbcutil"
)

func TestStickerPackThumbnailEncryption(t *testing.T) {
	packKey := random.Bytes(32)
	thumbnail := random.Bytes(1000)

	data, _, _, err := encryptMedia(thumbnail, packKey, MediaStickerPackThumbnail)
	if err != nil {
		t.Fatalf("failed to encrypt: %v", err)
	}
	ciphertext, mac := data[:len(data)-mediaHMACLength], data[len(data)-mediaHMACLength:]

	iv, cipherKey, macKey, _ := getMediaKeys(packKey, MediaStickerPackThumbnail)
	if err = validateMedia(iv, ciphertext, macKey, mac); err != nil {
		t.Fatalf("failed to validate with thumbnail info: %v", err)
	}
	decrypted, err := cbcutil.Decrypt(cipherKey, iv, ciphertext)
	if err != nil {
		t.Fatalf("failed to decrypt: %v", err)
	}
	if !bytes.Equal(decrypted, thumbnail) {
		t.Fatal("decrypted thumbnail doesn't match original")
	}

	iv, _, macKey, _ = getMediaKeys(packKey, MediaStickerPack)
	if err = validateMedia(iv, ciphertext, macKey, mac); !errors.Is(err, ErrInvalidMediaHMAC) {
		t.Fatalf("expected invalid HMAC with sticker pack info, got %v", err)
	}
}

func TestStickerPackThumbnailMappings(t *testing.T) {
	if mediaTypeToMMSType[MediaStickerPackThumbnail] != "thumbnail-sticker-pack" {
		t.Errorf("unexpected mms type %q", mediaTypeToMMSType[MediaStickerPackThumbnail])
	}
	name := (&waE2E.StickerPackMessage{}).ProtoReflect().Descriptor().Name()
	if classToThumbnailMediaType[name] != MediaStickerPackThumbnail {
		t.Errorf("unexpected thumbnail media type %q", classToThumbnailMediaType[name])
	}
}

func TestUploadWithMediaKeyInvalidLength(t *testing.T) {
	cli := &Client{}
	_, err := cli.UploadWithMediaKey(context.Background(), []byte("data"), make([]byte, 16), MediaStickerPackThumbnail)
	if !errors.Is(err, ErrInvalidMediaKeyLength) {
		t.Fatalf("expected ErrInvalidMediaKeyLength, got %v", err)
	}
}
