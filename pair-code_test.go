package whatsmeow

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

func TestGenerateCompanionEphemeralKeyWithCustomCode(t *testing.T) {
	const code = "REDXMINI"
	keyPair, wrapped, err := generateCompanionEphemeralKeyWithCode(code)
	if err != nil {
		t.Fatalf("generate custom pairing payload: %v", err)
	}
	if len(wrapped) != 80 {
		t.Fatalf("wrapped payload length = %d, want 80", len(wrapped))
	}

	key := pbkdf2.Key([]byte(code), wrapped[:32], 2<<16, 32, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("create AES cipher: %v", err)
	}
	decoded := make([]byte, 32)
	cipher.NewCTR(block, wrapped[32:48]).XORKeyStream(decoded, wrapped[48:80])
	if !bytes.Equal(decoded, keyPair.Pub[:]) {
		t.Fatal("custom pairing code did not unwrap the companion ephemeral public key")
	}
}
