package agenttoken

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"strings"
	"testing"
)

func TestEncodeDecode_RoundTrip(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	mldsaKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate ML-DSA key: %v", err)
	}

	const jwt = "header.payload.signature"

	token, err := Encode(jwt, priv.Seed(), mldsaKey.Bytes())
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	gotJWT, gotKey, gotMLDSAKey, err := Decode(token)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if gotJWT != jwt {
		t.Errorf("gotJWT = %q, want %q", gotJWT, jwt)
	}
	if !gotKey.Public().(ed25519.PublicKey).Equal(pub) {
		t.Error("decoded signing key does not match original public key")
	}
	if !gotMLDSAKey.Equal(mldsaKey) {
		t.Error("decoded ML-DSA key does not match original key")
	}
}

func TestEncode_InvalidSeedLength(t *testing.T) {
	_, err := Encode("header.payload.signature", make([]byte, 10), make([]byte, mldsa.PrivateKeySize))
	if err == nil {
		t.Fatal("expected error for invalid seed length")
	}
	_, err = Encode("header.payload.signature", make([]byte, ed25519.SeedSize), make([]byte, 10))
	if err == nil {
		t.Fatal("expected error for invalid ML-DSA seed length")
	}
}

func TestDecode_MissingSegment(t *testing.T) {
	for _, token := range []string{
		"header.payload.signature",
		"header.payload.signature.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	} {
		_, _, _, err := Decode(token)
		if err == nil || !strings.Contains(err.Error(), "re-issue the agent token") {
			t.Errorf("Decode(%q): expected re-issue error, got %v", token, err)
		}
	}
}

func TestDecode_InvalidBase64Segment(t *testing.T) {
	_, _, _, err := Decode("header.payload.signature.not-valid-base64!!!.YWJj")
	if err == nil {
		t.Fatal("expected error for invalid base64 signing-key segment")
	}
}

func TestDecode_WrongSeedLength(t *testing.T) {
	// valid base64url but wrong decoded length
	const validSeed = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	for _, token := range []string{
		"header.payload.signature.YWJj." + validSeed,
		"header.payload.signature." + validSeed + ".YWJj",
	} {
		if _, _, _, err := Decode(token); err == nil {
			t.Errorf("Decode(%q): expected error for wrong seed length", token)
		}
	}
}
