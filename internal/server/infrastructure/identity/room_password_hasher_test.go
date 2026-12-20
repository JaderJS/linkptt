package identity

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"testing"
)

func newTestRoomPasswordHasher(reader io.Reader) *RoomPasswordHasher {
	return &RoomPasswordHasher{
		reader:     reader,
		operations: make(chan struct{}, maxConcurrentRoomPasswordOperations),
	}
}

func TestRoomPasswordHasherHashAndVerify(t *testing.T) {
	hasher := NewRoomPasswordHasher()

	password := "senha segura de teste"

	encodedHash, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}

	if !strings.HasPrefix(encodedHash, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash format: %q", encodedHash)
	}

	valid, err := hasher.Verify(encodedHash, password)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	if !valid {
		t.Fatal("expected password to be valid")
	}

	valid, err = hasher.Verify(encodedHash, "senha incorreta")
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	if valid {
		t.Fatal("expected incorrect password to be rejected")
	}
}

func TestRoomPasswordHasherUsesProvidedRandomSource(t *testing.T) {
	salt := bytes.Repeat([]byte{0xAB}, roomPasswordSaltBytes)

	hasher := newTestRoomPasswordHasher(bytes.NewReader(salt))

	encodedHash, err := hasher.Hash("senha de teste")
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}

	expectedSalt := base64.RawStdEncoding.EncodeToString(salt)

	if !strings.Contains(encodedHash, "$"+expectedSalt+"$") {
		t.Fatalf("hash does not contain expected salt: %q", encodedHash)
	}
}

func TestRoomPasswordHasherGeneratesDifferentHashes(t *testing.T) {
	hasher := NewRoomPasswordHasher()

	first, err := hasher.Hash("mesma senha")
	if err != nil {
		t.Fatal(err)
	}

	second, err := hasher.Hash("mesma senha")
	if err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Fatal("same password must produce different hashes with random salts")
	}

	firstValid, err := hasher.Verify(first, "mesma senha")
	if err != nil || !firstValid {
		t.Fatalf("first hash verification failed: valid=%v err=%v", firstValid, err)
	}

	secondValid, err := hasher.Verify(second, "mesma senha")
	if err != nil || !secondValid {
		t.Fatalf("second hash verification failed: valid=%v err=%v", secondValid, err)
	}
}

func TestRoomPasswordHasherRejectsInvalidPasswordInput(t *testing.T) {
	hasher := NewRoomPasswordHasher()

	tests := []struct {
		name     string
		password string
	}{
		{
			name:     "empty password",
			password: "",
		},
		{
			name:     "password too long",
			password: strings.Repeat("x", maxRoomPasswordBytes+1),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := hasher.Hash(tt.password)

			if !errors.Is(err, ErrInvalidRoomPasswordInput) {
				t.Fatalf(
					"Hash() error = %v, want ErrInvalidRoomPasswordInput",
					err,
				)
			}
		})
	}
}

func TestRoomPasswordHasherVerifyRejectsEmptyPassword(t *testing.T) {
	hasher := NewRoomPasswordHasher()

	valid, err := hasher.Verify("not-used", "")
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	if valid {
		t.Fatal("empty password must not be valid")
	}
}

func TestRoomPasswordHasherRejectsMalformedHashes(t *testing.T) {
	salt := base64.RawStdEncoding.EncodeToString(
		bytes.Repeat([]byte{0xAB}, roomPasswordSaltBytes),
	)

	hash := base64.RawStdEncoding.EncodeToString(
		bytes.Repeat([]byte{0xCD}, roomPasswordHashBytes),
	)

	tests := []struct {
		name string
		hash string
	}{
		{
			name: "empty",
			hash: "",
		},
		{
			name: "invalid algorithm",
			hash: "$argon2i$v=19$m=65536,t=3,p=2$" + salt + "$" + hash,
		},
		{
			name: "unsupported version",
			hash: "$argon2id$v=16$m=65536,t=3,p=2$" + salt + "$" + hash,
		},
		{
			name: "invalid parameters",
			hash: "$argon2id$v=19$m=abc,t=3,p=2$" + salt + "$" + hash,
		},
		{
			name: "excessive memory",
			hash: "$argon2id$v=19$m=131073,t=3,p=2$" + salt + "$" + hash,
		},
		{
			name: "excessive iterations",
			hash: "$argon2id$v=19$m=65536,t=7,p=2$" + salt + "$" + hash,
		},
		{
			name: "excessive parallelism",
			hash: "$argon2id$v=19$m=65536,t=3,p=5$" + salt + "$" + hash,
		},
		{
			name: "short salt",
			hash: "$argon2id$v=19$m=65536,t=3,p=2$" +
				base64.RawStdEncoding.EncodeToString([]byte("short")) + "$" + hash,
		},
		{
			name: "short derived hash",
			hash: "$argon2id$v=19$m=65536,t=3,p=2$" + salt + "$" +
				base64.RawStdEncoding.EncodeToString([]byte("short")),
		},
		{
			name: "duplicate parameter",
			hash: "$argon2id$v=19$m=65536,m=65536,t=3,p=2$" + salt + "$" + hash,
		},
	}

	hasher := NewRoomPasswordHasher()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := hasher.Verify(tt.hash, "senha")

			if !errors.Is(err, ErrInvalidRoomPasswordHash) {
				t.Fatalf(
					"Verify() error = %v, want ErrInvalidRoomPasswordHash",
					err,
				)
			}
		})
	}
}

func TestRoomPasswordHasherRejectsRandomSourceFailure(t *testing.T) {
	expectedError := errors.New("random source failure")

	hasher := newTestRoomPasswordHasher(
		failingRoomPasswordReader{err: expectedError},
	)

	_, err := hasher.Hash("senha")
	if !errors.Is(err, expectedError) {
		t.Fatalf("Hash() error = %v, want wrapped random source error", err)
	}
}

func TestRoomPasswordHasherRejectsIncompleteRandomSource(t *testing.T) {
	hasher := newTestRoomPasswordHasher(
		io.LimitReader(strings.NewReader("short"), 5),
	)

	_, err := hasher.Hash("senha")

	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("Hash() error = %v, want io.ErrUnexpectedEOF", err)
	}
}

func TestRoomPasswordHasherRejectsMissingRandomSource(t *testing.T) {
	hasher := newTestRoomPasswordHasher(nil)

	_, err := hasher.Hash("senha")

	if !errors.Is(err, ErrRandomSourceUnavailable) {
		t.Fatalf("Hash() error = %v, want ErrRandomSourceUnavailable", err)
	}
}

func TestRoomPasswordHasherRejectsNilReceiver(t *testing.T) {
	var hasher *RoomPasswordHasher

	_, hashErr := hasher.Hash("senha")
	if !errors.Is(hashErr, ErrRandomSourceUnavailable) {
		t.Fatalf("Hash() error = %v", hashErr)
	}

	_, verifyErr := hasher.Verify("hash", "senha")
	if !errors.Is(verifyErr, ErrRoomPasswordHasherUnavailable) {
		t.Fatalf("Verify() error = %v", verifyErr)
	}
}

type failingRoomPasswordReader struct {
	err error
}

func (r failingRoomPasswordReader) Read([]byte) (int, error) {
	return 0, r.err
}
