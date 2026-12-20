package crypto

import (
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"hash"
	"math"
	"sync"

	"github.com/aegis-aead/go-libaegis/aegis256"
)

var defaultCipher *Cipher
var errCipherNotInitialized = errors.New("crypto cipher is not initialized")

type blindIndexHasher struct {
	mac hash.Hash
	sum [sha256.Size]byte
}

type Cipher struct {
	aead    cipher.AEAD
	macPool sync.Pool
}

func New(appSecret string) (*Cipher, error) {
	key, err := deriveKey(appSecret, "DB_ENCRYPTION_KEY")
	if err != nil {
		return nil, err
	}
	aead, err := aegis256.New(key, 32)
	if err != nil {
		return nil, err
	}
	blindIndexKey, err := deriveKey(appSecret, "DB_BLIND_INDEX_KEY")
	if err != nil {
		return nil, err
	}
	c := &Cipher{aead: aead}
	c.macPool.New = func() any {
		return &blindIndexHasher{mac: hmac.New(sha256.New, blindIndexKey)}
	}
	return c, nil
}

func Init(appSecret string) error {
	cipher, err := New(appSecret)
	if err != nil {
		return err
	}
	SetDefault(cipher)
	return nil
}

func SetDefault(cipher *Cipher) {
	defaultCipher = cipher
}

func Encrypt(plaintext string) (string, error) {
	return defaultCipher.Encrypt(plaintext)
}

func (c *Cipher) Encrypt(plaintext string) (string, error) {
	data, err := c.encryptBytes([]byte(plaintext))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

func (c *Cipher) encryptBytes(plaintext []byte) ([]byte, error) {
	if c == nil || c.aead == nil {
		return nil, errCipherNotInitialized
	}

	// Guard against allocation-size overflow before adding nonce and tag overhead.
	overhead := aegis256.NonceSize + c.aead.Overhead()
	if len(plaintext) > math.MaxInt-overhead {
		return nil, errors.New("plaintext too large to encrypt")
	}

	out := make([]byte, aegis256.NonceSize, len(plaintext)+overhead)
	if _, err := rand.Read(out); err != nil {
		return nil, err
	}

	// Seal appends ciphertext to the nonce prefix without reallocating.
	return c.aead.Seal(out, out, plaintext, nil), nil
}

func Decrypt(encoded string) (string, error) {
	return defaultCipher.Decrypt(encoded)
}

func (c *Cipher) Decrypt(encoded string) (string, error) {
	if c == nil || c.aead == nil {
		return "", errCipherNotInitialized
	}

	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}

	// data is freshly allocated by DecodeString, so decrypting in place avoids a second buffer.
	plaintext, err := c.decryptBytesInto(data, true)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func (c *Cipher) decryptBytes(data []byte) ([]byte, error) {
	return c.decryptBytesInto(data, false)
}

func (c *Cipher) decryptBytesInto(data []byte, inPlace bool) ([]byte, error) {
	if c == nil || c.aead == nil {
		return nil, errCipherNotInitialized
	}
	if len(data) < aegis256.NonceSize {
		return nil, fmt.Errorf("ciphertext must be at least %d bytes long", aegis256.NonceSize)
	}
	ct := data[aegis256.NonceSize:]
	var dst []byte
	if inPlace {
		dst = ct[:0]
	}
	return c.aead.Open(dst, data[:aegis256.NonceSize], ct, nil)
}

// BlindIndex returns a deterministic, keyed hash of plaintext suitable for
// equality lookups on encrypted columns (a "blind index"). It is keyed with a
// secret derived from APP_SECRET so the stored value does not leak the plaintext
// to anyone without the key. Callers must normalize the input themselves if the
// comparison should be case- or whitespace-insensitive.
func BlindIndex(plaintext string) string {
	return defaultCipher.BlindIndex(plaintext)
}

func (c *Cipher) BlindIndex(plaintext string) string {
	h := c.macPool.Get().(*blindIndexHasher)
	h.mac.Reset()
	h.mac.Write([]byte(plaintext))
	sum := h.mac.Sum(h.sum[:0])

	var encoded [44]byte // base64.StdEncoding.EncodedLen(sha256.Size)
	base64.StdEncoding.Encode(encoded[:], sum)
	c.macPool.Put(h)
	return string(encoded[:])
}

func deriveKey(secret, info string) ([]byte, error) {
	return hkdf.Key(sha256.New, []byte(secret), nil, info, 32)
}
