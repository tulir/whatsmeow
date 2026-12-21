// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"testing"
	"time"

	"golang.org/x/crypto/pbkdf2"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/keys"
)

func TestGenerateCompanionEphemeralKeyPreservesPublicKey(t *testing.T) {
	kp, ephemeralKey, code := generateCompanionEphemeralKey()
	if len(ephemeralKey) != 80 {
		t.Fatalf("ephemeralKey length = %d, want 80", len(ephemeralKey))
	}

	expectedPub := keys.NewKeyPairFromPrivateKey(*kp.Priv).Pub
	if *kp.Pub != *expectedPub {
		t.Fatal("generateCompanionEphemeralKey mutated ephemeralKeyPair.Pub in place")
	}

	salt := ephemeralKey[0:32]
	iv := ephemeralKey[32:48]
	ciphertext := ephemeralKey[48:80]
	linkCodeKey := pbkdf2.Key([]byte(code), salt, 2<<16, 32, sha256.New)
	block, err := aes.NewCipher(linkCodeKey)
	if err != nil {
		t.Fatalf("aes.NewCipher() error = %v", err)
	}
	decryptedPub := make([]byte, 32)
	cipher.NewCTR(block, iv).XORKeyStream(decryptedPub, ciphertext)
	if !bytes.Equal(decryptedPub, expectedPub[:]) {
		t.Fatal("decrypted ephemeral public key does not match key pair public key")
	}
}

func TestHandlePairSuccessMissingIDDoesNotPanic(t *testing.T) {
	dev := &store.Device{
		IdentityKey:  keys.NewKeyPair(),
		NoiseKey:     keys.NewKeyPair(),
		AdvSecretKey: make([]byte, 32),
	}
	cli := NewClient(dev, nil)
	pairErrCh := make(chan *events.PairError, 1)
	cli.AddEventHandler(func(evt any) {
		if e, ok := evt.(*events.PairError); ok {
			pairErrCh <- e
		}
	})

	cli.handlePairSuccess(context.Background(), &waBinary.Node{
		Tag:   "iq",
		Attrs: waBinary.Attrs{},
	})

	select {
	case <-pairErrCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PairError from malformed pair-success node")
	}
}
