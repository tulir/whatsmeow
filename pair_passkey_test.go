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

	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/keys"
)

func TestSendPasskeyNilChecks(t *testing.T) {
	var nilCli *Client
	if err := nilCli.SendPasskeyResponse(context.Background(), &types.WebAuthnResponse{}); !errors.Is(err, ErrClientIsNil) {
		t.Fatalf("nil client SendPasskeyResponse() = %v, want %v", err, ErrClientIsNil)
	}
	if err := nilCli.SendPasskeyConfirmation(context.Background()); !errors.Is(err, ErrClientIsNil) {
		t.Fatalf("nil client SendPasskeyConfirmation() = %v, want %v", err, ErrClientIsNil)
	}

	cli := NewClient(&store.Device{}, nil)
	if err := cli.SendPasskeyResponse(context.Background(), nil); err == nil {
		t.Fatal("SendPasskeyResponse(nil) = nil, want error")
	}
}

func TestFinishPasskeyContinuationDoesNotMutateOriginalCacheOrNonceBackingArray(t *testing.T) {
	cli := NewClient(&store.Device{}, nil)
	var gotEvent *events.PairPasskeyConfirmation
	cli.AddEventHandler(func(evt any) {
		if e, ok := evt.(*events.PairPasskeyConfirmation); ok {
			gotEvent = e
		}
	})

	nonceBacking := make([]byte, 32, 96)
	for i := range nonceBacking {
		nonceBacking[i] = byte(i + 1)
	}
	sentinel := bytes.Repeat([]byte{0xAA}, 32)
	copy(nonceBacking[32:64], sentinel)

	origCache := &passkeyLinkingCache{
		keyPair:        keys.NewKeyPair(),
		companionNonce: nonceBacking[:32],
		pairingRef:     "ref-123",
		deviceType:     waCompanionReg.DeviceProps_DESKTOP,
	}
	cli.passkeyLinkingCache.Store(origCache)

	primaryIdent := &waCompanionReg.PrimaryEphemeralIdentity{
		PublicKey: bytes.Repeat([]byte{0x55}, 32),
		Nonce:     bytes.Repeat([]byte{0x77}, 32),
	}
	sharedSecret := bytes.Repeat([]byte{0x33}, 32)

	if err := cli.finishPasskeyContinuation(origCache, sharedSecret, primaryIdent); err != nil {
		t.Fatalf("finishPasskeyContinuation() error = %v", err)
	}
	if origCache.encryptionKey != nil {
		t.Fatal("finishPasskeyContinuation mutated original passkeyLinkingCache.encryptionKey in place")
	}
	loaded := cli.passkeyLinkingCache.Load()
	if loaded == nil || loaded == origCache || len(loaded.encryptionKey) != 32 {
		t.Fatalf("expected updated passkeyLinkingCache pointer with 32-byte key, got %+v", loaded)
	}
	if !bytes.Equal(nonceBacking[32:64], sentinel) {
		t.Fatal("finishPasskeyContinuation mutated backing array of companionNonce via append")
	}
	if gotEvent == nil || len(gotEvent.Code) != 9 || gotEvent.Code[4] != '-' {
		t.Fatalf("unexpected PairPasskeyConfirmation event: %+v", gotEvent)
	}
}

func TestFinishPasskeyContinuationDetectsConcurrentCacheReplacement(t *testing.T) {
	cli := NewClient(&store.Device{}, nil)
	oldCache := &passkeyLinkingCache{
		keyPair:        keys.NewKeyPair(),
		companionNonce: bytes.Repeat([]byte{0x11}, 32),
		pairingRef:     "old-ref",
	}
	newCache := &passkeyLinkingCache{
		keyPair:        keys.NewKeyPair(),
		companionNonce: bytes.Repeat([]byte{0x22}, 32),
		pairingRef:     "new-ref",
	}
	cli.passkeyLinkingCache.Store(newCache)

	primaryIdent := &waCompanionReg.PrimaryEphemeralIdentity{
		PublicKey: bytes.Repeat([]byte{0x55}, 32),
		Nonce:     bytes.Repeat([]byte{0x77}, 32),
	}
	err := cli.finishPasskeyContinuation(oldCache, bytes.Repeat([]byte{0x33}, 32), primaryIdent)
	if err == nil {
		t.Fatal("expected error when passkeyLinkingCache was replaced concurrently")
	}
	if cli.passkeyLinkingCache.Load() != newCache {
		t.Fatal("concurrently stored passkeyLinkingCache was overwritten")
	}
}
