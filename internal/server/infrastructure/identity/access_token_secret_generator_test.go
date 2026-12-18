package identity

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

func TestAccessTokenSecretGeneratorNewSecret(t *testing.T) {
	generator := NewAccessTokenSecretGenerator()

	secret, err := generator.NewSecret()
	if err != nil {
		t.Fatalf("NewSecret() error = %v", err)
	}

	if !strings.HasPrefix(secret, accessTokenSecretPrefix) {
		t.Fatalf("secret must start with %q", accessTokenSecretPrefix)
	}

	encoded := strings.TrimPrefix(secret, accessTokenSecretPrefix)

	if len(encoded) != 43 {
		t.Fatalf("encoded secret length = %d, want 43", len(encoded))
	}

	if strings.Contains(encoded, "=") {
		t.Fatal("secret must not contain Base64 padding")
	}

	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("secret is not valid Base64 URL encoding: %v", err)
	}

	if len(raw) != accessTokenSecretRandomBytes {
		t.Fatalf(
			"random bytes = %d, want %d",
			len(raw),
			accessTokenSecretRandomBytes,
		)
	}
}

func TestAccessTokenSecretGeneratorUsesProvidedRandomSource(t *testing.T) {
	raw := bytes.Repeat([]byte{0xAB}, accessTokenSecretRandomBytes)

	generator := &AccessTokenSecretGenerator{
		reader: bytes.NewReader(raw),
	}

	secret, err := generator.NewSecret()
	if err != nil {
		t.Fatalf("NewSecret() error = %v", err)
	}

	expected := accessTokenSecretPrefix +
		base64.RawURLEncoding.EncodeToString(raw)

	if secret != expected {
		t.Fatalf("secret = %q, want %q", secret, expected)
	}
}

func TestAccessTokenSecretGeneratorProducesUniqueSecrets(t *testing.T) {
	generator := NewAccessTokenSecretGenerator()

	const totalSecrets = 1000

	secrets := make(chan string, totalSecrets)
	errs := make(chan error, totalSecrets)

	var wg sync.WaitGroup

	for range totalSecrets {
		wg.Add(1)

		go func() {
			defer wg.Done()

			secret, err := generator.NewSecret()
			if err != nil {
				errs <- err
				return
			}

			secrets <- secret
		}()
	}

	wg.Wait()

	close(secrets)
	close(errs)

	for err := range errs {
		t.Fatalf("NewSecret() error = %v", err)
	}

	seen := make(map[string]struct{}, totalSecrets)

	for secret := range secrets {
		if _, exists := seen[secret]; exists {
			t.Fatalf("duplicate secret generated: %s", secret)
		}

		seen[secret] = struct{}{}
	}

	if len(seen) != totalSecrets {
		t.Fatalf(
			"generated secrets = %d, want %d",
			len(seen),
			totalSecrets,
		)
	}
}

func TestAccessTokenSecretGeneratorHandlesRandomSourceFailure(t *testing.T) {
	expectedError := errors.New("random source failure")

	generator := &AccessTokenSecretGenerator{
		reader: failingReader{
			err: expectedError,
		},
	}

	_, err := generator.NewSecret()

	if !errors.Is(err, expectedError) {
		t.Fatalf(
			"expected wrapped random source error, got %v",
			err,
		)
	}
}

func TestAccessTokenSecretGeneratorRejectsNilRandomSource(t *testing.T) {
	generator := &AccessTokenSecretGenerator{}

	_, err := generator.NewSecret()

	if !errors.Is(err, ErrRandomSourceUnavailable) {
		t.Fatalf(
			"expected ErrRandomSourceUnavailable, got %v",
			err,
		)
	}
}

func TestAccessTokenSecretGeneratorRejectsNilReceiver(t *testing.T) {
	var generator *AccessTokenSecretGenerator

	_, err := generator.NewSecret()

	if !errors.Is(err, ErrRandomSourceUnavailable) {
		t.Fatalf(
			"expected ErrRandomSourceUnavailable, got %v",
			err,
		)
	}
}

func TestAccessTokenSecretGeneratorHandlesIncompleteRandomSource(t *testing.T) {
	generator := &AccessTokenSecretGenerator{
		reader: io.LimitReader(strings.NewReader("short"), 5),
	}

	_, err := generator.NewSecret()

	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf(
			"expected io.ErrUnexpectedEOF, got %v",
			err,
		)
	}
}
