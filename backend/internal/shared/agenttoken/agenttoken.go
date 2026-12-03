// Package agenttoken encodes/decodes the compound token an admin copies from the
// hub UI into an agent's AUTH_TOKEN: a signed JWT (used for HTTP/WS bearer auth)
// with the agent's Ed25519 and ML-DSA-65 handshake-signing seeds appended. The
// signing keys never travel over the wire again after this and the agent uses them
// locally to sign its KeyExchangeResponse during the WS handshake.
package agenttoken

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

func Encode(jwt string, signingSeed, mldsaSeed []byte) (string, error) {
	if len(signingSeed) != ed25519.SeedSize {
		return "", fmt.Errorf("agenttoken.Encode: signing seed must be %d bytes, got %d", ed25519.SeedSize, len(signingSeed))
	}
	if len(mldsaSeed) != mldsa.PrivateKeySize {
		return "", fmt.Errorf("agenttoken.Encode: ML-DSA seed must be %d bytes, got %d", mldsa.PrivateKeySize, len(mldsaSeed))
	}
	return strings.Join([]string{jwt, base64.RawURLEncoding.EncodeToString(signingSeed), base64.RawURLEncoding.EncodeToString(mldsaSeed)}, "."), nil
}

func Decode(token string) (jwt string, signingKey ed25519.PrivateKey, mldsaKey *mldsa.PrivateKey, err error) {
	parts := strings.Split(token, ".")
	if len(parts) != 5 {
		return "", nil, nil, errors.New("token is missing signing-key segments, re-issue the agent token from the hub")
	}

	seed, err := decodeSeed(parts[3], ed25519.SeedSize)
	if err != nil {
		return "", nil, nil, fmt.Errorf("agenttoken.Decode: signing-key segment: %w", err)
	}

	mldsaSeed, err := decodeSeed(parts[4], mldsa.PrivateKeySize)
	if err != nil {
		return "", nil, nil, fmt.Errorf("agenttoken.Decode: ML-DSA key segment: %w", err)
	}
	mldsaKey, err = mldsa.NewPrivateKey(mldsa.MLDSA65(), mldsaSeed)
	if err != nil {
		return "", nil, nil, fmt.Errorf("agenttoken.Decode: ML-DSA key segment: %w", err)
	}

	return strings.Join(parts[:3], "."), ed25519.NewKeyFromSeed(seed), mldsaKey, nil
}

func decodeSeed(segment string, size int) ([]byte, error) {
	seed, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		return nil, fmt.Errorf("invalid encoding: %w", err)
	}
	if len(seed) != size {
		return nil, fmt.Errorf("must be %d bytes, got %d", size, len(seed))
	}
	return seed, nil
}
