package crypto

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkCipherEncrypt(b *testing.B) {
	c, err := New("benchmark-secret-key-at-least-32-chars")
	if err != nil {
		b.Fatal(err)
	}

	for _, size := range []int{32, 256, 4096, 32768} {
		plaintext := strings.Repeat("x", size)
		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				out, err := c.Encrypt(plaintext)
				if err != nil {
					b.Fatal(err)
				}
				_ = out
			}
		})
	}
}

func BenchmarkCipherDecrypt(b *testing.B) {
	c, err := New("benchmark-secret-key-at-least-32-chars")
	if err != nil {
		b.Fatal(err)
	}

	for _, size := range []int{32, 256, 4096, 32768} {
		encrypted, err := c.Encrypt(strings.Repeat("x", size))
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				out, err := c.Decrypt(encrypted)
				if err != nil {
					b.Fatal(err)
				}
				_ = out
			}
		})
	}
}

func BenchmarkCipherBlindIndex(b *testing.B) {
	c, err := New("benchmark-secret-key-at-least-32-chars")
	if err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	for b.Loop() {
		_ = c.BlindIndex("my-production-application")
	}
}
