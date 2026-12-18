// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package gcmutil

import (
	"bytes"
	"errors"
	"testing"
)

var badIVs = map[string][]byte{
	"nil":   nil,
	"empty": {},
	"short": make([]byte, 11),
	"long":  make([]byte, 13),
}

func TestEncryptDecrypt_RoundTrip(t *testing.T) {
	key, iv := make([]byte, 32), make([]byte, 12)
	plaintext, aad := []byte("hello whatsmeow"), []byte("additional data")
	ct, err := Encrypt(key, iv, plaintext, aad)
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}
	pt, err := Decrypt(key, iv, ct, aad)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	if !bytes.Equal(pt, plaintext) {
		t.Errorf("got %q, want %q", pt, plaintext)
	}
}

func TestDecrypt_InvalidIV(t *testing.T) {
	key := make([]byte, 32)
	for name, iv := range badIVs {
		t.Run(name, func(t *testing.T) {
			pt, err := Decrypt(key, iv, make([]byte, 32), nil)
			if !errors.Is(err, ErrInvalidIVLength) {
				t.Errorf("expected ErrInvalidIVLength, got %v", err)
			}
			if pt != nil {
				t.Errorf("expected nil plaintext, got %x", pt)
			}
		})
	}
}

func TestEncrypt_InvalidIV(t *testing.T) {
	key := make([]byte, 32)
	for name, iv := range badIVs {
		t.Run(name, func(t *testing.T) {
			ct, err := Encrypt(key, iv, []byte("data"), nil)
			if !errors.Is(err, ErrInvalidIVLength) {
				t.Errorf("expected ErrInvalidIVLength, got %v", err)
			}
			if ct != nil {
				t.Errorf("expected nil ciphertext, got %x", ct)
			}
		})
	}
}
