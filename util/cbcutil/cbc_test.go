// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package cbcutil

import (
	"bytes"
	"crypto/aes"
	"strings"
	"testing"
)

func TestInvalidIVLengthReturnsError(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	shortIV := []byte{1, 2, 3}
	ciphertext := bytes.Repeat([]byte{2}, aes.BlockSize)

	if _, err := Decrypt(key, shortIV, ciphertext); err == nil || !strings.Contains(err.Error(), "invalid IV length") {
		t.Fatalf("Decrypt() error = %v, want invalid IV length", err)
	}
	if _, err := Encrypt(key, shortIV, []byte("hello")); err == nil || !strings.Contains(err.Error(), "invalid IV length") {
		t.Fatalf("Encrypt() error = %v, want invalid IV length", err)
	}
	if err := DecryptFile(key, shortIV, nil); err == nil || !strings.Contains(err.Error(), "invalid IV length") {
		t.Fatalf("DecryptFile() error = %v, want invalid IV length", err)
	}
	if _, _, _, _, err := EncryptStream(key, shortIV, key, bytes.NewReader([]byte("hello")), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "invalid IV length") {
		t.Fatalf("EncryptStream() error = %v, want invalid IV length", err)
	}
}

func TestCBCRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	iv := bytes.Repeat([]byte{2}, aes.BlockSize)
	plaintext := []byte("round trip payload")

	ciphertext, err := Encrypt(key, iv, plaintext)
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}
	got, err := Decrypt(key, iv, ciphertext)
	if err != nil {
		t.Fatalf("Decrypt() error = %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("Decrypt() = %q, want %q", got, plaintext)
	}

	generated, err := Encrypt(key, nil, plaintext)
	if err != nil {
		t.Fatalf("Encrypt() with generated IV error = %v", err)
	}
	got, err = Decrypt(key, generated[:aes.BlockSize], generated[aes.BlockSize:])
	if err != nil {
		t.Fatalf("Decrypt() generated IV error = %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("Decrypt() generated IV = %q, want %q", got, plaintext)
	}
}
