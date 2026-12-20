package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/JaderJS/linkptt/internal/server/application"
	"golang.org/x/crypto/argon2"
)

const (
	argon2idMemory      uint32 = 64 * 1024
	argon2idIterations  uint32 = 3
	argon2idParallelism uint8  = 4

	argon2idSaltLength uint32 = 16
	argon2idKeyLength  uint32 = 32

	maxPasswordLength = 128

	maxEncodedHashLength = 512
)

var (
	ErrInvalidRoomPassword = errors.New(
		"identity: invalid room password",
	)

	ErrInvalidRoomPasswordHash = errors.New(
		"identity: invalid room password hash",
	)

	ErrPasswordRandomSourceUnavailable = errors.New(
		"identity: password random source unavailable",
	)
)

type argon2idParameters struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
	saltLength  uint32
	keyLength   uint32
}

type Argon2idPasswordHasher struct {
	random io.Reader
	params argon2idParameters
}

var _ application.RoomPasswordHasher = (*Argon2idPasswordHasher)(nil)

func NewArgon2idPasswordHasher() *Argon2idPasswordHasher {
	return &Argon2idPasswordHasher{
		random: rand.Reader,
		params: argon2idParameters{
			memory:      argon2idMemory,
			iterations:  argon2idIterations,
			parallelism: argon2idParallelism,
			saltLength:  argon2idSaltLength,
			keyLength:   argon2idKeyLength,
		},
	}
}

func newArgon2idPasswordHasher(
	random io.Reader,
	params argon2idParameters,
) *Argon2idPasswordHasher {
	return &Argon2idPasswordHasher{
		random: random,
		params: params,
	}
}

func validateRoomPassword(password string) error {
	if !utf8.ValidString(password) {
		return ErrInvalidRoomPassword
	}

	length := utf8.RuneCountInString(password)

	if length < 8 || length > maxPasswordLength {
		return ErrInvalidRoomPassword
	}

	if strings.TrimSpace(password) == "" {
		return ErrInvalidRoomPassword
	}

	return nil
}

func (h *Argon2idPasswordHasher) Hash(
	password string,
) (string, error) {
	if h == nil || h.random == nil {
		return "", ErrPasswordRandomSourceUnavailable
	}

	if err := validateRoomPassword(password); err != nil {
		return "", err
	}

	p := h.params

	salt := make([]byte, p.saltLength)

	if _, err := io.ReadFull(h.random, salt); err != nil {
		return "", fmt.Errorf(
			"generate password salt: %w",
			err,
		)
	}

	key := argon2.IDKey(
		[]byte(password),
		salt,
		p.iterations,
		p.memory,
		p.parallelism,
		p.keyLength,
	)

	encoded := fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		p.memory,
		p.iterations,
		p.parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	)

	return encoded, nil
}

func (h *Argon2idPasswordHasher) Verify(
	encodedHash string,
	password string,
) (bool, error) {
	if h == nil {
		return false, ErrPasswordRandomSourceUnavailable
	}

	if validateRoomPassword(password) != nil {
		return false, nil
	}

	p, salt, expectedKey, err := parseArgon2idHash(encodedHash)
	if err != nil {
		return false, err
	}

	actualKey := argon2.IDKey(
		[]byte(password),
		salt,
		p.iterations,
		p.memory,
		p.parallelism,
		uint32(len(expectedKey)),
	)

	return subtle.ConstantTimeCompare(
		expectedKey,
		actualKey,
	) == 1, nil
}

func parseArgon2idHash(
	encoded string,
) (argon2idParameters, []byte, []byte, error) {
	invalid := func() (argon2idParameters, []byte, []byte, error) {
		return argon2idParameters{}, nil, nil, ErrInvalidRoomPasswordHash
	}

	if len(encoded) == 0 || len(encoded) > maxEncodedHashLength {
		return invalid()
	}

	parts := strings.Split(encoded, "$")

	if len(parts) != 6 ||
		parts[0] != "" ||
		parts[1] != "argon2id" {
		return invalid()
	}

	version, err := strconv.ParseUint(
		strings.TrimPrefix(parts[2], "v="),
		10,
		32,
	)
	if err != nil || version != argon2.Version || !strings.HasPrefix(parts[2], "v=") {
		return invalid()
	}

	values := make(map[string]uint32, 3)

	for _, item := range strings.Split(parts[3], ",") {
		keyValue := strings.Split(item, "=")

		if len(keyValue) != 2 {
			return invalid()
		}

		value, err := strconv.ParseUint(keyValue[1], 10, 32)
		if err != nil {
			return invalid()
		}

		if _, exists := values[keyValue[0]]; exists {
			return invalid()
		}

		values[keyValue[0]] = uint32(value)
	}

	if len(values) != 3 {
		return invalid()
	}

	memory, hasMemory := values["m"]
	iterations, hasIterations := values["t"]
	parallelism, hasParallelism := values["p"]

	if !hasMemory || !hasIterations || !hasParallelism {
		return invalid()
	}

	// Limites de segurança impedem que um hash adulterado
	// provoque alocação de memória ou processamento excessivos.
	if memory < 8*1024 ||
		memory > 128*1024 ||
		iterations < 1 ||
		iterations > 6 ||
		parallelism < 1 ||
		parallelism > 8 ||
		memory < 8*parallelism {
		return invalid()
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil ||
		len(salt) < 16 ||
		len(salt) > 64 ||
		base64.RawStdEncoding.EncodeToString(salt) != parts[4] {
		return invalid()
	}

	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil ||
		len(key) < 16 ||
		len(key) > 64 ||
		base64.RawStdEncoding.EncodeToString(key) != parts[5] {
		return invalid()
	}

	return argon2idParameters{
		memory:      memory,
		iterations:  iterations,
		parallelism: uint8(parallelism),
		saltLength:  uint32(len(salt)),
		keyLength:   uint32(len(key)),
	}, salt, key, nil
}
