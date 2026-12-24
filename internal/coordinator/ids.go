package coordinator

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// CryptoIDGenerator generates opaque task IDs from cryptographic randomness.
type CryptoIDGenerator struct{}

// New creates a 104-bit task identifier encoded as lowercase hexadecimal.
func (CryptoIDGenerator) New() (string, error) {
	var bytes [13]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("read task ID randomness: %w", err)
	}
	return hex.EncodeToString(bytes[:]), nil
}
