package coordinator

import (
	"crypto/rand"
	"encoding/binary"
)

// CryptoRandomSource is an instance-free, cryptographic source for retry jitter.
// RandomSource cannot return errors; an entropy read failure therefore returns
// zero delay, which remains inside the full-jitter contract and lets the caller
// safely retry the task rather than inventing an invalid delay.
type CryptoRandomSource struct{}

// Uint64N returns a uniformly sampled value in [0, n). Zero n returns zero.
func (CryptoRandomSource) Uint64N(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	maximum := ^uint64(0)
	limit := maximum - maximum%n
	for {
		var bytes [8]byte
		if _, err := rand.Read(bytes[:]); err != nil {
			return 0
		}
		value := binary.LittleEndian.Uint64(bytes[:])
		if value < limit {
			return value % n
		}
	}
}
