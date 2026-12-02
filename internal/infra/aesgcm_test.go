package infra

import "testing"

func TestAESGCMRoundTripAndTamperRejection(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	ciphertext, err := Encrypt(key, []byte("bot-token"))
	if err != nil {
		t.Fatal(err)
	}
	plaintext, err := Decrypt(key, ciphertext)
	if err != nil || string(plaintext) != "bot-token" {
		t.Fatalf("plaintext=%q err=%v", plaintext, err)
	}
	ciphertext[len(ciphertext)-1] ^= 1
	if _, err := Decrypt(key, ciphertext); err == nil {
		t.Fatal("expected tamper rejection")
	}
}

func TestEncryptionKeyValidation(t *testing.T) {
	if err := ValidateEncryptionKey([]byte("short")); err == nil {
		t.Fatal("expected key length error")
	}
}
