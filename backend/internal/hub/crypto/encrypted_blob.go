package crypto

import (
	"database/sql/driver"
	"errors"
	"fmt"
)

// EncryptedBlob stores raw authenticated ciphertext in a database BLOB.
// Its in-memory string holds binary plaintext and supports direct comparison.
type EncryptedBlob string

func (e EncryptedBlob) Value() (driver.Value, error) {
	if e == "" {
		return []byte{}, nil
	}
	encrypted, err := defaultCipher.encryptBytes([]byte(e))
	if err != nil {
		return nil, fmt.Errorf("EncryptedBlob.Value: %w", err)
	}
	return encrypted, nil
}

func (e *EncryptedBlob) Scan(value any) error {
	if value == nil {
		*e = ""
		return nil
	}
	data, ok := value.([]byte)
	if !ok {
		return errors.New("EncryptedBlob.Scan: expected []byte")
	}
	if len(data) == 0 {
		*e = ""
		return nil
	}
	plaintext, err := defaultCipher.decryptBytes(data)
	if err != nil {
		return fmt.Errorf("EncryptedBlob.Scan: %w", err)
	}
	*e = EncryptedBlob(plaintext)
	return nil
}
