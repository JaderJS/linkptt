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

	"github.com/JaderJS/linkptt/internal/server/application"
	"golang.org/x/crypto/argon2"
)

const (
	roomPasswordArgon2Version = 19

	roomPasswordMemoryKiB = 64 * 1024
	roomPasswordTime      = 3
	roomPasswordThreads   = 2

	roomPasswordSaltBytes = 16
	roomPasswordHashBytes = 32

	maxRoomPasswordBytes = 1024
	maxRoomPasswordHash  = 512

	// Limites aplicados ao interpretar hashes armazenados.
	maxRoomPasswordVerifyMemoryKiB = 128 * 1024
	maxRoomPasswordVerifyTime      = 6
	maxRoomPasswordVerifyThreads   = 4

	maxConcurrentRoomPasswordOperations = 2
)

var (
	ErrRoomPasswordHasherUnavailable = errors.New(
		"room password hasher unavailable",
	)

	ErrInvalidRoomPasswordInput = errors.New(
		"invalid room password input",
	)

	ErrInvalidRoomPasswordHash = errors.New(
		"invalid room password hash",
	)
)

// RoomPasswordHasher implements Argon2id password hashing.
//
// The operations channel limits concurrent memory-intensive
// Argon2id operations per hasher instance.
type RoomPasswordHasher struct {
	reader     io.Reader
	operations chan struct{}
}

var _ application.RoomPasswordHasher = (*RoomPasswordHasher)(nil)

// NewRoomPasswordHasher creates an Argon2id hasher using crypto/rand.
func NewRoomPasswordHasher() *RoomPasswordHasher {
	return &RoomPasswordHasher{
		reader:     rand.Reader,
		operations: make(chan struct{}, maxConcurrentRoomPasswordOperations),
	}
}

func (h *RoomPasswordHasher) acquire() error {
	if h == nil || h.operations == nil {
		return ErrRoomPasswordHasherUnavailable
	}

	h.operations <- struct{}{}

	return nil
}

func (h *RoomPasswordHasher) release() {
	<-h.operations
}

// Hash creates an Argon2id PHC-encoded password hash.
func (h *RoomPasswordHasher) Hash(password string) (string, error) {
	if len(password) == 0 || len(password) > maxRoomPasswordBytes {
		return "", ErrInvalidRoomPasswordInput
	}

	if h == nil || h.reader == nil {
		return "", ErrRandomSourceUnavailable
	}

	if err := h.acquire(); err != nil {
		return "", err
	}
	defer h.release()

	var salt [roomPasswordSaltBytes]byte

	if _, err := io.ReadFull(h.reader, salt[:]); err != nil {
		return "", fmt.Errorf(
			"generate room password salt: %w",
			err,
		)
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt[:],
		roomPasswordTime,
		roomPasswordMemoryKiB,
		roomPasswordThreads,
		roomPasswordHashBytes,
	)

	encoded := fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		roomPasswordArgon2Version,
		roomPasswordMemoryKiB,
		roomPasswordTime,
		roomPasswordThreads,
		base64.RawStdEncoding.EncodeToString(salt[:]),
		base64.RawStdEncoding.EncodeToString(hash),
	)

	return encoded, nil
}

// Verify checks a password against an Argon2id PHC-encoded hash.
//
// Malformed stored hashes return ErrInvalidRoomPasswordHash.
// An incorrect password returns (false, nil).
func (h *RoomPasswordHasher) Verify(
	encodedHash string,
	password string,
) (bool, error) {
	if h == nil || h.operations == nil {
		return false, ErrRoomPasswordHasherUnavailable
	}

	if len(password) == 0 || len(password) > maxRoomPasswordBytes {
		return false, nil
	}

	params, salt, expectedHash, err := parseRoomPasswordHash(encodedHash)
	if err != nil {
		return false, err
	}

	if err := h.acquire(); err != nil {
		return false, err
	}
	defer h.release()

	actualHash := argon2.IDKey(
		[]byte(password),
		salt,
		params.time,
		params.memory,
		params.threads,
		uint32(len(expectedHash)),
	)

	return subtle.ConstantTimeCompare(
		actualHash,
		expectedHash,
	) == 1, nil
}

type roomPasswordArgon2Params struct {
	memory  uint32
	time    uint32
	threads uint8
}

func parseRoomPasswordHash(
	encodedHash string,
) (roomPasswordArgon2Params, []byte, []byte, error) {
	if len(encodedHash) == 0 || len(encodedHash) > maxRoomPasswordHash {
		return roomPasswordArgon2Params{}, nil, nil,
			ErrInvalidRoomPasswordHash
	}

	parts := strings.Split(encodedHash, "$")

	if len(parts) != 6 ||
		parts[0] != "" ||
		parts[1] != "argon2id" ||
		parts[2] != "v=19" {
		return roomPasswordArgon2Params{}, nil, nil,
			ErrInvalidRoomPasswordHash
	}

	params, err := parseRoomPasswordArgon2Params(parts[3])
	if err != nil {
		return roomPasswordArgon2Params{}, nil, nil,
			ErrInvalidRoomPasswordHash
	}

	salt, err := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil || len(salt) != roomPasswordSaltBytes {
		return roomPasswordArgon2Params{}, nil, nil,
			ErrInvalidRoomPasswordHash
	}

	expectedHash, err := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(expectedHash) != roomPasswordHashBytes {
		return roomPasswordArgon2Params{}, nil, nil,
			ErrInvalidRoomPasswordHash
	}

	return params, salt, expectedHash, nil
}

func parseRoomPasswordArgon2Params(
	value string,
) (roomPasswordArgon2Params, error) {
	var params roomPasswordArgon2Params
	var foundMemory, foundTime, foundThreads bool

	for _, item := range strings.Split(value, ",") {
		key, rawValue, ok := strings.Cut(item, "=")
		if !ok || rawValue == "" {
			return roomPasswordArgon2Params{}, ErrInvalidRoomPasswordHash
		}

		value, err := strconv.ParseUint(rawValue, 10, 32)
		if err != nil {
			return roomPasswordArgon2Params{}, ErrInvalidRoomPasswordHash
		}

		switch key {
		case "m":
			if foundMemory {
				return roomPasswordArgon2Params{}, ErrInvalidRoomPasswordHash
			}
			params.memory = uint32(value)
			foundMemory = true

		case "t":
			if foundTime {
				return roomPasswordArgon2Params{}, ErrInvalidRoomPasswordHash
			}
			params.time = uint32(value)
			foundTime = true

		case "p":
			if foundThreads || value > 255 {
				return roomPasswordArgon2Params{}, ErrInvalidRoomPasswordHash
			}
			params.threads = uint8(value)
			foundThreads = true

		default:
			return roomPasswordArgon2Params{}, ErrInvalidRoomPasswordHash
		}
	}

	if !foundMemory || !foundTime || !foundThreads {
		return roomPasswordArgon2Params{}, ErrInvalidRoomPasswordHash
	}

	if params.memory < 8*uint32(params.threads) ||
		params.memory > maxRoomPasswordVerifyMemoryKiB ||
		params.time == 0 ||
		params.time > maxRoomPasswordVerifyTime ||
		params.threads == 0 ||
		params.threads > maxRoomPasswordVerifyThreads {
		return roomPasswordArgon2Params{}, ErrInvalidRoomPasswordHash
	}

	return params, nil
}
