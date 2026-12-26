// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waMmsRetry"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/gcmutil"
)

func baseMediaRetryNode(children ...waBinary.Node) *waBinary.Node {
	chatJID := types.NewJID("1234567890", types.DefaultUserServer)
	rmr := waBinary.Node{
		Tag: "rmr",
		Attrs: waBinary.Attrs{
			"jid":     chatJID,
			"from_me": "false",
		},
	}
	return &waBinary.Node{
		Tag: "receipt",
		Attrs: waBinary.Attrs{
			"id": "MSG123",
			"t":  "1700000000",
		},
		Content: append([]waBinary.Node{rmr}, children...),
	}
}

func TestParseMediaRetryNotificationErrorAttrValidation(t *testing.T) {
	t.Run("valid error code", func(t *testing.T) {
		node := baseMediaRetryNode(waBinary.Node{
			Tag:   "error",
			Attrs: waBinary.Attrs{"code": "2"},
		})
		evt, err := parseMediaRetryNotification(node)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if evt.Error == nil || evt.Error.Code != 2 {
			t.Fatalf("expected error code 2, got %+v", evt.Error)
		}
	})

	t.Run("missing error code", func(t *testing.T) {
		node := baseMediaRetryNode(waBinary.Node{Tag: "error"})
		if _, err := parseMediaRetryNotification(node); err == nil {
			t.Fatal("expected error when <error> tag has no code attribute")
		}
	})

	t.Run("non-integer error code", func(t *testing.T) {
		node := baseMediaRetryNode(waBinary.Node{
			Tag:   "error",
			Attrs: waBinary.Attrs{"code": "not-a-number"},
		})
		if _, err := parseMediaRetryNotification(node); err == nil {
			t.Fatal("expected error when <error> tag has non-integer code attribute")
		}
	})
}

func TestDecryptMediaRetryNotificationEmptyCiphertextWithError(t *testing.T) {
	mediaKey := make([]byte, 32)

	t.Run("not available on phone", func(t *testing.T) {
		evt := &events.MediaRetry{
			MessageID:  "MSG123",
			Ciphertext: []byte{},
			Error:      &events.MediaRetryError{Code: 2},
		}
		_, err := DecryptMediaRetryNotification(evt, mediaKey)
		if !errors.Is(err, ErrMediaNotAvailableOnPhone) {
			t.Fatalf("expected ErrMediaNotAvailableOnPhone, got %v", err)
		}
	})

	t.Run("unknown error code", func(t *testing.T) {
		evt := &events.MediaRetry{
			MessageID:  "MSG123",
			Ciphertext: []byte{},
			Error:      &events.MediaRetryError{Code: 3},
		}
		_, err := DecryptMediaRetryNotification(evt, mediaKey)
		if !errors.Is(err, ErrUnknownMediaRetryError) {
			t.Fatalf("expected ErrUnknownMediaRetryError, got %v", err)
		}
	})
}

func TestParseAndDecryptMediaRetryNotification(t *testing.T) {
	mediaKey := make([]byte, 32)
	for i := range mediaKey {
		mediaKey[i] = byte(i + 1)
	}
	iv := make([]byte, 12)
	for i := range iv {
		iv[i] = byte(i + 10)
	}
	directPath := "/v/t62.7118-24/test"
	res := waMmsRetry.MediaRetryNotification_SUCCESS
	plaintext, err := proto.Marshal(&waMmsRetry.MediaRetryNotification{
		StanzaID:   proto.String("MSG123"),
		DirectPath: &directPath,
		Result:     &res,
	})
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	ciphertext, err := gcmutil.Encrypt(getMediaRetryKey(mediaKey), iv, plaintext, []byte("MSG123"))
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}
	node := baseMediaRetryNode(waBinary.Node{
		Tag: "encrypt",
		Content: []waBinary.Node{
			{Tag: "enc_p", Content: ciphertext},
			{Tag: "enc_iv", Content: iv},
		},
	})
	evt, err := parseMediaRetryNotification(node)
	if err != nil {
		t.Fatalf("parseMediaRetryNotification failed: %v", err)
	}
	notif, err := DecryptMediaRetryNotification(evt, mediaKey)
	if err != nil {
		t.Fatalf("DecryptMediaRetryNotification failed: %v", err)
	}
	if notif.GetDirectPath() != directPath || notif.GetResult() != res {
		t.Fatalf("unexpected notification: %+v", notif)
	}
}
