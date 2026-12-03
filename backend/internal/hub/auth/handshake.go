package auth

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/mldsa"
	"crypto/sha256"
	"fmt"
)

// Used during the WebSocket handshake to prove hub identity to the agent.

var (
	handshakePrivKey      ed25519.PrivateKey
	handshakeMLDSAPrivKey *mldsa.PrivateKey
)

func initHandshake(appSecret string) error {
	seed, err := hkdf.Key(sha256.New, []byte(appSecret), nil, "HANDSHAKE_SIGNING_KEY", ed25519.SeedSize)
	if err != nil {
		return fmt.Errorf("auth.initHandshake: %w", err)
	}
	handshakePrivKey = ed25519.NewKeyFromSeed(seed)

	mldsaSeed, err := hkdf.Key(sha256.New, []byte(appSecret), nil, "HANDSHAKE_SIGNING_KEY_MLDSA", mldsa.PrivateKeySize)
	if err != nil {
		return fmt.Errorf("auth.initHandshake: %w", err)
	}
	handshakeMLDSAPrivKey, err = mldsa.NewPrivateKey(mldsa.MLDSA65(), mldsaSeed)
	if err != nil {
		return fmt.Errorf("auth.initHandshake: %w", err)
	}
	return nil
}

func SignHandshake(payload []byte) (signature, mldsaSignature []byte, err error) {
	mldsaSignature, err = handshakeMLDSAPrivKey.Sign(nil, payload, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("auth.SignHandshake: %w", err)
	}
	return ed25519.Sign(handshakePrivKey, payload), mldsaSignature, nil
}

func HandshakeMLDSAPublicKey() []byte {
	return handshakeMLDSAPrivKey.PublicKey().Bytes()
}
