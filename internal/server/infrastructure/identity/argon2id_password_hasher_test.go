package identity

import (
	"crypto/rand"
	"strings"
	"testing"
)

func newTestPasswordHasher() *Argon2idPasswordHasher {
	return newArgon2idPasswordHasher(
		rand.Reader,
		argon2idParameters{
			memory:      8 * 1024,
			iterations:  1,
			parallelism: 1,
			saltLength:  16,
			keyLength:   32,
		},
	)
}

func TestArgon2idPasswordHasherHashAndVerify(t *testing.T) {
	hasher := newTestPasswordHasher()

	password := "Senha-Segura-123"

	encoded, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}

	if encoded == password {
		t.Fatal("password must never be stored in plain text")
	}

	if !strings.HasPrefix(encoded, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash format: %q", encoded)
	}

	valid, err := hasher.Verify(encoded, password)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	if !valid {
		t.Fatal("correct password was rejected")
	}

	valid, err = hasher.Verify(encoded, "Senha-Incorreta-123")
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	if valid {
		t.Fatal("incorrect password was accepted")
	}
}

func TestArgon2idPasswordHasherUsesUniqueSalts(t *testing.T) {
	hasher := newTestPasswordHasher()

	first, err := hasher.Hash("Senha-Segura-123")
	if err != nil {
		t.Fatal(err)
	}

	second, err := hasher.Hash("Senha-Segura-123")
	if err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Fatal("identical passwords must produce different hashes")
	}
}

func TestArgon2idPasswordHasherRejectsInvalidPasswords(t *testing.T) {
	hasher := newTestPasswordHasher()

	tests := []struct {
		name     string
		password string
	}{
		{
			name:     "empty",
			password: "",
		},
		{
			name:     "too short",
			password: "1234567",
		},
		{
			name:     "only whitespace",
			password: "        ",
		},
		{
			name:     "too long",
			password: strings.Repeat("a", 129),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := hasher.Hash(test.password)

			if err != ErrInvalidRoomPassword {
				t.Fatalf(
					"error = %v, want ErrInvalidRoomPassword",
					err,
				)
			}
		})
	}
}

func TestArgon2idPasswordHasherRejectsMalformedHash(t *testing.T) {
	hasher := newTestPasswordHasher()

	_, err := hasher.Verify(
		"not-an-argon2id-hash",
		"Senha-Segura-123",
	)

	if err != ErrInvalidRoomPasswordHash {
		t.Fatalf(
			"error = %v, want ErrInvalidRoomPasswordHash",
			err,
		)
	}
}

func TestArgon2idPasswordHasherRejectsExcessiveParameters(t *testing.T) {
	hasher := newTestPasswordHasher()

	encoded := "$argon2id$v=19$m=999999999,t=3,p=4$c2FsdHNhbHRzYWx0c2FsdA$YWJjZGVmZ2hpamtsbW5vcA"

	_, err := hasher.Verify(
		encoded,
		"Senha-Segura-123",
	)

	if err != ErrInvalidRoomPasswordHash {
		t.Fatalf(
			"error = %v, want ErrInvalidRoomPasswordHash",
			err,
		)
	}
}
