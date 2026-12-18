package identity

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"

	"github.com/JaderJS/linkptt/internal/server/application"
)

const (
	accessTokenSecretPrefix      = "lptt_"
	accessTokenSecretRandomBytes = 32
)

// AccessTokenSecretGenerator generates cryptographically secure
// opaque credentials for terminal devices.
type AccessTokenSecretGenerator struct {
	reader io.Reader
}

// Compile-time interface implementation check.
var _ application.AccessTokenSecretGenerator = (*AccessTokenSecretGenerator)(nil)

// NewAccessTokenSecretGenerator creates a generator using crypto/rand.
func NewAccessTokenSecretGenerator() *AccessTokenSecretGenerator {
	return &AccessTokenSecretGenerator{
		reader: rand.Reader,
	}
}

// NewSecret generates a new access token secret.
//
// The generated secret contains 32 random bytes encoded with
// Base64 URL encoding without padding.
func (g *AccessTokenSecretGenerator) NewSecret() (string, error) {
	if g == nil || g.reader == nil {
		return "", ErrRandomSourceUnavailable
	}

	var raw [accessTokenSecretRandomBytes]byte

	if _, err := io.ReadFull(g.reader, raw[:]); err != nil {
		return "", fmt.Errorf(
			"generate access token secret: %w",
			err,
		)
	}

	return accessTokenSecretPrefix +
		base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
