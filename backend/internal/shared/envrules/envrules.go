package envrules

import (
	"errors"
	"fmt"
	"regexp"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxFileBytes   = 1 << 20
	MaxKeysPerFile = 1000
	MaxValueBytes  = 16 << 10
)

const SavedRedeployFailedPrefix = "the changes were saved, but redeploying the application failed"

// The agent spends at most LockWaitTimeout + WriteTimeout + RedeployTimeout on
// an update, which the hub has to outlast when waiting for the result.
const (
	LockWaitTimeout = 30 * time.Second
	WriteTimeout    = 2 * time.Minute
	RedeployTimeout = 5 * time.Minute
)

// KeyPattern matches the keys Compose accepts: letters, digits and _ . - [ ].
var KeyPattern = regexp.MustCompile(`^[\p{L}\p{N}_.\-\[\]]+$`)

// IsValidKey reports whether key matches KeyPattern without invoking the regexp engine.
func IsValidKey(key string) bool {
	if key == "" {
		return false
	}
	for i := range len(key) {
		c := key[i]
		if c >= utf8.RuneSelf {
			return isValidUnicodeKey(key[i:])
		}
		if !isValidASCIIKeyRune(rune(c)) {
			return false
		}
	}
	return true
}

func isValidASCIIKeyRune(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '_' || r == '.' || r == '-' || r == '[' || r == ']'
}

func isValidUnicodeKey(s string) bool {
	for _, r := range s {
		if r < utf8.RuneSelf {
			if !isValidASCIIKeyRune(r) {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			return false
		}
	}
	return true
}

func ValidateKey(key string) error {
	if key == "" {
		return errors.New("must not be empty")
	}
	if !IsValidKey(key) {
		return errors.New("may only contain letters, digits and _ . - [ ]")
	}
	return nil
}

func ValidateValue(value string) error {
	if len(value) > MaxValueBytes {
		return fmt.Errorf("is larger than %d bytes", MaxValueBytes)
	}
	if !utf8.ValidString(value) {
		return errors.New("is not valid UTF-8")
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return errors.New("contains control characters")
		}
	}
	return nil
}
