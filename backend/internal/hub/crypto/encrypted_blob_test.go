package crypto

import (
	"bytes"
	"testing"
)

func TestEncryptedBlobRoundTrip(t *testing.T) {
	previous := defaultCipher
	t.Cleanup(func() { SetDefault(previous) })
	if err := Init("test-secret-that-is-long-enough-32-chars"); err != nil {
		t.Fatal(err)
	}

	original := EncryptedBlob("\x00\xff\x80")
	value, err := original.Value()
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, ok := value.([]byte)
	if !ok || bytes.Equal(ciphertext, []byte(original)) {
		t.Fatalf("expected binary ciphertext, got %T", value)
	}
	var decoded EncryptedBlob
	if err := decoded.Scan(ciphertext); err != nil || decoded != original {
		t.Fatalf("binary round trip failed: %v", err)
	}

	ciphertext[len(ciphertext)-1] ^= 1
	if err := decoded.Scan(ciphertext); err == nil {
		t.Fatal("tampered BLOB was accepted")
	}

	empty, err := EncryptedBlob("").Value()
	if data, ok := empty.([]byte); err != nil || !ok || data == nil || len(data) != 0 {
		t.Fatalf("expected an empty BLOB, got %v (%v)", empty, err)
	}
	if err := decoded.Scan(empty); err != nil || decoded != "" {
		t.Fatalf("empty BLOB round trip failed: %v", err)
	}
}
