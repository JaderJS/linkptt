package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type setRoomPasswordCredentialsFake struct {
	passwordHash string
	updatedAt    time.Time
	err          error
	calls        int
}

func (f *setRoomPasswordCredentialsFake) StorePasswordHash(
	_ context.Context,
	_ string,
	passwordHash string,
	updatedAt time.Time,
) error {
	f.calls++
	f.passwordHash = passwordHash
	f.updatedAt = updatedAt
	return f.err
}

func (f *setRoomPasswordCredentialsFake) FindPasswordHash(
	context.Context,
	string,
) (string, error) {
	return "", domain.ErrRoomCredentialNotFound
}

type setRoomPasswordHasherFake struct {
	hash     string
	err      error
	calls    int
	received string
}

func (f *setRoomPasswordHasherFake) Hash(password string) (string, error) {
	f.calls++
	f.received = password

	if f.err != nil {
		return "", f.err
	}

	return f.hash, nil
}

func (f *setRoomPasswordHasherFake) Verify(string, string) (bool, error) {
	return false, nil
}

type setRoomPasswordClockFake struct {
	now time.Time
}

func (f setRoomPasswordClockFake) Now() time.Time {
	return f.now
}

type setRoomPasswordRoomsFake struct {
	room *domain.Room
}

func (f *setRoomPasswordRoomsFake) FindByID(
	ctx context.Context,
	roomID string,
) (*domain.Room, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if f.room == nil || f.room.ID() != roomID {
		return nil, nil
	}

	return f.room, nil
}

func (f *setRoomPasswordRoomsFake) FindAll(
	ctx context.Context,
) ([]*domain.Room, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if f.room == nil {
		return []*domain.Room{}, nil
	}

	return []*domain.Room{f.room}, nil
}

func newSetRoomPasswordFixture(
	t *testing.T,
) (
	*SetRoomPassword,
	*setRoomPasswordRoomsFake,
	*setRoomPasswordCredentialsFake,
	*setRoomPasswordHasherFake,
) {
	t.Helper()

	room, err := domain.NewRoomWithMetadata(
		"room-001",
		"Equipe Alfa",
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	rooms := &setRoomPasswordRoomsFake{
		room: room,
	}

	credentials := &setRoomPasswordCredentialsFake{}

	hasher := &setRoomPasswordHasherFake{
		hash: "$argon2id$v=19$test-hash",
	}

	clock := setRoomPasswordClockFake{
		now: time.Date(
			2026, time.December, 20,
			12, 0, 0, 0,
			time.FixedZone("test", -4*60*60),
		),
	}

	useCase, err := NewSetRoomPassword(
		rooms,
		credentials,
		hasher,
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	return useCase, rooms, credentials, hasher
}

func TestSetRoomPasswordStoresHash(t *testing.T) {
	useCase, _, credentials, hasher := newSetRoomPasswordFixture(t)

	password := "  senha com espaços  "

	result, err := useCase.Execute(
		context.Background(),
		SetRoomPasswordCommand{
			RoomID:   " room-001 ",
			Password: password,
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.RoomID != "room-001" {
		t.Fatalf("room ID = %q, want room-001", result.RoomID)
	}

	if result.UpdatedAt.IsZero() {
		t.Fatal("expected UpdatedAt")
	}

	if hasher.received != password {
		t.Fatalf(
			"password sent to hasher = %q, want original password",
			hasher.received,
		)
	}

	if credentials.passwordHash != hasher.hash {
		t.Fatal("stored value must be the generated hash")
	}

	if credentials.updatedAt.IsZero() {
		t.Fatal("expected credential updated_at")
	}

	if credentials.calls != 1 || hasher.calls != 1 {
		t.Fatalf(
			"store calls = %d, hash calls = %d; want 1 each",
			credentials.calls,
			hasher.calls,
		)
	}
}

func TestSetRoomPasswordRejectsInvalidCommand(t *testing.T) {
	tests := []struct {
		name   string
		roomID string
		passwd string
	}{
		{
			name:   "empty room ID",
			passwd: "valid password",
		},
		{
			name:   "empty password",
			roomID: "room-001",
		},
		{
			name:   "password too long",
			roomID: "room-001",
			passwd: string(make([]byte, maxRoomPasswordBytes+1)),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useCase, _, credentials, hasher := newSetRoomPasswordFixture(t)

			_, err := useCase.Execute(
				context.Background(),
				SetRoomPasswordCommand{
					RoomID:   tt.roomID,
					Password: tt.passwd,
				},
			)

			if !errors.Is(err, ErrInvalidCommand) {
				t.Fatalf("error = %v, want ErrInvalidCommand", err)
			}

			if hasher.calls != 0 || credentials.calls != 0 {
				t.Fatal("invalid command must not hash or store a password")
			}
		})
	}
}

func TestSetRoomPasswordRejectsMissingRoom(t *testing.T) {
	useCase, _, credentials, hasher := newSetRoomPasswordFixture(t)

	_, err := useCase.Execute(
		context.Background(),
		SetRoomPasswordCommand{
			RoomID:   "room-does-not-exist",
			Password: "valid password",
		},
	)

	if !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("error = %v, want ErrRoomNotFound", err)
	}

	if hasher.calls != 0 || credentials.calls != 0 {
		t.Fatal("missing room must not hash or store a password")
	}
}

func TestSetRoomPasswordRejectsClosedRoom(t *testing.T) {
	useCase, rooms, credentials, hasher := newSetRoomPasswordFixture(t)

	room, err := rooms.FindByID(context.Background(), "room-001")
	if err != nil {
		t.Fatal(err)
	}

	if err := room.Close(); err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		context.Background(),
		SetRoomPasswordCommand{
			RoomID:   "room-001",
			Password: "valid password",
		},
	)

	if !errors.Is(err, ErrRoomNotJoinable) {
		t.Fatalf("error = %v, want ErrRoomNotJoinable", err)
	}

	if hasher.calls != 0 || credentials.calls != 0 {
		t.Fatal("closed room must not hash or store a password")
	}
}

func TestSetRoomPasswordReturnsHasherError(t *testing.T) {
	useCase, _, credentials, hasher := newSetRoomPasswordFixture(t)

	expectedError := errors.New("argon2 failure")
	hasher.err = expectedError

	_, err := useCase.Execute(
		context.Background(),
		SetRoomPasswordCommand{
			RoomID:   "room-001",
			Password: "valid password",
		},
	)

	if !errors.Is(err, expectedError) {
		t.Fatalf("error = %v, want wrapped hasher error", err)
	}

	if credentials.calls != 0 {
		t.Fatal("credential must not be stored when hashing fails")
	}
}

func TestSetRoomPasswordReturnsRepositoryError(t *testing.T) {
	useCase, _, credentials, _ := newSetRoomPasswordFixture(t)

	expectedError := errors.New("database unavailable")
	credentials.err = expectedError

	_, err := useCase.Execute(
		context.Background(),
		SetRoomPasswordCommand{
			RoomID:   "room-001",
			Password: "valid password",
		},
	)

	if !errors.Is(err, expectedError) {
		t.Fatalf("error = %v, want wrapped repository error", err)
	}
}

func TestSetRoomPasswordRejectsCanceledContext(t *testing.T) {
	useCase, _, credentials, hasher := newSetRoomPasswordFixture(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := useCase.Execute(
		ctx,
		SetRoomPasswordCommand{
			RoomID:   "room-001",
			Password: "valid password",
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}

	if hasher.calls != 0 || credentials.calls != 0 {
		t.Fatal("canceled context must not hash or store a password")
	}
}
