package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type roomCredentialTestDB struct {
	commandTag pgconn.CommandTag
	execError  error

	queryRow pgx.Row

	lastSQL   string
	lastArgs  []any
	execCalls int
}

func (db *roomCredentialTestDB) Exec(
	_ context.Context,
	sql string,
	args ...any,
) (pgconn.CommandTag, error) {
	db.execCalls++
	db.lastSQL = sql
	db.lastArgs = append([]any(nil), args...)

	return db.commandTag, db.execError
}

func (db *roomCredentialTestDB) QueryRow(
	context.Context,
	string,
	...any,
) pgx.Row {
	return db.queryRow
}

func (db *roomCredentialTestDB) Query(
	context.Context,
	string,
	...any,
) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query call")
}

type roomCredentialTestRow struct {
	passwordHash string
	err          error
}

func (r roomCredentialTestRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}

	if len(dest) != 1 {
		return errors.New("unexpected scan destination count")
	}

	value, ok := dest[0].(*string)
	if !ok {
		return errors.New("unexpected scan destination type")
	}

	*value = r.passwordHash

	return nil
}

func TestRoomCredentialRepositoryStorePasswordHash(t *testing.T) {
	updatedAt := time.Date(
		2026, 12, 20, 12, 0, 0, 0, time.UTC,
	)

	const (
		roomID = "room-001"
		hash   = "$argon2id$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA"
	)

	db := &roomCredentialTestDB{
		commandTag: pgconn.NewCommandTag("INSERT 0 1"),
	}

	repository, err := NewRoomCredentialRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	err = repository.StorePasswordHash(
		context.Background(),
		roomID,
		hash,
		updatedAt,
	)
	if err != nil {
		t.Fatalf("StorePasswordHash() error = %v", err)
	}

	if db.execCalls != 1 {
		t.Fatalf("Exec calls = %d, want 1", db.execCalls)
	}

	if !strings.Contains(db.lastSQL, "INSERT INTO room_credentials") {
		t.Fatalf("unexpected SQL: %s", db.lastSQL)
	}

	if !strings.Contains(db.lastSQL, "ON CONFLICT (room_id)") {
		t.Fatal("SQL must update an existing room credential")
	}

	if !strings.Contains(db.lastSQL, "archived_at IS NULL") {
		t.Fatal("SQL must reject archived rooms")
	}

	if len(db.lastArgs) != 3 {
		t.Fatalf("SQL arguments = %d, want 3", len(db.lastArgs))
	}

	if db.lastArgs[0] != roomID {
		t.Errorf("room ID = %v, want %s", db.lastArgs[0], roomID)
	}

	if db.lastArgs[1] != hash {
		t.Error("password hash was not passed correctly")
	}

	if db.lastArgs[2] != updatedAt {
		t.Error("updated_at was not passed correctly")
	}
}

func TestRoomCredentialRepositoryStorePasswordHashRejectsInvalidInput(
	t *testing.T,
) {
	db := &roomCredentialTestDB{
		commandTag: pgconn.NewCommandTag("INSERT 0 1"),
	}

	repository, err := NewRoomCredentialRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()

	tests := []struct {
		name         string
		roomID       string
		passwordHash string
		updatedAt    time.Time
	}{
		{
			name:         "missing room",
			passwordHash: "$argon2id$v=19$...",
			updatedAt:    now,
		},
		{
			name:         "invalid hash algorithm",
			roomID:       "room-001",
			passwordHash: "$bcrypt$...",
			updatedAt:    now,
		},
		{
			name:      "empty hash",
			roomID:    "room-001",
			updatedAt: now,
		},
		{
			name:         "missing timestamp",
			roomID:       "room-001",
			passwordHash: "$argon2id$v=19$...",
		},
		{
			name:         "hash with surrounding whitespace",
			roomID:       "room-001",
			passwordHash: " $argon2id$v=19$...",
			updatedAt:    now,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := repository.StorePasswordHash(
				context.Background(),
				test.roomID,
				test.passwordHash,
				test.updatedAt,
			)

			if !errors.Is(err, ErrInvalidRoomCredential) {
				t.Fatalf(
					"error = %v, want ErrInvalidRoomCredential",
					err,
				)
			}
		})
	}

	if db.execCalls != 0 {
		t.Fatalf("Exec calls = %d, want 0", db.execCalls)
	}
}

func TestRoomCredentialRepositoryStorePasswordHashRejectsMissingRoom(
	t *testing.T,
) {
	db := &roomCredentialTestDB{
		commandTag: pgconn.NewCommandTag("INSERT 0 0"),
	}

	repository, err := NewRoomCredentialRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	err = repository.StorePasswordHash(
		context.Background(),
		"missing-room",
		"$argon2id$v=19$...",
		time.Now().UTC(),
	)

	if !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("error = %v, want ErrRoomNotFound", err)
	}
}

func TestRoomCredentialRepositoryFindPasswordHash(t *testing.T) {
	const (
		roomID = "room-001"
		hash   = "$argon2id$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA"
	)

	db := &roomCredentialTestDB{
		queryRow: roomCredentialTestRow{
			passwordHash: hash,
		},
	}

	repository, err := NewRoomCredentialRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	result, err := repository.FindPasswordHash(
		context.Background(),
		roomID,
	)
	if err != nil {
		t.Fatalf("FindPasswordHash() error = %v", err)
	}

	if result != hash {
		t.Fatalf("hash = %q, want %q", result, hash)
	}
}

func TestRoomCredentialRepositoryFindPasswordHashReturnsNotFound(
	t *testing.T,
) {
	db := &roomCredentialTestDB{
		queryRow: roomCredentialTestRow{
			err: pgx.ErrNoRows,
		},
	}

	repository, err := NewRoomCredentialRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	_, err = repository.FindPasswordHash(
		context.Background(),
		"room-without-password",
	)

	if !errors.Is(err, domain.ErrRoomCredentialNotFound) {
		t.Fatalf(
			"error = %v, want ErrRoomCredentialNotFound",
			err,
		)
	}
}

func TestRoomCredentialRepositoryFindPasswordHashRejectsInvalidStoredHash(
	t *testing.T,
) {
	db := &roomCredentialTestDB{
		queryRow: roomCredentialTestRow{
			passwordHash: "$bcrypt$invalid",
		},
	}

	repository, err := NewRoomCredentialRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	_, err = repository.FindPasswordHash(
		context.Background(),
		"room-001",
	)

	if !errors.Is(err, ErrInvalidRoomCredential) {
		t.Fatalf(
			"error = %v, want ErrInvalidRoomCredential",
			err,
		)
	}
}

func TestRoomCredentialRepositoryRejectsCanceledContext(t *testing.T) {
	db := &roomCredentialTestDB{
		commandTag: pgconn.NewCommandTag("INSERT 0 1"),
	}

	repository, err := NewRoomCredentialRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err = repository.StorePasswordHash(
		ctx,
		"room-001",
		"$argon2id$v=19$...",
		time.Now().UTC(),
	)

	if !errors.Is(err, ErrInvalidContext) {
		t.Fatalf("error = %v, want ErrInvalidContext", err)
	}

	if db.execCalls != 0 {
		t.Fatalf("Exec calls = %d, want 0", db.execCalls)
	}
}
