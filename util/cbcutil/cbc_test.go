// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package cbcutil_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"testing"

	"go.mau.fi/whatsmeow/util/cbcutil"
)

func testKey() []byte {
	return bytes.Repeat([]byte{0x42}, 32)
}

func TestEncrypt_DoesNotModifyBackingArray(t *testing.T) {
	for name, iv := range map[string][]byte{
		"nil iv":   nil,
		"given iv": bytes.Repeat([]byte{0x24}, aes.BlockSize),
	} {
		t.Run(name, func(t *testing.T) {
			for _, n := range []int{0, 1, 10, 15, 16, 17} {
				buf := make([]byte, 64)
				for i := range buf {
					buf[i] = byte(i + 1)
				}
				orig := bytes.Clone(buf)
				if _, err := cbcutil.Encrypt(testKey(), iv, buf[:n]); err != nil {
					t.Fatalf("encrypt failed for length %d: %v", n, err)
				}
				if !bytes.Equal(buf, orig) {
					t.Errorf("encrypt modified caller's buffer for length %d", n)
				}
			}
		})
	}
}

func TestEncryptDecrypt_RoundTrip(t *testing.T) {
	iv := bytes.Repeat([]byte{0x24}, aes.BlockSize)
	for _, n := range []int{0, 1, 15, 16, 17, 31, 32} {
		plaintext := make([]byte, n)
		for i := range plaintext {
			plaintext[i] = byte(i + 1)
		}
		for name, iv := range map[string][]byte{"nil iv": nil, "given iv": iv} {
			ciphertext, err := cbcutil.Encrypt(testKey(), iv, plaintext)
			if err != nil {
				t.Fatalf("encrypt failed for length %d (%s): %v", n, name, err)
			}
			var decIV []byte
			if iv == nil {
				decIV, ciphertext = ciphertext[:aes.BlockSize], ciphertext[aes.BlockSize:]
			} else {
				decIV = iv
			}
			decrypted, err := cbcutil.Decrypt(testKey(), decIV, ciphertext)
			if err != nil {
				t.Fatalf("decrypt failed for length %d (%s): %v", n, name, err)
			}
			if !bytes.Equal(decrypted, plaintext) {
				t.Errorf("round trip mismatch for length %d (%s)", n, name)
			}
		}
	}
}

func TestEncrypt_ValidPadding(t *testing.T) {
	iv := bytes.Repeat([]byte{0x24}, aes.BlockSize)
	block, err := aes.NewCipher(testKey())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 1, 15, 16, 17, 31, 32} {
		plaintext := make([]byte, n)
		for i := range plaintext {
			plaintext[i] = byte(i + 1)
		}
		ciphertext, err := cbcutil.Encrypt(testKey(), iv, plaintext)
		if err != nil {
			t.Fatalf("encrypt failed for length %d: %v", n, err)
		}
		raw := make([]byte, len(ciphertext))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(raw, ciphertext)
		padLen := aes.BlockSize - n%aes.BlockSize
		if len(raw) != n+padLen {
			t.Fatalf("unexpected decrypted length for length %d: %d", n, len(raw))
		}
		if !bytes.Equal(raw[:n], plaintext) {
			t.Errorf("plaintext prefix mismatch for length %d", n)
		}
		if !bytes.Equal(raw[n:], bytes.Repeat([]byte{byte(padLen)}, padLen)) {
			t.Errorf("invalid padding for length %d: %x", n, raw[n:])
		}
	}
}
