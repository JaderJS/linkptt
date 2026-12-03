package identity

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/JaderJS/linkptt/internal/server/application"
)

var ErrRandomSourceUnavailable = errors.New(
	"random source unavailable",
)

// UUIDGenerator generates RFC 9562 version 4 UUIDs.
//
// The default crypto/rand.Reader is safe for concurrent use.
type UUIDGenerator struct {
	reader io.Reader
}

// Compile-time interface implementation check.
var _ application.IDGenerator = (*UUIDGenerator)(nil)

// NewUUIDGenerator creates a UUID generator using cryptographic randomness.
func NewUUIDGenerator() *UUIDGenerator {
	return &UUIDGenerator{
		reader: rand.Reader,
	}
}

// NewID generates a new UUID v4.
func (g *UUIDGenerator) NewID() (string, error) {
	if g == nil || g.reader == nil {
		return "", ErrRandomSourceUnavailable
	}

	var raw [16]byte

	if _, err := io.ReadFull(g.reader, raw[:]); err != nil {
		return "", fmt.Errorf(
			"generate UUID: %w",
			err,
		)
	}

	// Set UUID version to 4.
	raw[6] = (raw[6] & 0x0f) | 0x40

	// Set RFC 4122/RFC 9562 variant bits.
	raw[8] = (raw[8] & 0x3f) | 0x80

	// Format the UUID without allocations from fmt.Sprintf.
	var encoded [36]byte

	hex.Encode(encoded[0:8], raw[0:4])

	encoded[8] = '-'

	hex.Encode(encoded[9:13], raw[4:6])

	encoded[13] = '-'

	hex.Encode(encoded[14:18], raw[6:8])

	encoded[18] = '-'

	hex.Encode(encoded[19:23], raw[8:10])

	encoded[23] = '-'

	hex.Encode(encoded[24:36], raw[10:16])

	return string(encoded[:]), nil
}
